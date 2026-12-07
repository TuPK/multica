"use client";

import { useCallback, useMemo, useState } from "react";
import { useQueries, useQuery } from "@tanstack/react-query";
import { toast } from "sonner";
import { ChevronDown, ChevronRight, Plus, Search } from "@delegora/ui/icons";
import { useUpdateIssue } from "@delegora/core/issues/mutations";
import { agentTaskSnapshotOptions } from "@delegora/core/agents";
import { companySquadMembersOptions } from "@delegora/core/company";
import { useIssueStatuses } from "@delegora/core/issue-statuses";
import { useRoomWorkflowCheck, useRoomWorkflowPolicy } from "@delegora/core/issue-workflows/hooks";
import { agentListOptions, squadListOptions } from "@delegora/core/workspace/queries";
import { useWorkspaceId } from "@delegora/core/hooks";
import { agentOpenIssuesOptions, issueDetailOptions } from "@delegora/core/issues/queries";
import type { AgentTask, Issue, RoomWorkflowCheck, Squad } from "@delegora/core/types";
import { Button } from "@delegora/ui/components/ui/button";
import { Input } from "@delegora/ui/components/ui/input";
import { cn } from "@delegora/ui/lib/utils";
import { useT } from "../../i18n";
import { PriorityIcon } from "../../issues/components/priority-icon";
import { RunQueueControl, RunQueueWaitingLabel } from "../../issues/components/run-queue-control";
import { StatusIcon } from "../../issues/components/status-icon";
import {
  parseRoomWorkflowRefusal,
  RoomWorkflowPrompt,
  shouldPromptForRoomWorkflow,
} from "../../issues/components/room-workflow-prompt";
import { DONE_LIMIT, WORK_GROUPS, groupAgentWork, type WorkGroup } from "../lib/agent-work";

const EMPTY_TASKS: AgentTask[] = [];
const EMPTY_SQUADS: Squad[] = [];
const EMPTY_ISSUES: Issue[] = [];
/** Tasks that hold the agent's attention now; a finished run no longer counts as work in progress. */
const UNFINISHED_TASK_STATUSES = new Set<AgentTask["status"]>(["queued", "dispatched", "waiting_local_directory", "running"]);

/**
 * The agent's work, sorted for the question an admin asks: what is it doing,
 * what is queued, what could it be given, and what has it finished. A click on a
 * row opens that issue's thread; an issue nobody has started can be handed over
 * from its row.
 */
