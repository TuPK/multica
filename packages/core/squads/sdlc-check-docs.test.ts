// @vitest-environment node
import { spawnSync } from "node:child_process";
import { mkdirSync, mkdtempSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";
import { afterEach, describe, expect, it } from "vitest";
// @ts-expect-error plain Node script without types
import { parseRetiredTerms } from "../../../catalog/skills/builtin/sdlc-harness/scripts/check-docs.mjs";

const script = fileURLToPath(new URL("../../../catalog/skills/builtin/sdlc-harness/scripts/check-docs.mjs", import.meta.url));

const dirs: string[] = [];
afterEach(() => {
  for (const d of dirs.splice(0)) rmSync(d, { recursive: true, force: true });
});

function repo(files: Record<string, string>) {
  const dir = mkdtempSync(join(tmpdir(), "check-docs-"));
  dirs.push(dir);
  for (const [rel, text] of Object.entries(files)) {
    mkdirSync(dirname(join(dir, rel)), { recursive: true });
    writeFileSync(join(dir, rel), text);
  }
  return dir;
}

function run(dir: string) {
  const res = spawnSync("node", [script, "--repo", dir], { encoding: "utf8" });
  return { code: res.status, hits: JSON.parse(res.stdout).hits as Record<string, unknown>[] };
}

const TERMS = { "docs/sdlc/retired-terms.md": "# Retired\n\n- `Realtime Presence` — retired by ADR-0008\n" };

describe("check-docs", () => {
  it("parses retired terms", () => {
    expect(parseRetiredTerms("- `Realtime Presence` — retired by ADR-0008")).toEqual([{ term: "Realtime Presence", by: "ADR-0008" }]);
  });

  it("reports a retired term in docs and source with file and line, exit 1", () => {
    const dir = repo({
      ...TERMS,
      "docs/design.md": "# Design\n\nUses realtime presence for the lobby.\n",
      "src/lobby.ts": "// Realtime Presence channel\n",
    });
    const { code, hits } = run(dir);
    expect(code).toBe(1);
    expect(hits.map((h) => `${h.file}:${h.line} ${h.term} ${h.by}`)).toEqual([
      "docs/design.md:3 Realtime Presence ADR-0008",
      "src/lobby.ts:1 Realtime Presence ADR-0008",
    ]);
    for (const h of hits) expect(h).toMatchObject({ what: expect.any(String), why: expect.any(String), fix: expect.any(String) });
  });

  it("skips the retired-terms file itself, ADRs, .git, node_modules, binaries and large files", () => {
    const dir = repo({
      ...TERMS,
      "docs/adr/0008-presence.md": "Retire Realtime Presence.\n",
      "docs/design/adrs/old.md": "Realtime Presence\n",
      "docs/ADR-0008-presence.md": "Realtime Presence\n",
      ".git/notes.md": "Realtime Presence\n",
      "node_modules/pkg/index.js": "Realtime Presence\n",
      "assets/logo.svg": "Realtime Presence\n",
      "src/big.json": `"Realtime Presence"${" ".repeat(1024 * 1024)}`,
    });
    expect(run(dir)).toEqual({ code: 0, hits: [] });
  });

  it("exits 0 when there is no retired-terms file", () => {
    expect(run(repo({ "docs/design.md": "Realtime Presence\n" }))).toEqual({ code: 0, hits: [] });
  });

  it("exits 2 on an unknown flag", () => {
    expect(spawnSync("node", [script, "--nope"], { encoding: "utf8" }).status).toBe(2);
  });
});
