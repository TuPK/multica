import assert from "node:assert/strict";
import { test } from "node:test";
import { appendFeatures, planRegistrations } from "./register.mjs";

const lines = (n) => Array.from({ length: n }, (_, i) => `  const fork value ${i} = computeFork(${i}, options);`);

test("planRegistrations gives a new source file an exists check, and skips tests, locales and files already named", () => {
  const plan = planRegistrations({
    added: ["server/internal/new_feature.go", "server/internal/new_feature_test.go", "packages/views/locales/vi/x.json", "server/covered.go"],
    modified: new Map(),
    covered: new Set(["server/covered.go"]),
  });
  assert.deepEqual(plan.contract.map((f) => f.checks), [[{ kind: "exists", path: "server/internal/new_feature.go" }]]);
  assert.deepEqual(plan.inline, []);
});

test("planRegistrations gives a substantive edit to an unnamed existing file inline checks, and leaves small or named edits alone", () => {
  const plan = planRegistrations({
    added: [],
    modified: new Map([
      ["server/a.go", { removed: [], added: lines(20) }],
      ["server/small.go", { removed: [], added: lines(3) }],
      ["server/named.go", { removed: [], added: lines(40) }],
    ]),
    covered: new Set(["server/named.go"]),
    min: 15,
  });
  assert.deepEqual(plan.inline.map((f) => f.id), ["inline:server/a.go"]);
  assert.equal(plan.inline[0].checks.length > 0, true);
});

test("appendFeatures appends entries, keeps the rest of the file byte-for-byte, and rejects a duplicate id", () => {
  const text = `{\n  "_doc": "d",\n  "features": [\n    {\n      "id": "a",\n      "why": "w",\n      "checks": [{ "kind": "exists", "path": "x" }]\n    }\n  ]\n}\n`;
  const entry = { id: "b", why: "w2", checks: [{ kind: "exists", path: "y" }] };
  const next = appendFeatures(text, [entry]);
  assert.equal(JSON.parse(next).features.map((f) => f.id).join(","), "a,b");
  assert.equal(next.startsWith(text.slice(0, text.indexOf("\n  ]\n}"))), true);
  assert.equal(appendFeatures(text, [{ ...entry, id: "a" }]), text);
});

test("appendFeatures works with the 1-space indentation that sync:coverage writes", () => {
  const text = `{\n "features": [\n  {\n   "id": "a",\n   "why": "w",\n   "checks": []\n  }\n ]\n}\n`;
  const next = appendFeatures(text, [{ id: "b", why: "w", checks: [] }]);
  assert.deepEqual(JSON.parse(next).features.map((f) => f.id), ["a", "b"]);
});
