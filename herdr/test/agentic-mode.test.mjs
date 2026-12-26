import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { test } from "node:test";
import { FakeHerdr, LOCAL, mac, settle } from "./fake.mjs";

const HOUR = 3600;
const PLUGINS_OFF = { "crit@market": false };

test("the bar shows this Mac's profile and its warnings", async () => {
  const herdr = new FakeHerdr();
  herdr.macs[LOCAL] = mac({ differences: [{}, {}], warnings: ["no adapter_mac"] });
  const bar = await herdr.open();

  assert.equal(bar.text(), "sam: server 2 settings differ: sam status no adapter_mac");
});

test("the bar says when sam isn't installed or can't run", async () => {
  const herdr = new FakeHerdr();
  herdr.macs[LOCAL] = mac({ installed: false, profile: null });
  assert.equal((await herdr.open()).text(), "sam: run sam install");

  const broken = new FakeHerdr();
  broken.macs[LOCAL] = { error: "no such program" };
  assert.equal((await broken.open()).text(), "sam: not available no such program");
});

test("a check of the mod runs nothing", async () => {
  const herdr = new FakeHerdr();
  herdr.checking = true;
  herdr.focused = { terminal: "mcmac/t7" };
  const bar = await herdr.open();

  bar.render();
  assert.deepEqual(herdr.ran, []);
});

test("the bar follows the focused terminal to another machine and back", async () => {
  const herdr = new FakeHerdr();
  herdr.macs.mcmac = mac({ profile: { name: "hybrid" }, differences: [{}] });
  const bar = await herdr.open();

  await bar.focus("mcmac/t7");
  assert.equal(bar.text(), "sam: server mcmac: hybrid 1 setting differs: sam status");

  await bar.focus("t1");
  assert.equal(bar.text(), "sam: server");
  assert.deepEqual(herdr.ran.filter((line) => line.startsWith("mcmac")), ["mcmac: specs-agentic-mode status --json"]);
});

test("a pane without a terminal counts as its space's machine", async () => {
  const herdr = new FakeHerdr();
  herdr.macs.mcmac = mac();
  herdr.spaces = [{ active: false, machine: null }, { active: true, machine: "mcmac" }];
  const bar = await herdr.open();

  await bar.focus(null);
  assert.equal(bar.text(), "sam: server mcmac: server");
});

test("a slow machine doesn't hold up this Mac's profile", async () => {
  const herdr = new FakeHerdr();
  herdr.macs.mcmac = mac({ profile: { name: "hybrid" } });
  const answer = herdr.hold(/^mcmac: /);
  const bar = await herdr.open();

  await bar.focus("mcmac/t7");
  assert.equal(bar.text(), "sam: server mcmac: …");

  herdr.macs[LOCAL].status.profile.name = "laptop";
  await bar.tick();
  assert.equal(bar.text(), "sam: laptop mcmac: …");
  assert.equal(herdr.ran.filter((line) => line.startsWith("mcmac")).length, 1, "one read at a time");

  await answer();
  assert.equal(bar.text(), "sam: laptop mcmac: hybrid");
});

test("an answer from a machine that's no longer focused doesn't show", async () => {
  const herdr = new FakeHerdr();
  herdr.macs.mcmac = mac({ profile: { name: "hybrid" } });
  const answer = herdr.hold(/^mcmac: /);
  const bar = await herdr.open();

  await bar.focus("mcmac/t7");
  await bar.focus("t1");
  await answer();
  assert.equal(bar.text(), "sam: server");
});

test("a failing machine shows its error and leaves this Mac's profile alone", async () => {
  const herdr = new FakeHerdr();
  herdr.macs.mcmac = { error: "mcmac is unreachable" };
  const bar = await herdr.open();

  await bar.focus("mcmac/t7");
  assert.equal(bar.text(), "sam: server mcmac: sam not available");
  assert.deepEqual(bar.tooltips(), ["mcmac is unreachable"]);

  herdr.macs.mcmac = mac();
  await bar.tick();
  assert.equal(bar.text(), "sam: server mcmac: server");
});

