import assert from "node:assert/strict";
import { test } from "node:test";
import { areaOf, grade, overlaps, standing } from "../e2e/sdlc-audit/grade.mjs";

const defect = (id, area, locate, severity = "high") => ({ id, area, locate, severity, summary: id });
const finding = (id, criterion, quote, extra = {}) => ({ id, criterion, severity: "high", statement: "s", evidence: [{ type: "code", quote }], ...extra });

test("a defect is found by a finding of its area that shows the place", () => {
  const got = grade(
    [defect("DEF-01", "code", "/cancel"), defect("DEF-02", "ops", "api_key", "critical"), defect("DEF-03", "docs", "OA"), defect("TRAP-01", "docs", "x")],
    [finding("CODE-001", "COD-1", "app.post('/orders/:id/Cancel')"), finding("CODE-002", "COD-1", "api_key: 1"), finding("DOCS-001", "srs/SRS-001", "oa.md")],
  );
  assert.deepEqual(got.found, [{ defect: "DEF-01", finding: "CODE-001" }, { defect: "DEF-03", finding: "DOCS-001" }]);
  assert.deepEqual(got.missed.map((d) => d.id), ["DEF-02"]);
  assert.deepEqual(got.criticalMissed, ["DEF-02"]);
  assert.deepEqual(got.unmatched.map((f) => f.id), ["CODE-002"]);
});

test("a finding that fits two defects counts for one, and leaves the other to another finding", () => {
  const defects = [defect("DEF-01", "code", "total"), defect("DEF-02", "code", "phone")];
  assert.equal(grade(defects, [finding("CODE-001", "COD-2", "total phone")]).found.length, 1);
  assert.equal(grade(defects, [finding("CODE-001", "COD-2", "total phone"), finding("CODE-002", "COD-2", "total")]).found.length, 2);
});

test("only the last word on a finding counts", () => {
  const first = finding("CODE-001", "COD-1", "a");
  assert.deepEqual(standing([first, { ...first, revision: 1, status: "withdrawn" }]), []);
});

test("tests that shared the environment are named", () => {
  const at = (key, started, ended) => ({ key, started, ended });
  assert.deepEqual(overlaps([at("web", "T1", "T3"), at("page", "T3", "T5"), at("load", "T4", "T6"), at("ux~1", "T1", "T9")]), [["page", "load"]]);
});

test("a finding of the tool belongs to the area of its checklist", () => {
  const area = (criterion) => areaOf({ id: "TOOL-IDS-X", criterion });
  assert.deepEqual([area("appraisal/APPRAISAL-006"), area("testcase/TESTCASE-005"), area("rtm/RTM-001")], ["docs", "test", "trace"]);
});
