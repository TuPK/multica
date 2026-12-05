import assert from "node:assert/strict";
import { test } from "node:test";
import { translate, translatePath, translateCommit } from "./identifiers.mjs";
import { makeRepo } from "./testlib.mjs";

test("translate renames identifiers the fork renamed", () => {
  const cases = {
    'import { api } from "@multica/core/api";': 'import { api } from "@delegora/core/api";',
    '"github.com/multica-ai/multica/server/internal/auth"': '"github.com/TuPK/multica/server/internal/auth"',
    'os.Getenv("MULTICA_SERVER_URL")': 'os.Getenv("DELEGORA_SERVER_URL")',
    "X-Multica-Client": "X-Delegora-Client",
    "run `multica login` in ~/.multica": "run `delegora login` in ~/.delegora",
    "https://app.multica.ai/x": "https://app.delegora.io.vn/x",
    "binding.MulticaUserID": "binding.DelegoraUserID",
  };
  for (const [from, to] of Object.entries(cases)) assert.equal(translate(from), to, from);
});

test("translate keeps names that exist outside the repository or hold data", () => {
  for (const s of [
    "https://github.com/multica-ai/multica/issues",
    "github.com/TuPK/multica",
    "brew install multica-ai/tap/multica",
    "oci://ghcr.io/multica-ai/charts/multica",
    "@multica-ai/dsh-runtime",
    'json:"multica_user_id"',
    "multica-sealed:v1:",
    "multica_pgdata",
    "multica_engine_test",
    "https://multica-api.copilothub.ai/api",
    "Copyright (c) 2025 Multica",
  ]) assert.equal(translate(s), s);
});

test("translatePath renames paths except history", () => {
  assert.equal(translatePath("server/cmd/multica/cmd_login.go"), "server/cmd/delegora/cmd_login.go");
  assert.equal(translatePath("server/migrations/001_multica.up.sql"), "server/migrations/001_multica.up.sql");
});

test("translateCommit rewrites contents and paths of a tree, leaving history and binaries alone", () => {
  const r = makeRepo("");
  r.write("cmd/multica/a.go", 'import "@multica/x"\n');
  r.write("server/migrations/1.sql", "-- multica\n");
  r.write("LICENSE", "Multica\n");
  r.write("bin.dat", "\0multica");
  r.commit("c");
  const out = translateCommit(r.dir, "HEAD");
  const files = r.git("ls-tree", "-r", "--name-only", out).trim().split("\n").sort();
  assert.deepEqual(files, ["LICENSE", "bin.dat", "cmd/delegora/a.go", "server/migrations/1.sql", ".gitattributes"].filter((f) => files.includes(f)).sort());
  assert.ok(files.includes("cmd/delegora/a.go") && !files.includes("cmd/multica/a.go"));
  assert.equal(r.git("show", `${out}:cmd/delegora/a.go`), 'import "@delegora/x"\n');
  assert.equal(r.git("show", `${out}:server/migrations/1.sql`), "-- multica\n");
  assert.equal(r.git("show", `${out}:LICENSE`), "Multica\n");
  assert.equal(r.git("show", `${out}:bin.dat`), "\0multica");
  r.cleanup();
});
