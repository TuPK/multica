// @vitest-environment node
import { createHash } from "node:crypto";
import { existsSync, mkdtempSync, rmSync, statSync } from "node:fs";
import { createServer, type Server } from "node:http";
import type { AddressInfo } from "node:net";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { fileURLToPath, pathToFileURL } from "node:url";
import { afterEach, describe, expect, it } from "vitest";

const script = fileURLToPath(new URL("../../../catalog/skills/builtin/sdlc-code-review/scripts/verify-change.mjs", import.meta.url));
const VERSION = "v1.14.9";
const ASSET = "opencodereview-linux-amd64";

const dirs: string[] = [];
const servers: Server[] = [];
afterEach(async () => {
  for (const d of dirs.splice(0)) rmSync(d, { recursive: true, force: true });
  await Promise.all(servers.splice(0).map((s) => new Promise((r) => s.close(r))));
});

const fakeBinary = (version: string) => Buffer.from(`#!/bin/sh\nif [ "$1" = "--version" ]; then echo "open-code-review ${version} (abc1234)"; fi\n`);
const sha = (b: Buffer) => createHash("sha256").update(b).digest("hex");

function tempHome() {
  const d = mkdtempSync(join(tmpdir(), "verify-change-"));
  dirs.push(d);
  return d;
}

async function serve(body: Buffer) {
  const state = { requests: 0 };
  const server = createServer((_req, res) => {
    state.requests++;
    res.end(body);
  });
  servers.push(server);
  await new Promise<void>((r) => server.listen(0, "127.0.0.1", r));
  const releaseBase = `http://127.0.0.1:${(server.address() as AddressInfo).port}`;
  return { state, releaseBase };
}

async function closedPortBase() {
  const server = createServer();
  await new Promise<void>((r) => server.listen(0, "127.0.0.1", r));
  const port = (server.address() as AddressInfo).port;
  await new Promise((r) => server.close(r));
  return `http://127.0.0.1:${port}`;
}

const makePin = (releaseBase: string, sha256: string) => ({
  version: VERSION,
  releaseBase,
  platforms: { "linux-amd64": { asset: ASSET, sha256 } },
});

async function ensure(args: Record<string, unknown>) {
  const mod = await import(pathToFileURL(script).href);
  return mod.ensureOcrBinary({ platform: "linux", arch: "x64", ...args });
}

const targetOf = (home: string) => join(home, ".delegora", "tools", "ocr", VERSION, ASSET);

describe.skipIf(process.platform === "win32")("ensureOcrBinary", () => {
  it("uses a valid cached binary without any request", async () => {
    const good = fakeBinary(VERSION);
    const { state, releaseBase } = await serve(good);
    const home = tempHome();
    const pin = makePin(releaseBase, sha(good));
    expect((await ensure({ pin, home })).downloaded).toBe(true);
    state.requests = 0;
    const r = await ensure({ pin, home });
    expect(r).toMatchObject({ ok: true, downloaded: false });
    expect(state.requests).toBe(0);
  });

  it("rejects a binary reporting the wrong version and removes it", async () => {
    const bad = fakeBinary("v0.0.1");
    const { releaseBase } = await serve(bad);
    const home = tempHome();
    const r = await ensure({ pin: makePin(releaseBase, sha(bad)), home });
    expect(r).toMatchObject({ ok: false, status: "NOT_RUN", class: "tooling" });
    expect(existsSync(targetOf(home))).toBe(false);
  });

  it("rejects a checksum mismatch and leaves no files", async () => {
    const { releaseBase } = await serve(fakeBinary(VERSION));
    const home = tempHome();
    const r = await ensure({ pin: makePin(releaseBase, sha(Buffer.from("other"))), home });
    expect(r).toMatchObject({ ok: false, status: "NOT_RUN", class: "tooling" });
    expect(r.reason).toMatch(/checksum/i);
    expect(existsSync(targetOf(home))).toBe(false);
    expect(existsSync(`${targetOf(home)}.part`)).toBe(false);
  });

  it("returns NOT_RUN when the network is unreachable", async () => {
    const good = fakeBinary(VERSION);
    const home = tempHome();
    const r = await ensure({ pin: makePin(await closedPortBase(), sha(good)), home });
    expect(r).toMatchObject({ ok: false, status: "NOT_RUN", class: "tooling" });
  });

  it("downloads, verifies and installs an executable binary", async () => {
    const good = fakeBinary(VERSION);
    const { releaseBase } = await serve(good);
    const home = tempHome();
    const r = await ensure({ pin: makePin(releaseBase, sha(good)), home });
    expect(r).toMatchObject({ ok: true, downloaded: true, path: targetOf(home) });
    expect(statSync(r.path).mode & 0o111).not.toBe(0);
  });

  it("returns NOT_RUN for an unsupported platform without requests", async () => {
    const good = fakeBinary(VERSION);
    const { state, releaseBase } = await serve(good);
    const r = await ensure({ pin: makePin(releaseBase, sha(good)), home: tempHome(), platform: "freebsd" });
    expect(r).toMatchObject({ ok: false, status: "NOT_RUN", class: "tooling" });
    expect(state.requests).toBe(0);
  });
});
