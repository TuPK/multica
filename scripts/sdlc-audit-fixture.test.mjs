import assert from "node:assert/strict";
import { execFileSync, spawn } from "node:child_process";
import { mkdtempSync, readFileSync, rmSync } from "node:fs";
import { createServer } from "node:net";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { after, test } from "node:test";
import { build } from "../e2e/sdlc-audit/build-fixture.mjs";

const out = build(mkdtempSync(join(tmpdir(), "audit-fixture-")));
after(() => rmSync(out, { recursive: true, force: true }));
const git = (...args) => execFileSync("git", args, { cwd: out, encoding: "utf8" }).trim();
const defects = JSON.parse(readFileSync(new URL("../e2e/sdlc-audit/defects.json", import.meta.url), "utf8"));

const freePort = () =>
  new Promise((done) => {
    const s = createServer().listen(0, "127.0.0.1", () => {
      const { port } = s.address();
      s.close(() => done(port));
    });
  });

test("the fixture has two tagged versions with stable commit ids", () => {
  assert.deepEqual(git("tag").split("\n"), ["v1.0.0", "v1.1.0"]);
  const again = build(mkdtempSync(join(tmpdir(), "audit-fixture-")));
  assert.equal(execFileSync("git", ["rev-parse", "HEAD"], { cwd: again, encoding: "utf8" }).trim(), git("rev-parse", "HEAD"));
  rmSync(again, { recursive: true, force: true });
});

test("the list of defects is well formed", () => {
  assert.equal(defects.filter((d) => d.id.startsWith("DEF-")).length, 38);
  assert.equal(new Set(defects.map((d) => d.id)).size, defects.length);
  for (const d of defects) {
    assert.ok(["critical", "high", "medium", "low"].includes(d.severity), d.id);
    assert.ok(["code", "docs", "trace", "test", "perf", "ops"].includes(d.area), d.id);
    assert.ok(d.locate, d.id);
  }
});

test("the app serves the seeded runtime defects", async () => {
  const port = await freePort();
  const app = spawn(process.execPath, ["server.mjs"], { cwd: out, env: { ...process.env, PORT: String(port) } });
  after(() => app.kill());
  await new Promise((done) => app.stdout.once("data", done));
  const base = `http://127.0.0.1:${port}`;
  const login = await fetch(`${base}/login`, { method: "POST", body: JSON.stringify({ username: "tester", password: "demo-pass" }) });
  const headers = { cookie: login.headers.get("set-cookie").split(";")[0] };
  const get = async (path) => (await fetch(base + path, { headers })).json();

  const started = performance.now();
  await get("/orders");
  assert.ok(performance.now() - started >= 790, "DEF-25");
  const cancel = await fetch(`${base}/orders/1/cancel`, { method: "POST", headers });
  assert.equal(cancel.status, 200);
  assert.equal((await get("/orders/1")).status, "new", "DEF-23");
  assert.notEqual((await get("/search?code=DS-1001"))[0].code, "DS-1001", "DEF-22");
  assert.equal((await fetch(`${base}/admin`, { headers })).status, 200, "DEF-29");
  assert.equal((await fetch(`${base}/orders`)).status, 401);
});
