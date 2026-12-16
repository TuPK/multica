import { test } from "node:test";
import assert from "node:assert/strict";
import { execFileSync } from "node:child_process";
import { mkdtempSync, rmSync } from "node:fs";
import { tmpdir } from "node:os";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";

const script = join(dirname(fileURLToPath(import.meta.url)), "version.sh");

// Make a throwaway repository whose one commit has the given committer date.
function versionFor(committerDate) {
  const repo = mkdtempSync(join(tmpdir(), "delegora-version-"));
  try {
    const env = {
      ...process.env,
      GIT_AUTHOR_NAME: "test",
      GIT_AUTHOR_EMAIL: "test@example.invalid",
      GIT_COMMITTER_NAME: "test",
      GIT_COMMITTER_EMAIL: "test@example.invalid",
      GIT_AUTHOR_DATE: committerDate,
      GIT_COMMITTER_DATE: committerDate,
    };
    execFileSync("git", ["init", "-q"], { cwd: repo, env });
    execFileSync("git", ["commit", "-q", "--allow-empty", "-m", "x"], { cwd: repo, env });
    return execFileSync("bash", [script], { cwd: repo, env, encoding: "utf8" }).trim();
  } finally {
    rmSync(repo, { recursive: true, force: true });
  }
}

test("uses the UTC date and minute of the day", () => {
  assert.equal(versionFor("2026-12-16T00:54:00Z"), "1.261216.54");
});

test("converts the commit time to UTC before formatting", () => {
  // 2026-01-02 00:00 in UTC+7 is 2026-01-01 17:00 UTC: 17 * 60 = 1020 minutes.
  assert.equal(versionFor("2026-01-02T00:00:00+07:00"), "1.260101.1020");
});
