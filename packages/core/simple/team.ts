import { simpleTaskState } from "./task-state";

export type TeamStatus = { kind: "working" | "needs_you" | "idle"; count: number };

export interface TeamIssueInput {
  status: string;
  category?: string;
  assignee_id: string | null;
}

/**
 * Plain-language status of one team from its open work. Work waiting on the
 * user ("in review" or "blocked") takes precedence over work in progress;
 * finished and cancelled issues, and issues of other teams, are not counted.
 */
export function teamStatus(
  issues: readonly TeamIssueInput[],
  squadId: string,
): TeamStatus {
  let working = 0;
  let needsYou = 0;
  for (const issue of issues) {
    if (issue.assignee_id !== squadId) continue;
    const state = simpleTaskState({
      status: issue.status,
      category: issue.category,
      machineOffline: false,
    });
    if (state === "needs_you") needsYou += 1;
    else if (state === "working") working += 1;
  }
  if (needsYou > 0) return { kind: "needs_you", count: needsYou };
  if (working > 0) return { kind: "working", count: working };
  return { kind: "idle", count: 0 };
}
