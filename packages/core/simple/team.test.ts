import { describe, expect, it } from "vitest";
import type { Agent } from "../types";
import { soloAssistants, teamAssistants, teamStatus, type TeamIssueInput } from "./team";

const TEAM = "squad-1";

function issue(status: string, assignee_id: string | null = TEAM): TeamIssueInput {
  return { status, assignee_id };
}

describe("teamStatus", () => {
  it("counts work in progress as working", () => {
    expect(
      teamStatus([issue("in_progress"), issue("todo"), issue("in_progress")], TEAM),
    ).toEqual({ kind: "working", count: 3 });
  });

  it("reports work waiting on the user as needs_you and wins over working", () => {
    expect(
      teamStatus([issue("in_progress"), issue("in_review"), issue("blocked")], TEAM),
    ).toEqual({ kind: "needs_you", count: 2 });
  });

  it("is idle when the team has no open work", () => {
    expect(teamStatus([], TEAM)).toEqual({ kind: "idle", count: 0 });
  });

  it("does not count finished or cancelled issues", () => {
    expect(
      teamStatus(
        [
          { status: "done", category: "done", assignee_id: TEAM },
          { status: "cancelled", category: "closed", assignee_id: TEAM },
        ],
        TEAM,
      ),
    ).toEqual({ kind: "idle", count: 0 });
  });

  it("ignores issues assigned to other teams and to no one", () => {
    expect(
      teamStatus([issue("in_progress", "squad-2"), issue("in_review", null)], TEAM),
    ).toEqual({ kind: "idle", count: 0 });
  });
});

function agent(id: string, overrides: Partial<Agent> = {}): Agent {
  return {
    id,
    name: `Trợ lý ${id}`,
    description: `Việc của ${id}`,
    archived_at: null,
    system_key: undefined,
    ...overrides,
  } as Agent;
}

describe("teamAssistants", () => {
  const squad = { id: TEAM, leader_id: "a-2" };
  const members = [
    { member_type: "agent" as const, member_id: "a-1" },
    { member_type: "agent" as const, member_id: "a-2" },
    { member_type: "agent" as const, member_id: "a-3" },
    { member_type: "agent" as const, member_id: "a-4" },
    { member_type: "member" as const, member_id: "u-1" },
  ];

  it("lists the leader first, then the other assistants by name", () => {
    const list = teamAssistants(squad, members, [
      agent("a-1"),
      agent("a-2"),
      agent("a-3", { managed: true }),
      agent("a-4", { archived_at: "2026-12-01T00:00:00Z" }),
    ]);
    expect(list.map((a) => [a.agentId, a.isLeader, a.managed])).toEqual([
      ["a-2", true, false],
      ["a-1", false, false],
      ["a-3", false, true],
    ]);
  });

  it("hides the product's own assistant", () => {
    const list = teamAssistants(squad, [{ member_type: "agent", member_id: "a-1" }], [
      agent("a-1", { system_key: "mika" }),
    ]);
    expect(list).toEqual([]);
  });
});

describe("soloAssistants", () => {
  it("lists archived-free assistants that belong to no team, by name", () => {
    const list = soloAssistants(
      [
        agent("a-3", { name: "Trợ lý Ba" }),
        agent("a-1", { name: "Trợ lý An" }),
        agent("a-2", { name: "Trợ lý Bình", archived_at: "2026-12-01T00:00:00Z" }),
        agent("a-4", { name: "Trợ lý Mika", system_key: "mika" }),
      ],
      new Set(["a-3"]),
    );
    expect(list.map((a) => a.id)).toEqual(["a-1"]);
  });
});