export function CompanyAgentWork({
  agentId,
  issues,
  selectedIssueId,
  onSelect,
  onNew,
}: {
  agentId: string;
  issues: readonly Issue[];
  selectedIssueId: string | null;
  onSelect: (issueId: string) => void;
  onNew: () => void;
}) {
  const { t } = useT("issues");
  const wsId = useWorkspaceId();
  const catalog = useIssueStatuses(wsId);
  const { data: agents = [] } = useQuery(agentListOptions(wsId));
  const { data: tasks = EMPTY_TASKS } = useQuery(agentTaskSnapshotOptions(wsId));
  const { data: squads = EMPTY_SQUADS } = useQuery(squadListOptions(wsId));
  const update = useUpdateIssue();
  const [query, setQuery] = useState("");
  const [doneOpen, setDoneOpen] = useState(false);
  const [roomPrompt, setRoomPrompt] = useState<RoomWorkflowCheck | null>(null);
  const [roomPromptIssue, setRoomPromptIssue] = useState<Issue | null>(null);

  // The issues this agent is running on, and the squads it leads: the work the room tags already show it doing.
  const workingIssueIds = useMemo(
    () =>
      new Set(
        tasks
          .filter((task) => task.agent_id === agentId && task.issue_id && UNFINISHED_TASK_STATUSES.has(task.status))
          .map((task) => task.issue_id),
      ),
    [tasks, agentId],
  );
  // Members of each live squad, read per squad as the floor plan does; the agent's squads are those it leads or sits in.
  const liveSquads = useMemo(() => squads.filter((squad) => !squad.archived_at), [squads]);
  const membersBySquad = useQueries({
    queries: liveSquads.map((squad) => companySquadMembersOptions(wsId, squad.id)),
    // A squad whose members fail to load counts as having none, so one failure does not hold the whole list back.
    combine: (results) => results.map((result) => (result.isError ? [] : result.data)),
  });
  const membershipSettled = membersBySquad.every((members) => members !== undefined);
  const squadIds = useMemo(() => {
    const ids = new Set<string>();
    liveSquads.forEach((squad, index) => {
      const isMember = membersBySquad[index]?.some((member) => member.member_type === "agent" && member.member_id === agentId);
      if (isMember || squad.leader_id === agentId) ids.add(squad.id);
    });
    return ids;
  }, [liveSquads, membersBySquad, agentId]);

  // The agent's open work comes from the server, so the list does not depend on which board pages are loaded.
  const { data: openIssues = EMPTY_ISSUES } = useQuery({
    ...agentOpenIssuesOptions(wsId, agentId, [...squadIds]),
    enabled: membershipSettled && !!wsId && !!agentId,
  });
  // A running task's issue is fetched by id when the board has not loaded it.
  const boardIds = useMemo(() => new Set(issues.map((issue) => issue.id)), [issues]);
  const runningIssues = useQueries({
    queries: [...workingIssueIds].filter((id) => !boardIds.has(id)).map((id) => issueDetailOptions(wsId, id)),
    combine: (results) => results.flatMap((result) => (result.data ? [result.data] : [])),
  });
  // The board's copy wins where both have the issue: it is the one the board keeps up to date.
  const allIssues = useMemo(() => {
    const seen = new Set<string>();
    const merged: Issue[] = [];
    for (const list of [issues, openIssues, runningIssues]) {
      for (const issue of list) {
        if (seen.has(issue.id)) continue;
        seen.add(issue.id);
        merged.push(issue);
      }
    }
    return merged;
  }, [issues, openIssues, runningIssues]);

  const groups = useMemo(
    () => groupAgentWork(allIssues, agentId, catalog.categoryOf, query, { workingIssueIds, squadIds }),
    [allIssues, agentId, catalog.categoryOf, query, workingIssueIds, squadIds],
  );
  const agent = agents.find((a) => a.id === agentId);
  const name = agent?.name ?? "";

  const { policy: roomWorkflowPolicy } = useRoomWorkflowPolicy(wsId);
  const { check: roomWorkflowCheck } = useRoomWorkflowCheck(
    wsId,
    {
      assigneeType: "agent",
      assigneeId: agentId,
    },
    Boolean(agentId),
  );

  const executeAssign = useCallback(
    (issue: Issue) => {
      update.mutate(
        { id: issue.id, assignee_type: "agent", assignee_id: agentId },
        {
          onSuccess: () =>
            toast.success(
              t(($) => $.company.assign_done, { identifier: issue.identifier, name }),
            ),
          onError: (err) => {
            const roomRefusal = parseRoomWorkflowRefusal(
              err,
              roomWorkflowCheck?.squadId ?? agent?.home_squad_id ?? null,
            );
            if (roomRefusal) {
              setRoomPromptIssue(issue);
              setRoomPrompt(roomRefusal);
              return;
            }
            toast.error(t(($) => $.company.assign_failed));
          },
        },
      );
    },
    [agent?.home_squad_id, agentId, name, roomWorkflowCheck?.squadId, t, update],
  );

  const assign = (issue: Issue) => {
    if (shouldPromptForRoomWorkflow(roomWorkflowCheck, roomWorkflowPolicy)) {
      setRoomPromptIssue(issue);
      setRoomPrompt(roomWorkflowCheck);
      return;
    }
    executeAssign(issue);
  };

  const groupLabels: Record<WorkGroup, string> = {
    active: t(($) => $.company.group_active),
    next: t(($) => $.company.group_next),
    assignable: t(($) => $.company.group_assignable),
    done: t(($) => $.company.group_done),
  };
  const empty = WORK_GROUPS.every((group) => groups[group].length === 0);

  return (
    <div className="flex min-h-0 flex-1 flex-col">
      <div className="flex shrink-0 items-center gap-2 border-b p-2">
        <div className="relative min-w-0 flex-1">
          <Search className="pointer-events-none absolute left-2 top-1/2 size-3.5 -translate-y-1/2 text-muted-foreground" />
          <Input
            value={query}
            onChange={(event) => setQuery(event.target.value)}
            placeholder={t(($) => $.company.work_search)}
            aria-label={t(($) => $.company.work_search)}
            className="h-8 pl-7"
          />
        </div>
        <Button type="button" size="sm" onClick={onNew}>
          <Plus className="size-4" />
          {t(($) => $.company.new_issue)}
        </Button>
      </div>
      <div className="min-h-0 flex-1 overflow-y-auto p-1">
        {empty ? <p className="px-2 py-3 text-caption text-muted-foreground">{t(($) => $.company.work_empty)}</p> : null}
        {WORK_GROUPS.map((group) => {
          const all = groups[group];
          if (all.length === 0) return null;
          const collapsed = group === "done" && !doneOpen && !query;
          const shown = group === "done" ? all.slice(0, DONE_LIMIT) : all;
          return (
            <section key={group} aria-label={groupLabels[group]} className="mb-1">
              <h3 className="m-0">
                <button
                  type="button"
                  aria-expanded={!collapsed}
                  disabled={group !== "done"}
                  onClick={() => setDoneOpen((open) => !open)}
                  className="flex w-full items-center gap-1 px-2 py-1 text-left text-caption font-semibold text-muted-foreground disabled:cursor-default"
                >
                  {group === "done" ? collapsed ? <ChevronRight className="size-3.5" /> : <ChevronDown className="size-3.5" /> : null}
                  {groupLabels[group]}
                  <span className="font-normal">{all.length}</span>
                </button>
              </h3>
              {collapsed ? null : (
                <ul>
                  {shown.map((issue) => (
                    <li key={issue.id}>
                      <WorkRow
                        issue={issue}
                        selected={issue.id === selectedIssueId}
                        assignable={group === "assignable"}
                        queueable={group === "next" && issue.status === "backlog"}
                        pending={update.isPending}
                        assigneeName={
                          issue.assignee_type === "agent"
                            ? agents.find((agent) => agent.id === issue.assignee_id)?.name
                            : undefined
                        }
                        onSelect={() => onSelect(issue.id)}
                        onAssign={() => assign(issue)}
                      />
                    </li>
                  ))}
                </ul>
              )}
            </section>
          );
        })}
      </div>
      <RoomWorkflowPrompt
        open={roomPrompt !== null}
        onOpenChange={(open) => {
          if (!open) {
            setRoomPrompt(null);
            setRoomPromptIssue(null);
          }
        }}
        refusal={roomPrompt}
        onResolved={() => {
          const issue = roomPromptIssue;
          setRoomPrompt(null);
          setRoomPromptIssue(null);
          if (issue) executeAssign(issue);
        }}
      />
    </div>
  );
}

