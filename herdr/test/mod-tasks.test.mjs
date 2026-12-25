import assert from "node:assert/strict";
import { spawnSync } from "node:child_process";
import {
  appendFileSync, cpSync, existsSync, lstatSync, mkdirSync, mkdtempSync, readFileSync, readdirSync, rmSync, statSync, symlinkSync,
  utimesSync, writeFileSync,
} from "node:fs";
import { tmpdir } from "node:os";
import { dirname, join } from "node:path";
import { test } from "node:test";

const HERDR = join(import.meta.dirname, "..");
const BLOCK = { id: "agentic-mode", type: "block", content: { mod: "agentic-mode" } };

// Like the real one: writes its files next to the mod, and fails on a broken one.
const HERDR_APP = `#!/bin/sh
echo "$@" >>"$0.log"
[ "$1" = check ] || exit 9
echo types >"$2/gpui-kit.d.ts"
if grep -q BROKEN "$2/main.js"; then echo "check failed: $2" >&2; exit 1; fi
echo "check passed: $2"
`;

// A checkout and a Herdr folder, both in a path with spaces.
function setup(t) {
  const root = mkdtempSync(join(tmpdir(), "herdr mod "));
  t.after(() => rmSync(root, { recursive: true }));

  const checkout = join(root, "my checkout", "herdr");
  mkdirSync(checkout, { recursive: true });
  cpSync(join(HERDR, "mod.sh"), join(checkout, "mod.sh"));
  for (const file of ["main.js", "mod.json"]) {
    cpSync(join(HERDR, "agentic-mode", file), join(checkout, "agentic-mode", file));
  }

  const bin = join(root, "bin");
  write(join(bin, "herdr-app"), HERDR_APP, { mode: 0o755 });

  const home = join(root, "home");
  const app = join(home, ".config", "herdr-app");
  const env = { PATH: `${bin}:/usr/bin:/bin`, HOME: home };
  const mod = join(app, "mods", "agentic-mode");
  return {
    root, app, mod, env,
    source: join(checkout, "agentic-mode"),
    log: () => read(join(bin, "herdr-app.log")),
    run(task) {
      const { status, stdout, stderr } = spawnSync("sh", [join(checkout, "mod.sh"), task], { env, encoding: "utf8" });
      return { code: status, stdout, stderr };
    },
  };
}

function write(path, text, options) {
  mkdirSync(dirname(path), { recursive: true });
  writeFileSync(path, text, options);
}

const read = (path) => readFileSync(path, "utf8");

// What the mod does to its own mod.json when it has read the profiles.
function rewritePalette(path) {
  const json = JSON.parse(read(path));
  json.palette = [{ title: "Profile: travel", command: "agentic-mode.use-travel", words: "sam" }];
  writeFileSync(path, `${JSON.stringify(json, null, 2)}\n`);
}

test("install copies the two files of the mod and checks both versions", (t) => {
  const s = setup(t);
  const { code, stdout } = s.run("install");

  assert.equal(code, 0);
  for (const file of ["main.js", "mod.json"]) assert.equal(read(join(s.mod, file)), read(join(s.source, file)));
  assert.deepEqual(readdirSync(s.mod).sort(), ["gpui-kit.d.ts", "main.js", "mod.json"]);
  assert.equal(s.log(), `check ${s.source}\ncheck ${s.mod}\n`);
  assert.match(stdout, /Herdr docks the bar at the bottom/);
});

test("install and update a second time change nothing", (t) => {
  const s = setup(t);
  s.run("install");
  rewritePalette(join(s.mod, "mod.json"));
  const before = read(join(s.mod, "mod.json"));

  for (const task of ["install", "update", "update"]) {
    const { code, stdout } = s.run(task);
    assert.equal(code, 0, task);
    assert.match(stdout, /already the one of this checkout/);
  }
  assert.equal(read(join(s.mod, "mod.json")), before, "the palette the mod wrote stays");
  assert.ok(!existsSync(join(s.mod, "agentic-mode")));
});

test("update replaces the files that differ", (t) => {
  const s = setup(t);
  s.run("install");
  appendFileSync(join(s.source, "main.js"), "// new\n");

  const { code, stdout } = s.run("update");
  assert.equal(code, 0);
  assert.match(stdout, /^Copied to .*: main\.js$/m);
  assert.match(read(join(s.mod, "main.js")), /\/\/ new\n$/);

  const json = JSON.parse(read(join(s.source, "mod.json")));
  writeFileSync(join(s.source, "mod.json"), JSON.stringify({ ...json, size: 30 }, null, 2));
  assert.match(s.run("update").stdout, /^Copied to .*: mod\.json$/m);
  assert.equal(JSON.parse(read(join(s.mod, "mod.json"))).size, 30);
});

