// Agentic mode: shows the active sam profile at the bottom of the window, next to
// it the one of the machine the focused terminal runs on when that's another one,
// warns when the live settings differ from it, marks Claude Code sessions that
// still run with the plugins from before a switch, and switches profiles from the
// command palette ("Profile: <name>") or from a click on the bar.
//
// Everything goes through the specs-agentic-mode CLI: `profiles --json`,
// `status --json` and `use <profile>`. Another machine only gets `status --json`.

import { View, div } from "gpui-kit";
import { v_flex, h_flex } from "gpui-base";
import {
  exec, hc, agents, focused, spaces, theme, notify, openOverlay, closeOverlay, props, nextCommand,
  checking, appHome, readTextFile, writeTextFile, window, shared, setShared, run,
} from "herdr";

const SAM = "specs-agentic-mode";
const MOD = "agentic-mode";
const STATE = "agentic-mode/state";
const REFRESH_MS = 30000;
const REMOTE_TIMEOUT_MS = 15000;
const MENU_WIDTH = 380;
const MENU_PAD = 6;
const MENU_ROW = 44;
const MENU_NOTE = 44;

function staleText(n) {
  return n === 1
    ? "1 Claude session started before sam changed its plugins: run /reload-plugins or restart it"
    : `${n} Claude sessions started before sam changed their plugins: run /reload-plugins or restart them`;
}

// A popup is 260px high unless told otherwise, and opens downward from the
// pointer, past the bottom of the window from a bar there. Size it to the
// profiles and open it above the label that was clicked (anchor: its bounds).
function openMenu(anchor) {
  const s = shared(STATE) ?? {};
  const count = Math.max(1, (s.profiles ?? []).length);
  const height = 2 * MENU_PAD + count * MENU_ROW + ((s.stale ?? []).length > 0 ? MENU_NOTE : 0);
  const at = anchor ? { x: anchor.x, y: Math.max(8, anchor.y - height - 6) } : undefined;
  openOverlay({ mod: MOD, props: { menu: true }, kind: "popup", width: MENU_WIDTH, height, at });
}

// "[[dd-]hh:]mm:ss", as ps prints etime, in seconds.
function seconds(etime) {
  const [days, rest] = etime.includes("-") ? etime.split("-") : ["0", etime];
  return rest.split(":").map(Number).reduce((total, part) => total * 60 + part, 0) + Number(days) * 86400;
}

async function sam(args, options) {
  const r = await exec(SAM, args, { timeout: 120000, ...options });
  if (r.code !== 0) throw new Error((r.stderr || r.stdout).trim() || `${SAM} ${args.join(" ")} failed`);
  return r.stdout;
}

// The machine of the terminal that has the focus, null for this computer. Herdr
// writes another machine's terminal as "<machine>/t7". A pane without a terminal
// counts as its space's machine.
function focusedMachine() {
  const f = focused();
  const terminal = f?.shown ?? f?.terminal;
  if (terminal) return terminal.includes("/") ? terminal.split("/")[0] : null;
  return spaces().find((s) => s.active)?.machine ?? null;
}

async function remoteStatus(machine) {
  try {
    const st = JSON.parse(await sam(["status", "--json"], { on: machine, timeout: REMOTE_TIMEOUT_MS }));
    return {
      installed: st.installed,
      profile: st.profile?.name ?? null,
      differences: st.differences.length,
      warnings: st.warnings,
    };
  } catch (e) {
    return { error: String(e.message ?? e) };
  }
}

function differencesText(n) {
  return `${n} ${n === 1 ? "setting differs" : "settings differ"}: sam status`;
}

// When the Claude Code session in each agent's terminal started, in epoch ms,
// from its foreground process; cache maps an address to { pid, ms }. Agents on
// another machine ("<machine>/t7") are left out: a switch here doesn't change
// their plugins, and ps here doesn't know their processes.
async function claudeStarts(cache) {
  const claude = agents().filter((a) => !a.address.includes("/")
    && (a.program?.key === "claude" || (a.app ?? "").startsWith("claude")));
  const fresh = [];

  for (const a of claude) {
    const r = await hc(["get", a.address, "--json"]).catch(() => null);
    if (!r || r.code !== 0) continue;
    const fg = JSON.parse(r.stdout).foreground;
    if (!fg?.pid || fg.name !== "claude") continue;
    if (cache[a.address]?.pid !== fg.pid) fresh.push({ address: a.address, pid: fg.pid });
  }

  if (fresh.length > 0) {
    const ps = await exec("ps", ["-o", "pid=,etime=", "-p", fresh.map((f) => f.pid).join(",")]).catch(() => null);
    const now = Date.now();
    for (const line of (ps?.stdout ?? "").split("\n")) {
      const [pid, etime] = line.trim().split(/\s+/);
      const f = fresh.find((x) => String(x.pid) === pid);
      if (f && etime) cache[f.address] = { pid: f.pid, ms: now - seconds(etime) * 1000 };
    }
  }

  const live = new Set(claude.map((a) => a.address));
  for (const address of Object.keys(cache)) if (!live.has(address)) delete cache[address];
  return cache;
}

