// Runs the mod outside Herdr: its three modules are stubs, and FakeHerdr plays
// the window, the programs the mod runs, and this Mac and other ones.

import { registerHooks } from "node:module";
import { byId, text, tooltips } from "./element.mjs";
import { connect } from "./stubs/herdr.mjs";

const STUBS = new Set(["herdr", "gpui-kit", "gpui-base"]);
const MOD = new URL("../agentic-mode/main.js", import.meta.url).href;

registerHooks({
  resolve(specifier, context, next) {
    if (!STUBS.has(specifier)) return next(specifier, context);
    return { url: new URL(`./stubs/${specifier}.mjs`, import.meta.url).href, shortCircuit: true };
  },
  // Node would otherwise guess, without a package.json, that a .js file is a module.
  load: (url, context, next) => next(url, url === MOD ? { ...context, format: "module" } : context),
});

const { default: AgenticMode } = await import(MOD);

export const LOCAL = "local";

export function mac(status = {}) {
  return {
    status: {
      installed: true,
      profile: { name: "server", since: "2026-01-05T09:00:00Z" },
      differences: [],
      warnings: [],
      watcher: { running: true, pid: 924, version: "0.2.0", others: [] },
      claude_plugins: null,
      ...status,
    },
  };
}

// Lets everything that isn't held run until it waits.
export async function settle() {
  for (let i = 0; i < 20; i++) await new Promise((resolve) => setImmediate(resolve));
}

export class FakeHerdr {
  agents = [];
  checking = false;
  closed = [];
  files = {};
  focused = null;
  notifications = [];
  overlays = [];
  props = null;
  shared = {};
  spaces = [];
  visible = true;

  // The programs that ran, as "machine: command args".
  ran = [];
  macs = { [LOCAL]: mac() };
  profiles = [{ name: "laptop", description: "On the go" }, { name: "server", description: "At home" }];
  // When each local process started, in epoch ms.
  processes = {};
  terminals = {};
  onUse = (name) => { this.macs[LOCAL].status.profile = { name, since: new Date().toISOString() }; };

  #holds = [];
  #commands = [];
  #waiting = null;

  constructor() {
    connect(this);
  }

  // Holds the next program whose line in ran matches, after it has read what
  // it answers, until the returned function is called.
  hold(pattern) {
    let release;
    const gate = new Promise((resolve) => { release = resolve; });
    this.#holds.push({ pattern, gate });
    return async () => { release(); await settle(); };
  }

  async #run(line, answer) {
    this.ran.push(line);
    const at = this.#holds.findIndex((h) => h.pattern.test(line));
    const [held] = at < 0 ? [] : this.#holds.splice(at, 1);
    // A switch only takes effect when it's done; a status is of when it was asked.
    if (held && / use /.test(line)) await held.gate;
    const result = (async () => answer())();
    if (held) await Promise.allSettled([result, held.gate]);
    return result;
  }

  exec(command, args = [], options = {}) {
    const machine = options.on ?? LOCAL;
    return this.#run(`${machine}: ${command} ${args.join(" ")}`, () => {
      if (command === "ps" && machine === LOCAL) return this.#ps(args);
      if (command === "specs-agentic-mode") return this.#sam(machine, args);
      throw new Error(`unexpected program ${command}`);
    });
  }

  #ps(args) {
    const lines = args.at(-1).split(",").filter((pid) => pid in this.processes)
      .map((pid) => `${pid} ${etime(Math.floor((Date.now() - this.processes[pid]) / 1000))}\n`);
    return { code: lines.length > 0 ? 0 : 1, stdout: lines.join(""), stderr: "" };
  }

  #sam(machine, args) {
    const { status, error } = this.macs[machine] ?? { error: `no machine ${machine}` };
    if (error) throw new Error(error);
    switch (args[0]) {
      case "status": return { code: 0, stdout: JSON.stringify(status), stderr: "" };
      case "profiles": {
        const list = this.profiles.map((p) => ({ ...p, active: p.name === status.profile?.name }));
        return { code: 0, stdout: JSON.stringify(list), stderr: "" };
      }
      case "use": {
        const refused = this.onUse(args[1]);
        return refused ? { code: 1, stdout: "", stderr: refused } : { code: 0, stdout: `Switched to ${args[1]}.\n`, stderr: "" };
      }
      default: throw new Error(`unexpected sam ${args.join(" ")}`);
    }
  }

  hc(args) {
    return this.#run(`hc ${args.join(" ")}`, () => {
      const foreground = this.terminals[args[1]];
      return foreground ? { code: 0, stdout: JSON.stringify({ foreground }), stderr: "" } : { code: 1, stdout: "", stderr: "" };
    });
  }

  // A Claude Code session in a terminal, running for that many seconds. Again
  // for the same terminal, it's a restart of the session.
  claude(address, pid, age = 0) {
    this.agents = this.agents.filter((a) => a.address !== address);
    this.agents.push({ address, program: { key: "claude" } });
    this.terminals[address] = { pid, name: "claude" };
    if (!address.includes("/")) this.processes[pid] = Date.now() - age * 1000;
  }

  // A command from the palette, a key or the menu, as Herdr hands it to the mod.
  send(command) {
    if (this.#waiting) this.#waiting(command);
    else this.#commands.push(command);
    this.#waiting = null;
  }

  nextCommand() {
    if (this.#commands.length > 0) return Promise.resolve(this.#commands.shift());
    return new Promise((resolve) => { this.#waiting = resolve; });
  }

  async open(props = null) {
    const view = new Shown(this, props);
    await settle();
    return view;
  }
}

function etime(age) {
  const two = (n) => String(n).padStart(2, "0");
  const days = Math.floor(age / 86400);
  const clock = [Math.floor(age / 3600) % 24, Math.floor(age / 60) % 60, age % 60].map(two).join(":");
  return days > 0 ? `${two(days)}-${clock}` : clock;
}

// One copy of the mod in the window: the bar, or its menu.
class Shown {
  #herdr;
  #props;
  #mod = new AgenticMode();
  #timers = [];
  #cx = {
    notify() {},
    spawn: (task) => { task(this.#cx); },
    timer: { every: (_ms, tick) => { this.#timers.push(tick); } },
  };

  constructor(herdr, props) {
    this.#herdr = herdr;
    this.#props = props;
    herdr.props = props;
    this.#mod.init(props, this.#cx);
  }

  render() {
    this.#herdr.props = this.#props;
    return this.#mod.render(this.#cx);
  }

  text() {
    return text(this.render());
  }

  tooltips() {
    return tooltips(this.render());
  }

  async click(id) {
    const el = byId(this.render(), id);
    const bounds = { x: 12, y: 900, width: 80, height: 20 };
    el.node.handlers.on_mouse_down?.({ bounds });
    el.node.handlers.on_click();
    await settle();
  }

  // Moves the focus to a terminal, after which Herdr renders again.
  async focus(terminal) {
    this.#herdr.focused = { terminal };
    this.render();
    await settle();
  }

  async tick() {
    for (const tick of this.#timers) tick(this.#cx);
    await settle();
  }
}
