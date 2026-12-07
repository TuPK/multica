// @vitest-environment node
import { describe, expect, it } from "vitest";
import type { IssueFlowTask } from "../types";
import { summarizeGates } from "./gate-summary";

function gateTask(overrides: Partial<IssueFlowTask> = {}): IssueFlowTask {
  return {
    issue_id: "sub-1",
    identifier: "MUL-1",
    step: "review",
    task: "docs_gate",
    round: 1,
    kind: "gate",
    status: "done",
    outcome: null,
    assignee_id: null,
    closed_at: null,
    ...overrides,
  };
}

describe("summarizeGates", () => {
  it("counts only gate tasks", () => {
    const summary = summarizeGates(
      [
        gateTask({ kind: "work", outcome: "approved", issue_id: "work-1" }),
        gateTask({ outcome: "approved", issue_id: "gate-1" }),
      ],
      {},
    );

    expect(summary.total).toBe(1);
    expect(summary.checks.map((check) => check.issueId)).toEqual(["gate-1"]);
  });

  it("keeps only the latest round of each checkpoint", () => {
    const summary = summarizeGates(
      [
        gateTask({ round: 1, outcome: "rejected", issue_id: "gate-r1" }),
        gateTask({ round: 2, outcome: "approved", issue_id: "gate-r2" }),
      ],
      {},
    );

    expect(summary).toMatchObject({ passed: 1, total: 1 });
    expect(summary.checks).toEqual([
      { issueId: "gate-r2", title: "docs_gate", state: "passed" },
    ]);
  });

  it("counts each instance of a fanned-out checkpoint separately", () => {
    const summary = summarizeGates(
      [
        gateTask({ instance: 1, outcome: "approved", issue_id: "gate-1" }),
        gateTask({ instance: 2, outcome: "approved", issue_id: "gate-2" }),
      ],
      {},
    );

    expect(summary).toMatchObject({ passed: 2, total: 2 });
  });

  it("maps each verdict to its plain-language state", () => {
    const summary = summarizeGates(
      [
        gateTask({ task: "a", outcome: "approved", issue_id: "1" }),
        gateTask({ task: "b", outcome: "rejected", issue_id: "2" }),
        gateTask({ task: "c", outcome: "blocked", issue_id: "3" }),
        gateTask({ task: "d", outcome: null, closed_at: null, issue_id: "4" }),
        gateTask({ task: "e", outcome: null, closed_at: "2026-12-07T01:00:00Z", issue_id: "5" }),
        gateTask({ task: "f", outcome: "something_new", issue_id: "6" }),
      ],
      {},
    );

    expect(summary.checks.map((check) => check.state)).toEqual([
      "passed",
      "reworking",
      "missing_info",
      "checking",
      "finished",
      "finished",
    ]);
    expect(summary).toMatchObject({ passed: 1, total: 6 });
  });

  it("titles each check with its sub-issue title and falls back to the task key", () => {
    const summary = summarizeGates(
      [
        gateTask({ task: "voucher_gate", issue_id: "sub-1" }),
        gateTask({ task: "tax_gate", issue_id: "sub-2" }),
      ],
      { "sub-1": "Check the vouchers" },
    );

    expect(summary.checks.map((check) => check.title)).toEqual([
      "Check the vouchers",
      "tax_gate",
    ]);
  });

  it("reports zero checks when the request has no gate", () => {
    expect(summarizeGates([], {})).toEqual({ checks: [], passed: 0, total: 0 });
    expect(summarizeGates([gateTask({ kind: "work" })], {})).toEqual({
      checks: [],
      passed: 0,
      total: 0,
    });
  });
});
