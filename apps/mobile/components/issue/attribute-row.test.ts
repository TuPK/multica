// @vitest-environment node
import type { Issue } from "@delegora/core/types";
import type { ReactElement, ReactNode } from "react";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { AttributeRow } from "./attribute-row";

const state = vi.hoisted(() => ({ canWrite: true }));
vi.mock("react", async (importOriginal) => ({
  ...(await importOriginal<typeof import("react")>()),
  useMemo: (create: () => unknown) => create(),
}));
vi.mock("react-native", () => ({ View: "View" }));
vi.mock("expo-router", () => ({ router: { push: vi.fn() } }));
vi.mock("@tanstack/react-query", () => ({ useQuery: () => ({ data: [] }) }));
vi.mock("@/data/queries/projects", () => ({ findProject: () => null, projectListOptions: vi.fn() }));
vi.mock("@/data/use-actor-name", () => ({ useActorLookup: () => ({ getName: () => "" }) }));
vi.mock("@/data/workspace-store", () => ({
  useWorkspaceStore: (selector: (value: unknown) => unknown) =>
    selector({ currentWorkspaceId: "workspace-1", currentWorkspaceSlug: "acme" }),
}));
vi.mock("@/lib/use-workspace-access", () => ({ useCanWrite: () => state.canWrite }));
vi.mock("@/lib/use-issue-statuses", () => ({
  useIssueStatuses: () => ({ categoryOf: () => "todo", colorOf: () => null, labelOf: () => "Todo", iconOf: () => null }),
}));
vi.mock("@/lib/issue-status", () => ({ PRIORITY_LABEL: {} }));
vi.mock("@/lib/i18n", () => ({ i18n: { language: "en" }, useT: () => ({ t: (key: string) => key }) }));
vi.mock("@/components/ui/text", () => ({ Text: "Text" }));
vi.mock("@/components/ui/status-icon", () => ({ StatusIcon: "StatusIcon" }));
vi.mock("@/components/ui/priority-icon", () => ({ PriorityIcon: "PriorityIcon" }));
vi.mock("@/components/ui/actor-avatar", () => ({ ActorAvatar: "ActorAvatar" }));
vi.mock("@/components/ui/project-icon", () => ({ ProjectIcon: "ProjectIcon" }));
vi.mock("./attribute-chip", () => ({ AttributeChip: "AttributeChip" }));

const issue = {
  id: "issue-1", status: "todo", priority: "none", assignee_type: null, assignee_id: null,
  project_id: null, due_date: null, labels: [],
} as unknown as Issue;

type Chip = ReactElement<{ label: string; onPress?: () => void }>;

function chips(readOnly: boolean): Chip[] {
  const row = AttributeRow({ issue, readOnly }) as ReactElement<{ children: ReactNode }>;
  return [row.props.children].flat(2).filter(Boolean) as Chip[];
}

describe("AttributeRow write gating", () => {
  beforeEach(() => {
    state.canWrite = true;
  });

  it("opens pickers for a member who can write", () => {
    const all = chips(false);
    expect(all).toHaveLength(6);
    expect(all.every((chip) => chip.props.onPress)).toBe(true);
  });

  it.each([
    ["a viewer or blocked workspace", false, false],
    ["a guest", true, true],
  ])("renders read-only chips without placeholders for %s", (_name, canWrite, readOnly) => {
    state.canWrite = canWrite;
    const all = chips(readOnly);
    expect(all.some((chip) => chip.props.onPress)).toBe(false);
    expect(all.map((chip) => chip.props.label)).not.toContain("filters.label");
    expect(all.map((chip) => chip.props.label)).not.toContain("common:fields.due_date");
  });
});
