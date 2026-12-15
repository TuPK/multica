import { isMikaAgent } from "../onboarding/mika";
import type { Agent, SquadMember } from "../types";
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

export interface TeamAssistant {
  agentId: string;
  name: string;
  description: string;
  isLeader: boolean;
  managed: boolean;
}

/**
 * The assistants of one team, leader first, then by name. Archived agents and
 * the product's own assistant are left out.
 */
export function teamAssistants(
  squad: { id: string; leader_id: string },
  members: readonly Pick<SquadMember, "member_type" | "member_id">[],
  agents: readonly Agent[],
): TeamAssistant[] {
  const memberIds = new Set(
    members.filter((m) => m.member_type === "agent").map((m) => m.member_id),
  );
  return agents
    .filter((a) => memberIds.has(a.id) && !a.archived_at && !isMikaAgent(a))
    .map((a) => ({
      agentId: a.id,
      name: a.name,
      description: a.description,
      isLeader: a.id === squad.leader_id,
      managed: a.managed === true,
    }))
    .sort((x, y) => Number(y.isLeader) - Number(x.isLeader) || x.name.localeCompare(y.name));
}

/**
 * Assistants that belong to no team, sorted by name. `memberAgentIds` holds
 * every agent that is a member of a team; the product's own assistant and
 * archived agents are left out.
 */
export function soloAssistants(
  agents: readonly Agent[],
  memberAgentIds: ReadonlySet<string>,
): Agent[] {
  return agents
    .filter((a) => !a.archived_at && !isMikaAgent(a) && !memberAgentIds.has(a.id))
    .sort((x, y) => x.name.localeCompare(y.name));
}
