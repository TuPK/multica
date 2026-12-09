// @vitest-environment node
import { spawnSync } from "node:child_process";
import { mkdirSync, mkdtempSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { dirname, join } from "node:path";
import { fileURLToPath, pathToFileURL } from "node:url";
import { afterEach, describe, expect, it } from "vitest";

const script = fileURLToPath(new URL("../../../catalog/skills/builtin/sdlc-delivery-core/scripts/find-ruling.mjs", import.meta.url));

const dirs: string[] = [];
afterEach(() => {
  for (const d of dirs.splice(0)) rmSync(d, { recursive: true, force: true });
});

function repo(files: Record<string, string>): string {
  const dir = mkdtempSync(join(tmpdir(), "ruling-"));
  dirs.push(dir);
  for (const [rel, text] of Object.entries(files)) {
    mkdirSync(dirname(join(dir, rel)), { recursive: true });
    writeFileSync(join(dir, rel), text);
  }
  return dir;
}

const run = (...args: string[]) => spawnSync(process.execPath, [script, ...args], { encoding: "utf8" });

describe("find-ruling", () => {
  it("ranks lines that match more terms first", async () => {
    const { rankHits } = await import(pathToFileURL(script).href);
    const lines = [
      { file: "a.md", line: 1, text: "sprite size" },
      { file: "a.md", line: 2, text: "Sprite changes by AGE" },
      { file: "a.md", line: 3, text: "unrelated" },
    ];
    expect(rankHits(lines, ["sprite", "age"]).map((h: { line: number; score: number }) => [h.line, h.score])).toEqual([
      [2, 2],
      [1, 1],
    ]);
  });

  it("searches rulings, assumptions, ADR files and architecture docs only", () => {
    const dir = repo({
      "docs/sdlc/rulings.md": "R-1 sprite by age\n",
      "docs/sdlc/assumptions.md": "A-1 sprite default\n",
      "docs/adr/0005-art.md": "sprite sheets\n",
      "docs/planning/architecture-web.md": "sprite loader\n",
      "docs/readme.md": "sprite elsewhere\n",
      "src/sprite.md": "sprite code\n",
    });
    const result = run("--repo", dir, "SPRITE");
    expect(result.status).toBe(0);
    expect(result.stdout.trim().split("\n").sort()).toEqual([
      "docs/adr/0005-art.md:1: sprite sheets",
      "docs/planning/architecture-web.md:1: sprite loader",
      "docs/sdlc/assumptions.md:1: A-1 sprite default",
      "docs/sdlc/rulings.md:1: R-1 sprite by age",
    ]);
  });

  it("prints at most 20 lines", () => {
    const dir = repo({ "docs/sdlc/rulings.md": "sprite\n".repeat(30) });
    expect(run("--repo", dir, "sprite").stdout.trim().split("\n")).toHaveLength(20);
  });

  it("prints none and exits 0 when nothing matches", () => {
    const result = run("--repo", repo({}), "sprite");
    expect([result.status, result.stdout.trim()]).toEqual([0, "none"]);
  });

  it("exits 2 without terms or on an unknown flag", () => {
    expect(run().status).toBe(2);
    expect(run("--nope", "x").status).toBe(2);
  });
});