// The palette has an entry per profile. mod.json is read each time the palette
// opens, so rewrite its entries when the profiles change.
async function syncPalette(profiles) {
  const path = `${appHome()}/mods/${MOD}/mod.json`;
  const text = await readTextFile(path);
  if (text == null) return;
  const json = JSON.parse(text);
  const palette = profiles.map((p) => ({
    title: `Profile: ${p.name}`,
    command: `${MOD}.use-${p.name}`,
    words: `sam agentic mode switch ${p.description ?? ""}`.trim(),
  }));
  if (JSON.stringify(json.palette) === JSON.stringify(palette)) return;
  json.palette = palette;
  await writeTextFile(path, `${JSON.stringify(json, null, 2)}\n`, text);
}

// Reads sam's status and profiles, and which Claude sessions started before sam
// last changed their plugins, into the shared state the bar and its menu draw
// from. Does nothing during a switch, and drops what it read when one started
// meanwhile: the switch reads the state itself when it's done.
async function load(bar) {
  if (bar.switching) return;
  const switches = bar.switches;
  const startedAt = Date.now();
  try {
    const [status, profiles] = await Promise.all([sam(["status", "--json"]), sam(["profiles", "--json"])]);
    const st = JSON.parse(status);
    const list = JSON.parse(profiles);
    const prev = shared(STATE) ?? {};
    const since = st.profile?.since ?? null;
    const plugins = JSON.stringify(st.claude_plugins ?? null);

    // Only a switch that changed the Claude Code plugins leaves sessions behind.
    // A switch the bar sees for the first time counts as one when the profile
    // sets plugins at all. Re-applying the same profile keeps its since, so the
    // plugins then changed at some time after they were last seen. Taking the
    // start of that time never marks a session that already has the new ones.
    let pluginsChangedAt = prev.pluginsChangedAt ?? null;
    if (!("seenSince" in prev)) pluginsChangedAt = plugins === "null" ? null : since;
    else if (plugins !== prev.seenPlugins) {
      if (since !== prev.seenSince) pluginsChangedAt = since;
      else if (bar.seenAt !== null) pluginsChangedAt = new Date(bar.seenAt).toISOString();
    }

    const changed = Date.parse(pluginsChangedAt ?? "");
    let stale = [];
    if (!Number.isNaN(changed)) {
      const starts = await claudeStarts(bar.cache);
      stale = Object.keys(starts).filter((address) => starts[address].ms < changed);
    }

    if (bar.switches !== switches) return;
    bar.seenAt = startedAt;
    setShared(STATE, {
      installed: st.installed,
      profile: st.profile?.name ?? null,
      profiles: list,
      differences: st.differences.length,
      warnings: st.warnings,
      seenSince: since,
      seenPlugins: plugins,
      pluginsChangedAt,
      stale,
      switching: null,
      error: null,
    });
    await syncPalette(list);
  } catch (e) {
    if (bar.switches !== switches) return;
    setShared(STATE, { ...(shared(STATE) ?? {}), switching: null, error: String(e.message ?? e) });
  }
}

async function use(name, bar) {
  bar.switches++;
  bar.switching = true;
  setShared(STATE, { ...(shared(STATE) ?? {}), switching: name });
  try {
    const out = await sam(["use", name]);
    if (bar.seenAt !== null) bar.seenAt = Date.now();
    notify({ title: `Profile ${name}`, body: out.trim(), level: "success" });
  } catch (e) {
    notify({ title: `sam use ${name}`, body: String(e.message ?? e), level: "warning", timeout: 15000 });
  }
  bar.switching = false;
  await load(bar);
}

export default class AgenticMode extends View {
  init(_props, cx) {
    this.cache = {};
    this.switches = 0;
    this.switching = false;
    // When this copy last saw the plugins as they are in the shared state.
    this.seenAt = null;
    this.menu = Boolean(props()?.menu);
    this.machine = null;
    this.remotes = {};
    this.reading = new Set();
    if (this.menu || checking()) return;

    cx.timer.every(REFRESH_MS, (cx) => {
      if (window()?.visible === false) return;
      cx.spawn(async (cx) => { await load(this); cx.notify(); });
      this.readRemote(cx);
    });
    cx.spawn(async (cx) => { await load(this); cx.notify(); });

    // "agentic-mode.use-<profile>" from the palette and the menu, and "agentic-mode.menu".
    // The bar switches, not the menu: closing the menu would cancel its refresh.
    cx.spawn(async (cx) => {
      for (;;) {
        const command = (await nextCommand()).replace(`${MOD}.`, "");
        const name = command.replace(/^use-/, "");
        if (command === "menu") openMenu(this.anchor);
        else if (name !== command && name !== "") await use(name, this);
        cx.notify();
      }
    });
  }

