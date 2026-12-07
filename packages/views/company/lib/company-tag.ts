import type { Issue, Squad } from "@delegora/core/types";

/**
 * What each agent shows over its head: its issue in progress, else its first
 * open issue. Done issues and issues in hidden statuses are skipped. An issue
 * assigned to a squad counts for the squad's leader.
 *
 * `runningIssueByAgent` maps an agent to the issue of its running task. That
 * issue is what the agent is doing now, so it wins over the assignment rules,
 * including for squad members who are not the leader. Like the rest, it is
 * skipped when it is done or in a hidden status.
 */
export function focusIssues(
  issues: readonly Issue[],
  visibleStatuses: readonly string[],
  squads: readonly Pick<Squad, "id" | "leader_id">[],
  runningIssueByAgent: ReadonlyMap<string, string> = new Map(),
): Map<string, Issue> {
  const leaderOf = new Map(squads.map((squad) => [squad.id, squad.leader_id]));
  const shown = new Set(visibleStatuses);
  const isOpen = (issue: Issue) => issue.status !== "done" && shown.has(issue.status);
  const map = new Map<string, Issue>();
  for (const issue of issues) {
    if (!issue.assignee_id) continue;
    const agentId =
      issue.assignee_type === "agent"
        ? issue.assignee_id
        : issue.assignee_type === "squad"
          ? leaderOf.get(issue.assignee_id)
          : undefined;
    if (!agentId) continue;
    if (!isOpen(issue)) continue;
    const current = map.get(agentId);
    if (!current || (issue.status === "in_progress" && current.status !== "in_progress")) {
      map.set(agentId, issue);
    }
  }
  if (runningIssueByAgent.size > 0) {
    const byId = new Map(issues.map((issue) => [issue.id, issue]));
    for (const [agentId, issueId] of runningIssueByAgent) {
      const issue = byId.get(issueId);
      if (issue && isOpen(issue)) map.set(agentId, issue);
    }
  }
  return map;
}
