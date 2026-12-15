import { describe, expect, it } from "vitest";
import { teamStatus, type TeamIssueInput } from "./team";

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
