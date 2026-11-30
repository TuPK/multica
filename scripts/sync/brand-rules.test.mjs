import assert from "node:assert/strict";
import { test } from "node:test";
import { bareUpstreamName, brand, brandCli, brandFor, canon, canonFor, isDisplaySurface } from "./brand-rules.mjs";

test("brand() renames prose and keeps every identifier spelling", () => {
  const renamed = [
    ["Welcome to Multica.", "Welcome to Delegora."],
    ["Multica는 좋다", "Delegora는 좋다"],
    ['"title": "Multica"', '"title": "Delegora"'],
    ["Multica's agents", "Delegora's agents"],
    ["@Multica Bot hello", "@Delegora Bot hello"],
    ["/Applications/Multica.app/Contents", "/Applications/Delegora.app/Contents"],
  ];
  for (const [from, to] of renamed) assert.equal(brand(from), to);
  const kept = [
    "@multica/core",
    "X-Multica-Workspace",
    "Multica-Agent: a",
    "MULTICA_TOKEN",
    "MulticaFoo",
    "Multica_x",
    "https://multica.ai/docs",
    "github.com/multica-ai/multica",
    "api/Multica",
    "a.Multica",
    "Multica Canary",
    "the Multica License",
    "© Multica",
    "Copyright 2026 Multica",
    "(c) Multica",
  ];
  for (const s of kept) assert.equal(brand(s), s, s);
});

test("brandCli() renames command tokens and keeps paths, config dirs and env names", () => {
  const renamed = [
    ["run `multica login` now", "run `delegora login` now"],
    ["multica daemon start", "delegora daemon start"],
    ['fmt.Sprintf("multica login --profile %s", p)', 'fmt.Sprintf("delegora login --profile %s", p)'],
    ['Use:           "multica",', 'Use:           "delegora",'],
    ['SetVersionTemplate("multica {{.Version}}\n")', 'SetVersionTemplate("delegora {{.Version}}\n")'],
    ['"multica --profile " + x', '"delegora --profile " + x'],
  ];
  for (const [from, to] of renamed) assert.equal(brandCli(from), to, from);
  const kept = [
    "~/.multica/config.json",
    "dsh --profile multica --probe",
    "the `multica` profile is installed",
    "server/cmd/multica/main.go",
    "github.com/multica-ai/multica/server",
    "MULTICA_TOKEN=abc",
    "multica-ocf-adapter: failed",
    "multica_task_id",
    "@multica/core",
    'Namespace: "multica",',
  ];
  for (const s of kept) assert.equal(brandCli(s), s, s);
});

test("brandFor() and canonFor() apply the command rule only on CLI surfaces", () => {
  assert.equal(brandFor("README.md", "multica login"), "delegora login");
  assert.equal(brandFor("server/internal/cli/x.go", "multica login"), "delegora login");
  assert.equal(brandFor(".github/workflows/ci.yml", "multica login"), "multica login");
  assert.equal(canonFor("scripts/install.sh", "delegora setup"), "multica setup");
  assert.equal(canonFor(".github/workflows/ci.yml", "delegora setup"), "delegora setup");
});

test("canon() and brand() round-trip plain prose", () => {
  const s = "Delegora runs your agents.";
  assert.equal(canon(s), "Multica runs your agents.");
  assert.equal(brand(canon(s)), s);
});

test("bareUpstreamName() reports lines the rule would rename", () => {
  const hits = bareUpstreamName("ok\nWelcome to Multica\nmultica login\nplain\n");
  assert.deepEqual(hits, [
    { line: 2, text: "Welcome to Multica" },
    { line: 3, text: "multica login" },
  ]);
});

test("isDisplaySurface() matches reader-facing files only", () => {
  assert.ok(isDisplaySurface("packages/views/locales/en/auth.json"));
  assert.ok(isDisplaySurface("README.zh.md"));
  assert.ok(isDisplaySurface("apps/docs/content/docs/agents.mdx"));
  assert.ok(!isDisplaySurface("server/internal/daemon/daemon.go"));
  assert.ok(!isDisplaySurface("LICENSE"));
});