function WorkRow({
  issue,
  selected,
  assignable,
  queueable,
  pending,
  assigneeName,
  onSelect,
  onAssign,
}: {
  issue: Issue;
  selected: boolean;
  assignable: boolean;
  /** Backlog work the agent already holds, which can be put in the run queue. */
  queueable: boolean;
  pending: boolean;
  /** Who holds the issue now, when it is listed as work to hand over. */
  assigneeName?: string;
  onSelect: () => void;
  onAssign: () => void;
}) {
  const { t } = useT("issues");
  return (
    <div className={cn("group flex items-center gap-1 rounded-md pr-1 hover:bg-accent", selected && "bg-accent")}>
      <button
        type="button"
        aria-current={selected || undefined}
        onClick={onSelect}
        className="flex min-w-0 flex-1 items-center gap-2 px-2 py-1.5 text-left"
      >
        <StatusIcon status={issue.status} className="size-4 shrink-0" />
        <PriorityIcon priority={issue.priority} className="shrink-0" />
        <span className="shrink-0 font-mono text-micro text-muted-foreground">{issue.identifier}</span>
        <span className="min-w-0 flex-1">
          <span className="block truncate text-body">{issue.title}</span>
          {assignable && assigneeName ? (
            <span className="block truncate text-micro text-muted-foreground">
              {t(($) => $.company.held_by, { name: assigneeName })}
            </span>
          ) : null}
        </span>
      </button>
      {queueable ? (
        <div className="flex shrink-0 items-center gap-1.5">
          <RunQueueControl issue={issue} className="h-6 px-1.5 text-caption" />
          <RunQueueWaitingLabel issue={issue} className="text-micro text-muted-foreground" />
        </div>
      ) : null}
      {assignable ? (
        <Button type="button" variant="outline" size="xs" disabled={pending} onClick={onAssign}>
          {t(($) => $.company.assign_action)}
        </Button>
      ) : null}
    </div>
  );
}