test("only Claude sessions on this Mac from before the switch are marked", async () => {
  const herdr = new FakeHerdr();
  const since = new Date(Date.now() - HOUR * 1000).toISOString();
  herdr.macs[LOCAL] = mac({ profile: { name: "server", since }, claude_plugins: PLUGINS_OFF });
  herdr.claude("t1", 500, 2 * HOUR);
  herdr.claude("t2", 501, HOUR / 2);
  herdr.claude("t3", 502, 26 * HOUR);
  // The same process id as t1's, on another machine.
  herdr.claude("mcmac/t7", 500);
  const bar = await herdr.open();

  assert.equal(bar.text(), "sam: server · ↻ 2");
  assert.match(bar.tooltips()[0], /^2 Claude sessions started before/);
  assert.ok(!herdr.ran.some((line) => line.includes("mcmac")), "no program asks about the other machine's session");
});

// A Mac whose active profile turns a plugin off, seen by the bar, with a Claude
// session from after that switch. The clock only moves when the test moves it.
async function reapplying(t) {
  t.mock.timers.enable({ apis: ["Date"], now: Date.parse("2026-01-05T12:00:00Z") });
  const herdr = new FakeHerdr();
  herdr.macs[LOCAL] = mac({ claude_plugins: PLUGINS_OFF });
  herdr.claude("t1", 500, HOUR);
  const bar = await herdr.open();
  assert.equal(bar.text(), "sam: server");

  const wait = (seconds) => t.mock.timers.tick(seconds * 1000);
  // sam keeps since when the profile stays the same.
  const reapply = (plugins) => { herdr.macs[LOCAL].status.claude_plugins = plugins; };
  return { herdr, bar, wait, reapply };
}

test("re-applying a profile with other plugins marks the sessions from before it", async (t) => {
  const { herdr, bar, wait, reapply } = await reapplying(t);

  wait(20);
  reapply({ ...PLUGINS_OFF, "other@market": false });
  // Started after the change, but before the bar sees it.
  wait(5);
  herdr.claude("t2", 501);
  wait(5);
  await bar.tick();
  assert.equal(bar.text(), "sam: server · ↻ 1");

  wait(30);
  await bar.tick();
  assert.equal(bar.text(), "sam: server · ↻ 1", "the mark stays");

  herdr.claude("t1", 502);
  await bar.tick();
  assert.equal(bar.text(), "sam: server", "a restarted session has the new plugins");
});

test("re-applying a profile that no longer sets plugins marks the sessions too", async (t) => {
  const { bar, wait, reapply } = await reapplying(t);

  wait(30);
  reapply(null);
  await bar.tick();
  assert.equal(bar.text(), "sam: server · ↻ 1");
});

test("re-applying from the bar marks every session from before it", async (t) => {
  const { herdr, bar, wait, reapply } = await reapplying(t);
  herdr.onUse = () => { reapply(null); };

  wait(20);
  herdr.claude("t2", 501);
  wait(5);
  herdr.send("agentic-mode.use-server");
  await settle();
  assert.equal(bar.text(), "sam: server · ↻ 2");
});

test("re-applying a profile without a plugin change marks nothing", async (t) => {
  const { herdr, bar, wait } = await reapplying(t);
  herdr.onUse = () => {};

  wait(30);
  herdr.send("agentic-mode.use-server");
  await settle();
  assert.equal(bar.text(), "sam: server");
  await bar.tick();
  assert.equal(bar.text(), "sam: server");
});

test("a plugin change the bar only sees after a restart marks nothing", async (t) => {
  const { herdr, wait, reapply } = await reapplying(t);

  wait(HOUR);
  reapply(null);
  const restarted = await herdr.open();
  assert.equal(restarted.text(), "sam: server");
  wait(30);
  await restarted.tick();
  assert.equal(restarted.text(), "sam: server");

  reapply(PLUGINS_OFF);
  await restarted.tick();
  assert.equal(restarted.text(), "sam: server · ↻ 1", "a change it does see marks again");
});

test("a mark survives a restart of the bar", async (t) => {
  const { herdr, bar, wait, reapply } = await reapplying(t);

  wait(30);
  reapply(null);
  await bar.tick();
  assert.equal((await herdr.open()).text(), "sam: server · ↻ 1");
});

