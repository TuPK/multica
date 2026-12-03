"use client";

import { useMemo } from "react";
import { useQuery, type QueryClient } from "@tanstack/react-query";
import { api } from "@delegora/core/api";
import { useAuthStore } from "@delegora/core/auth";
import { useWorkspaceId } from "@delegora/core/hooks";
import { useIssueStatuses, type IssueStatusCatalog } from "@delegora/core/issue-statuses";
import { issueKeys } from "@delegora/core/issues/queries";
import { runtimeListOptions } from "@delegora/core/runtimes";
import { simpleTaskState, type SimpleTaskState } from "@delegora/core/simple";
import type { Agent, AgentRuntime, AgentTask, Issue, Squad, TimelineEntry } from "@delegora/core/types";
import { agentListOptions, squadListOptions } from "@delegora/core/workspace/queries";

const SIMPLE_TASKS_PAGE_LIMIT = 100;
const SIMPLE_TASKS_MAX_ITEMS = 1_000;

export const SIMPLE_TASK_STATE_ORDER: readonly SimpleTaskState[] = [
  "working",
  "waiting_machine",
  "needs_you",
  "done",
  "cancelled",
];

export const SIMPLE_STATE_BADGE_VARIANT: Record<
  SimpleTaskState,
  "secondary" | "outline" | "default" | "destructive"
> = {
  working: "secondary",
  waiting_machine: "outline",
  needs_you: "default",
  done: "secondary",
  cancelled: "outline",
};

export interface MachineCheckContext {
  runtimes: readonly AgentRuntime[];
  runtimesFetched: boolean;
  agents: readonly Agent[];
  squads: readonly Squad[];
}

export interface SimpleTaskItem {
  issue: Issue;
  state: SimpleTaskState;
  squadName: string | null;
}

export type GroupedSimpleTasks = Record<SimpleTaskState, SimpleTaskItem[]>;

export function simpleTasksQueryKey(wsId: string, userId: string) {
  return [...issueKeys.all(wsId), "simple-tasks", userId] as const;
}

export function invalidateSimpleTaskLists(qc: QueryClient, wsId: string): void {
  void qc.invalidateQueries({ queryKey: [...issueKeys.all(wsId), "simple-tasks"] });
  void qc.invalidateQueries({ queryKey: [...issueKeys.all(wsId), "simple-recent"] });
}

async function fetchSimpleTasks(userId: string): Promise<Issue[]> {
  const issues: Issue[] = [];
  let offset = 0;

  while (offset < SIMPLE_TASKS_MAX_ITEMS) {
    const res = await api.listIssues({
      created_by_user_id: userId,
      assignee_types: ["squad"],
      limit: SIMPLE_TASKS_PAGE_LIMIT,
      offset,
      sort_by: "updated_at",
      sort_direction: "desc",
    });
    issues.push(...res.issues);
    if (res.issues.length === 0) break;
    if (res.issues.length < SIMPLE_TASKS_PAGE_LIMIT) break;
    if (res.total !== undefined && issues.length >= res.total) break;
    offset += res.issues.length;
  }

  return issues;
}

/**
 * Resolves whether the machine assigned to an issue's squad (or agent) is
 * offline, once the workspace runtime list has loaded.
 */
export function isIssueMachineOffline(
  issue: Pick<Issue, "assignee_type" | "assignee_id">,
  ctx: MachineCheckContext,
): boolean {
  if (!ctx.runtimesFetched) return false;

  let agent: Agent | undefined;
  if (issue.assignee_type === "squad" && issue.assignee_id) {
    const squad = ctx.squads.find((s) => s.id === issue.assignee_id);
    if (squad) {
      agent = ctx.agents.find((a) => a.id === squad.leader_id && !a.archived_at);
    }
  } else if (issue.assignee_type === "agent" && issue.assignee_id) {
    agent = ctx.agents.find((a) => a.id === issue.assignee_id && !a.archived_at);
  }

  if (agent) {
    return (
      !agent.runtime_id ||
      !ctx.runtimes.some((r) => r.id === agent.runtime_id && r.status === "online")
    );
  }
  return !ctx.runtimes.some((r) => r.status === "online");
}

/**
 * Classifies an issue into its simple-mode bucket using the workspace status
 * catalog's `categoryOf` (with issue-level `status_category` fallback before a
 * custom status lands in the catalog).
 */
export function classifySimpleTask(
  issue: Pick<Issue, "status" | "status_category" | "assignee_type" | "assignee_id">,
  statusCatalog: Pick<IssueStatusCatalog, "entryOf" | "categoryOf">,
  ctx: MachineCheckContext,
): SimpleTaskState {
  const category = statusCatalog.entryOf(issue.status)
    ? statusCatalog.categoryOf(issue.status)
    : (issue.status_category ?? statusCatalog.categoryOf(issue.status));

  return simpleTaskState({
    status: issue.status,
    category,
    machineOffline: isIssueMachineOffline(issue, ctx),
  });
}

export function resolveAssigneeSquadName(
  issue: Pick<Issue, "assignee_type" | "assignee_id">,
  squads: readonly Squad[],
): string | null {
  if (issue.assignee_type !== "squad" || !issue.assignee_id) return null;
  return squads.find((s) => s.id === issue.assignee_id)?.name ?? null;
}

/**
 * Shared workspace metadata queries needed to classify simple-mode tasks
 * across both the list and detail pages.
 */