test("a broken checkout changes nothing in Herdr", (t) => {
  const s = setup(t);
  const source = read(join(s.source, "main.js"));
  writeFileSync(join(s.source, "main.js"), "BROKEN");
  assert.equal(s.run("install").code, 1);
  assert.ok(!existsSync(s.app));

  writeFileSync(join(s.source, "main.js"), source);
  s.run("install");
  writeFileSync(join(s.source, "main.js"), "BROKEN");
  for (const task of ["install", "update"]) {
    const { code, stderr } = s.run(task);
    assert.equal(code, 1, task);
    assert.match(stderr, /nothing in Herdr changed/);
  }
  assert.equal(read(join(s.mod, "main.js")), source);
});

test("update and refresh without the mod say which task to use", (t) => {
  const s = setup(t);
  for (const task of ["update", "refresh"]) {
    const { code, stderr } = s.run(task);
    assert.equal(code, 1, task);
    assert.match(stderr, /task mod:install/);
  }
  assert.ok(!existsSync(s.app));
});

test("refresh saves main.js again without changing it", (t) => {
  const s = setup(t);
  s.run("install");
  const main = join(s.mod, "main.js");
  const text = read(main);

  for (let i = 0; i < 2; i++) {
    utimesSync(main, 0, 0);
    assert.equal(s.run("refresh").code, 0);
    assert.notEqual(statSync(main).mtimeMs, 0);
  }
  assert.equal(read(main), text);
  assert.deepEqual(readdirSync(s.mod).sort(), ["gpui-kit.d.ts", "main.js", "mod.json"]);
});

test("remove takes only the mod's folder, twice in a row", (t) => {
  const s = setup(t);
  s.run("install");
  const kept = {
    "mods/other/main.js": "other",
    "mods/agentic-mode-2/main.js": "copy",
    "layouts/mine.json": JSON.stringify({ children: [BLOCK] }, null, 2),
    "layouts/other.json": "{}",
    "seen.json": '["agentic-mode"]',
    "keys.json": '{"global":{"ctrl-alt-p":"agentic-mode.menu"}}',
  };
  for (const [path, text] of Object.entries(kept)) write(join(s.app, path), text);

  const { code, stdout } = s.run("remove");
  assert.equal(code, 0);
  assert.ok(!existsSync(s.mod));
  for (const [path, text] of Object.entries(kept)) assert.equal(read(join(s.app, path)), text, path);
  assert.match(stdout, /Its block is still in:\n {2}.*mine\.json\n/);
  assert.doesNotMatch(stdout, /other\.json/);
  assert.match(stdout, /A key for it is still in .*keys\.json/);

  const again = s.run("remove");
  assert.equal(again.code, 0);
  assert.match(again.stdout, /isn't installed/);
});

test("install says where the bar is once Herdr has seen the mod", (t) => {
  const s = setup(t);
  write(join(s.app, "seen.json"), '["agentic-mode","agents"]');
  write(join(s.app, "layouts", "mine.json"), "{}");
  const without = s.run("install").stdout;
  assert.match(without, /There is no bar yet/);
  assert.match(without, /"content": { "mod": "agentic-mode" }/);

  write(join(s.app, "layouts", "mine.json"), JSON.stringify({ children: [BLOCK] }));
  assert.match(s.run("update").stdout, /The bar shows in .*:\n {2}.*mine\.json/);
});

test("a linked mod is never written through, and remove takes only the link", (t) => {
  const s = setup(t);
  mkdirSync(dirname(s.mod), { recursive: true });
  symlinkSync(s.source, s.mod);

  for (const task of ["install", "update", "refresh"]) {
    const { code, stderr } = s.run(task);
    assert.equal(code, 1, task);
    assert.match(stderr, /is a link/);
  }

  assert.equal(s.run("remove").code, 0);
  assert.equal(lstatSync(s.mod, { throwIfNoEntry: false }), undefined);
  assert.ok(existsSync(join(s.source, "main.js")));
});

test("HERDR_APP_HOME picks another folder, and has to be absolute", (t) => {
  const s = setup(t);
  const other = join(s.root, "another home");
  s.env.HERDR_APP_HOME = other;
  assert.equal(s.run("install").code, 0);
  assert.ok(existsSync(join(other, "mods", "agentic-mode", "main.js")));
  assert.ok(!existsSync(s.app));

  s.env.HERDR_APP_HOME = "relative";
  for (const task of ["install", "remove"]) {
    const { code, stderr } = s.run(task);
    assert.equal(code, 1, task);
    assert.match(stderr, /absolute path/);
  }
});

test("without herdr-app the tasks stop and say so", (t) => {
  const s = setup(t);
  s.env.PATH = "/usr/bin:/bin";
  for (const task of ["install", "update", "refresh", "remove"]) {
    const { code, stderr } = s.run(task);
    assert.equal(code, 1, task);
    assert.match(stderr, /herdr-app isn't on the PATH/);
  }
  assert.ok(!existsSync(s.app));
});
