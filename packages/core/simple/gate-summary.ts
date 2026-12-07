import type { IssueFlowTask } from "../types";

/** A check's state in the words of the simple view. */
export type GateCheckState =
  | "passed"
  | "reworking"
  | "missing_info"
  | "checking"
  | "finished";

export interface GateCheck {
  issueId: string;
  title: string;
  state: GateCheckState;
}

export interface GateSummary {
  checks: GateCheck[];
  passed: number;
  total: number;
}

/**
 * Summarizes the checks (gate tasks) a request has been through. Only the
 * latest round of each check counts, so a check that was sent back and then
 * passed shows once, as passed. Titles come from the check's sub-issue and
 * fall back to the task key.
 */
export function summarizeGates(
  tasks: IssueFlowTask[],
  titles: Record<string, string>,
): GateSummary {
  const latest = new Map<string, IssueFlowTask>();
  for (const task of tasks) {
    if (task.kind !== "gate") continue;
    const key = `${task.step}\u0000${task.task}\u0000${task.instance ?? 0}`;
    const seen = latest.get(key);
    if (!seen || task.round > seen.round) latest.set(key, task);
  }

  const checks = [...latest.values()].map((task) => ({
    issueId: task.issue_id,
    title: titles[task.issue_id] || task.task,
    state: gateCheckState(task),
  }));
  const passed = checks.filter((check) => check.state === "passed").length;
  return { checks, passed, total: checks.length };
}

function gateCheckState(task: IssueFlowTask): GateCheckState {
  switch (task.outcome) {
    case "approved":
      return "passed";
    case "rejected":
      return "reworking";
    case "blocked":
      return "missing_info";
    case null:
    case undefined:
    case "":
      return task.closed_at ? "finished" : "checking";
    default:
      return "finished";
  }
}
