import { describe, expect, it } from "vitest";
import { assignWorkIssue } from "./assign-work";

const TEAM = { assignee_type: "squad" as const, assignee_id: "sq-1" };

describe("assignWorkIssue", () => {
  it("returns nothing for blank text", () => {
    expect(assignWorkIssue("   \n ", TEAM)).toBeNull();
  });

  it("uses the first line as the title and keeps the whole text as the body", () => {
    expect(assignWorkIssue("Soạn bài kiểm tra\nLớp 5, 15 phút", TEAM)).toEqual({
      title: "Soạn bài kiểm tra",
      description: "Soạn bài kiểm tra\nLớp 5, 15 phút",
      status: "todo",
      assignee_type: "squad",
      assignee_id: "sq-1",
    });
  });

  it("cuts a long first line to a short title", () => {
    const issue = assignWorkIssue("a".repeat(200), TEAM);
    expect(issue?.title.length).toBe(120);
    expect(issue?.title.endsWith("…")).toBe(true);
    expect(issue?.description).toBe("a".repeat(200));
  });

  it("can assign to a single assistant", () => {
    const issue = assignWorkIssue("Kiểm tra bài", {
      assignee_type: "agent",
      assignee_id: "ag-1",
    });
    expect(issue).toMatchObject({ assignee_type: "agent", assignee_id: "ag-1" });
  });
});