export function useSimpleTaskContext() {
  const wsId = useWorkspaceId();
  const statusCatalog = useIssueStatuses(wsId);

  const { data: runtimes = [], isFetched: runtimesFetched } = useQuery({
    ...runtimeListOptions(wsId),
    enabled: Boolean(wsId),
  });
  const { data: agents = [] } = useQuery({
    ...agentListOptions(wsId),
    enabled: Boolean(wsId),
  });
  const { data: squads = [] } = useQuery({
    ...squadListOptions(wsId),
    enabled: Boolean(wsId),
  });

  const machineCtx = useMemo<MachineCheckContext>(
    () => ({ runtimes, runtimesFetched, agents, squads }),
    [runtimes, runtimesFetched, agents, squads],
  );

  return { wsId, statusCatalog, machineCtx, squads };
}

/**
 * Fetches squad-assigned issues created or requested by the current user and
 * groups them into the five simple-mode state buckets.
 */
export function useSimpleTasks() {
  const userId = useAuthStore((s) => s.user?.id ?? "");
  const { wsId, statusCatalog, machineCtx, squads } = useSimpleTaskContext();

  const query = useQuery({
    queryKey: simpleTasksQueryKey(wsId, userId),
    queryFn: () => fetchSimpleTasks(userId),
    enabled: Boolean(wsId && userId),
  });

  const { items, grouped } = useMemo(() => {
    const emptyGrouped: GroupedSimpleTasks = {
      working: [],
      waiting_machine: [],
      needs_you: [],
      done: [],
      cancelled: [],
    };
    const raw = query.data ?? [];
    const list: SimpleTaskItem[] = [];

    for (const issue of raw) {
      const state = classifySimpleTask(issue, statusCatalog, machineCtx);
      const item: SimpleTaskItem = {
        issue,
        state,
        squadName: resolveAssigneeSquadName(issue, squads),
      };
      list.push(item);
      emptyGrouped[state].push(item);
    }

    return { items: list, grouped: emptyGrouped };
  }, [query.data, statusCatalog, machineCtx, squads]);

  return {
    items,
    grouped,
    isLoading: query.isPending,
    isError: query.isError,
    refetch: query.refetch,
  };
}

function compareEntriesAsc(a: Pick<TimelineEntry, "created_at" | "id">, b: Pick<TimelineEntry, "created_at" | "id">): number {
  const at = Date.parse(a.created_at);
  const bt = Date.parse(b.created_at);
  if (Number.isFinite(at) && Number.isFinite(bt) && at !== bt) return at - bt;
  return a.id.localeCompare(b.id);
}

/**
 * Returns the latest non-deleted assistant reply comment (excluding system
 * failure notices and progress updates).
 */
export function findLastAssistantComment(
  timeline: readonly TimelineEntry[],
): TimelineEntry | null {
  const comments = timeline
    .filter(
      (entry) =>
        entry.type === "comment" &&
        !entry.deleted_at &&
        entry.actor_type === "agent" &&
        (!entry.comment_type || entry.comment_type === "comment"),
    )
    .sort(compareEntriesAsc);
  return comments.length > 0 ? comments[comments.length - 1]! : null;
}

const MISSING_HEADER_RE = /^(?:\*\*)?(?:Thiếu|Missing)(?:\*\*)?\s*:\s*(.*)$/i;
const STOP_SECTION_END_RE =
  /^(?:\*\*)?(?:Lý do|Các task đã chạy|Cần từ bạn|Reason|Tasks run so far|What you need to send)\b/i;
const BULLET_PREFIX_RE = /^(?:[-*•]\s+|\d+[.)]\s+)/;

/**
 * Extracts the exact items listed under `Thiếu:` / `Missing:` in a workflow
 * stop comment.
 */
export function parseMissingInputItems(content: string): string[] {
  const lines = content.split(/\r?\n/);
  const items: string[] = [];
  let inMissing = false;

  for (const rawLine of lines) {
    const trimmed = rawLine.trim();
    if (!inMissing) {
      const headerMatch = trimmed.match(MISSING_HEADER_RE);
      if (headerMatch) {
        inMissing = true;
        const inline = (headerMatch[1] ?? "").trim().replace(BULLET_PREFIX_RE, "").trim();
        if (inline) items.push(inline);
      }
      continue;
    }

    if (STOP_SECTION_END_RE.test(trimmed)) break;
    if (!trimmed) {
      if (items.length > 0) break;
      continue;
    }

    const cleaned = trimmed.replace(BULLET_PREFIX_RE, "").trim();
    if (cleaned) items.push(cleaned);
  }

  return items;
}

/**
 * Finds the missing-input items from the latest non-deleted agent or system
 * comment containing a `Thiếu:` / `Missing:` block.
 */
export function findMissingInputItems(timeline: readonly TimelineEntry[]): string[] {
  const candidates = timeline
    .filter(
      (entry) =>
        entry.type === "comment" &&
        !entry.deleted_at &&
        (entry.actor_type === "agent" || entry.actor_type === "system") &&
        typeof entry.content === "string",
    )
    .sort(compareEntriesAsc);

  for (let i = candidates.length - 1; i >= 0; i -= 1) {
    const items = parseMissingInputItems(candidates[i]!.content ?? "");
    if (items.length > 0) return items;
  }
  return [];
}

/**
 * True when the chronologically latest task run ended in `"failed"` (no newer
 * retry queued or running).
 */
export function isLatestTaskFailed(tasks: readonly AgentTask[]): boolean {
  if (tasks.length === 0) return false;
  const sorted = [...tasks].sort((a, b) => {
    const at = Date.parse(a.created_at);
    const bt = Date.parse(b.created_at);
    if (Number.isFinite(at) && Number.isFinite(bt) && at !== bt) return at - bt;
    return a.id.localeCompare(b.id);
  });
  return sorted[sorted.length - 1]?.status === "failed";
}