  // Reads the focused machine's status, apart from this computer's, so a slow or
  // unreachable machine doesn't hold that up.
  readRemote(cx) {
    const machine = this.machine;
    if (!machine || this.reading.has(machine)) return;
    this.reading.add(machine);
    cx.spawn(async (cx) => {
      this.remotes[machine] = await remoteStatus(machine);
      this.reading.delete(machine);
      cx.notify();
    });
  }

  render(cx) {
    if (this.menu) return this.renderMenu();
    // Herdr renders again when the focus moves.
    const machine = focusedMachine();
    if (machine !== this.machine) {
      this.machine = machine;
      if (!checking()) this.readRemote(cx);
    }
    return this.renderBar();
  }

  renderRemote(t) {
    const s = this.remotes[this.machine];
    let label = `${this.machine}: …`;
    let color = t.dim;
    if (s?.error) label = `${this.machine}: sam not available`;
    else if (s) {
      label = `${this.machine}: ${s.profile ?? (s.installed ? "no profile" : "run sam install")}`;
      color = s.differences > 0 || !s.profile ? t.blocked : t.done;
    }
    const note = s?.error ?? s?.warnings?.[0];

    return h_flex().id("remote").gap(6).items_center().px(6)
      .when(Boolean(note), (el) => el.tooltip(note))
      .child(div().size(7).rounded(4).bg(color))
      .child(div().text_color(!s || s.error ? t.dim : t.foreground).child(label))
      .when(s?.differences > 0, (el) => el.child(div().text_color(t.blocked).child(differencesText(s.differences))));
  }

  renderBar() {
    const t = theme();
    const s = shared(STATE) ?? {};
    const warn = (text) => div().text_color(t.blocked).child(text);
    const stale = (s.stale ?? []).length;

    let label = "sam";
    if (s.switching) label = `sam: switching to ${s.switching}…`;
    else if (s.error && !s.profile) label = "sam: not available";
    else if (s.installed === false) label = "sam: run sam install";
    else if (s.profile) label = `sam: ${s.profile}`;
    else if (s.installed) label = "sam: no profile";

    return h_flex().id("root").size_full().px(12).gap(12).items_center()
      .bg(t.chrome).border_t(1).border_color(t.border).text_size(11.8).text_color(t.muted)
      .child(h_flex().id("profile").gap(6).items_center().px(6).rounded(4).hover((el) => el.bg(t.hover))
        .on_mouse_down("left", (e) => { if (e.bounds) this.anchor = e.bounds; })
        .on_click(() => openMenu(this.anchor))
        .child(div().size(7).rounded(4).bg(s.switching ? t.working : s.differences > 0 || !s.profile ? t.blocked : t.done))
        .child(div().text_color(t.foreground).child(label))
        .when(stale > 0, (el) => el.child(div().text_color(t.dim).tooltip(staleText(stale)).child(`· ↻ ${stale}`))))
      .when(s.differences > 0, (el) => el.child(warn(differencesText(s.differences))))
      .when((s.warnings ?? []).length > 0, (el) => el.child(div().text_color(t.dim).truncate().child(s.warnings[0])))
      .when(Boolean(s.error), (el) => el.child(div().text_color(t.dim).truncate().child(s.error)))
      .when(Boolean(this.machine), (el) => el.child(this.renderRemote(t)))
      .child(div().flex_1());
  }

  renderMenu() {
    const t = theme();
    const s = shared(STATE) ?? {};
    const overlay = props()?.overlay;
    const stale = (s.stale ?? []).length;

    return v_flex().id("menu").size_full().p(MENU_PAD).gap(2).overflow_y_scroll().bg(t.popover).text_size(13)
      .text_color(t.foreground).children(
        (s.profiles ?? []).map((p) => h_flex().id(`profile-${p.name}`).w_full().gap(8).px(8).py(4).items_start().rounded(4)
          .hover((el) => el.bg(t.hover))
          .on_click(() => {
            closeOverlay(overlay);
            run(`${MOD}.use-${p.name}`);
          })
          .child(div().w(10).flex_none().text_color(t.accent).child(p.active ? "●" : ""))
          .child(v_flex().flex_1().min_w(0)
            .child(div().font_semibold().child(p.name))
            .when(Boolean(p.description), (el) => el.child(div().text_size(11.5).text_color(t.muted).child(p.description))))))
      .when(stale > 0, (el) => el.child(div().mt(2).px(8).pt(6).border_t(1).border_color(t.border)
        .text_size(11.5).text_color(t.dim).child(staleText(stale))));
  }
}
