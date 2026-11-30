import type { IssueScope } from "@delegora/core/issues/surface/scope";
import type { CreateIssueRequest } from "@delegora/core/types";
import type { ViewMode } from "@delegora/core/issues/stores/view-store";

export type IssueCreateDefaults = Partial<
  Omit<
    CreateIssueRequest,
    "assignee_type" | "assignee_id" | "parent_issue_id" | "project_id"
  >
> & {
  assignee_type?: CreateIssueRequest["assignee_type"] | null;
  assignee_id?: string | null;
  parent_issue_id?: string | null;
  /** Display-only context for the create dialog while the parent query loads. */
  parent_issue_identifier?: string;
  project_id?: string | null;
};

export type IssueSurfaceMode = Extract<
  ViewMode,
  "board" | "list" | "table" | "swimlane" | "gantt"
>;

export interface IssueSurfaceProps {
  scope: IssueScope;
  modes: IssueSurfaceMode[];
  surfaceKey?: string;
  createDefaults?: IssueCreateDefaults;
  /**
   * False hides the surface's new-issue affordances (column "+", empty-state
   * actions). Table sub-issue creation stays: a sub-issue keeps its parent's
   * project. Defaults to true.
   */
  allowCreate?: boolean;
  /** Server-owned membership search shared by non-Table issue surfaces. */
  search?: string;
}