test("a switch from the bar's menu", async () => {
  const herdr = new FakeHerdr();
  const bar = await herdr.open();

  await bar.click("profile");
  assert.equal(herdr.overlays.length, 1);
  assert.ok(herdr.overlays[0].at.y < 900, "the menu opens above the bar");

  const menu = await herdr.open({ ...herdr.overlays[0].props, overlay: "o1" });
  assert.equal(menu.text(), "laptop On the go ● server At home");

  const done = herdr.hold(/ use laptop$/);
  await menu.click("profile-laptop");
  assert.deepEqual(herdr.closed, ["o1"]);
  assert.equal(bar.text(), "sam: switching to laptop…");

  await done();
  assert.equal(bar.text(), "sam: laptop");
  assert.deepEqual(herdr.notifications, [{ title: "Profile laptop", body: "Switched to laptop.", level: "success" }]);
});

test("a refused switch keeps the profile and says why", async () => {
  const herdr = new FakeHerdr();
  herdr.onUse = () => "the live settings differ";
  const bar = await herdr.open();

  await bar.click("profile");
  const menu = await herdr.open({ ...herdr.overlays[0].props, overlay: "o1" });
  await menu.click("profile-laptop");

  assert.equal(bar.text(), "sam: server");
  assert.equal(herdr.notifications[0].body, "the live settings differ");
  assert.equal(herdr.notifications[0].level, "warning");
});

test("a refresh during a switch leaves it in the bar", async () => {
  const herdr = new FakeHerdr();
  const bar = await herdr.open();
  const done = herdr.hold(/ use laptop$/);

  herdr.send("agentic-mode.use-laptop");
  await settle();
  await bar.tick();
  assert.equal(bar.text(), "sam: switching to laptop…");

  await done();
  assert.equal(bar.text(), "sam: laptop");
  await bar.tick();
  assert.equal(bar.text(), "sam: laptop");
});

test("a refresh from before a switch that answers during it changes nothing", async () => {
  const herdr = new FakeHerdr();
  const bar = await herdr.open();
  const answer = herdr.hold(/ status --json$/);
  const done = herdr.hold(/ use laptop$/);

  await bar.tick();
  herdr.send("agentic-mode.use-laptop");
  await answer();
  assert.equal(bar.text(), "sam: switching to laptop…");

  await done();
  assert.equal(bar.text(), "sam: laptop");
});

test("a refresh from before a switch that answers after it changes nothing", async () => {
  const herdr = new FakeHerdr();
  const bar = await herdr.open();
  const answer = herdr.hold(/ status --json$/);

  await bar.tick();
  herdr.send("agentic-mode.use-laptop");
  await settle();
  assert.equal(bar.text(), "sam: laptop");

  await answer();
  assert.equal(bar.text(), "sam: laptop");
});

test("a refresh from before a failed switch changes nothing after it", async () => {
  const herdr = new FakeHerdr();
  herdr.onUse = () => {
    herdr.macs[LOCAL].status.differences = [{}];
    return "pmset failed halfway";
  };
  const bar = await herdr.open();
  const answer = herdr.hold(/ status --json$/);

  await bar.tick();
  herdr.send("agentic-mode.use-laptop");
  await settle();
  assert.equal(bar.text(), "sam: server 1 setting differs: sam status");

  await answer();
  assert.equal(bar.text(), "sam: server 1 setting differs: sam status");
});

test("a failed refresh from before a switch doesn't show its error after it", async () => {
  const herdr = new FakeHerdr();
  const bar = await herdr.open();
  const working = herdr.macs[LOCAL];
  const answers = [herdr.hold(/ status --json$/), herdr.hold(/ profiles --json$/)];

  herdr.macs[LOCAL] = { error: "timed out" };
  await bar.tick();
  herdr.macs[LOCAL] = working;
  herdr.send("agentic-mode.use-laptop");
  await settle();
  for (const answer of answers) await answer();
  assert.equal(bar.text(), "sam: laptop");
});

test("the palette gets an entry per profile, and mod.json keeps the rest", async () => {
  const herdr = new FakeHerdr();
  const path = "/herdr/mods/agentic-mode/mod.json";
  const shipped = readFileSync(new URL("../agentic-mode/mod.json", import.meta.url), "utf8");
  herdr.files[path] = shipped;
  await herdr.open();

  const { palette, ...rest } = JSON.parse(herdr.files[path]);
  assert.deepEqual(palette.map((entry) => entry.command), ["agentic-mode.use-laptop", "agentic-mode.use-server"]);
  const { palette: _, ...expected } = JSON.parse(shipped);
  assert.deepEqual(rest, expected);
});
