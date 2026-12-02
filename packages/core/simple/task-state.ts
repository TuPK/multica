import { issueStatusCategory } from "../issues/status-category";
import type { IssueStatusCategory } from "../types";

export type SimpleTaskState =
  | "working"
  | "waiting_machine"
  | "needs_you"
  | "done"
  | "cancelled";

export interface SimpleTaskStateInput {
  status: string;
  category?: string;
  machineOffline: boolean;
}

/**
 * Classifies an issue into the five simple-mode display buckets by status
 * category (and `in_review`/`blocked` for user attention). Custom workflow
 * statuses and unknown values fall back to active work rather than dropping
 * out of sight.
 */
export function simpleTaskState(i: SimpleTaskStateInput): SimpleTaskState {
  const category = issueStatusCategory({
    status: i.status,
    status_category: i.category as IssueStatusCategory | undefined,
  });
  if (category === "done") return "done";
  if (category === "closed") return "cancelled";
  if (i.status === "in_review" || i.status === "blocked") return "needs_you";
  return i.machineOffline ? "waiting_machine" : "working";
}
