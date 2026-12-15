import type { CreateIssueRequest, IssueAssigneeType } from "../types";

const TITLE_MAX_LENGTH = 120;

export interface AssignWorkTarget {
  assignee_type: Extract<IssueAssigneeType, "squad" | "agent">;
  assignee_id: string;
}

/**
 * The issue that gives a team or an assistant a piece of work. The title is the
 * first line of the text, cut to a short length; the whole text is the body.
 * Returns null when the text is blank, so nothing is sent.
 */
export function assignWorkIssue(
  text: string,
  target: AssignWorkTarget,
): CreateIssueRequest | null {
  const body = text.trim();
  if (body === "") return null;
  const firstLine = body.split("\n")[0]!.trim();
  const title =
    firstLine.length > TITLE_MAX_LENGTH
      ? `${firstLine.slice(0, TITLE_MAX_LENGTH - 1)}…`
      : firstLine;
  return {
    title,
    description: body,
    status: "todo",
    assignee_type: target.assignee_type,
    assignee_id: target.assignee_id,
  };
}
