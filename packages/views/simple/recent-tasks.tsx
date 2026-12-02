"use client";

import { useQuery } from "@tanstack/react-query";
import { ChevronRight } from "@delegora/ui/icons";
import { api } from "@delegora/core/api";
import { useAuthStore } from "@delegora/core/auth";
import { useWorkspaceId } from "@delegora/core/hooks";
import { useIssueStatuses } from "@delegora/core/issue-statuses/hooks";
import { issueKeys } from "@delegora/core/issues/queries";
import { issueRouteRef, useWorkspacePaths } from "@delegora/core/paths";
import { runtimeListOptions } from "@delegora/core/runtimes";
import { simpleTaskState, type SimpleTaskState } from "@delegora/core/simple";
import { agentListOptions, squadListOptions } from "@delegora/core/workspace/queries";
import { Badge } from "@delegora/ui/components/ui/badge";
import { Card } from "@delegora/ui/components/ui/card";
import { useT } from "../i18n";
import { AppLink } from "../navigation";

const STATE_BADGE_VARIANT: Record<SimpleTaskState, "secondary" | "outline" | "default" | "destructive"> = {
  working: "secondary",
  waiting_machine: "outline",
  needs_you: "default",
  done: "secondary",
  cancelled: "outline",
};

/**
 * Displays up to three recent squad tasks created or requested by the current
 * user, using plain-language status labels and omitting issue identifiers.
 */
export function RecentTasks() {
  const { t } = useT("simple");
  const wsId = useWorkspaceId();
  const wsPaths = useWorkspacePaths();
  const userId = useAuthStore((s) => s.user?.id ?? "");
  const { categoryOf } = useIssueStatuses(wsId);

  const { data: issuesData } = useQuery({
    queryKey: [...issueKeys.all(wsId), "simple-recent", userId],
    queryFn: () =>
      api.listIssues({
        created_by_user_id: userId,
        assignee_types: ["squad"],
        limit: 3,
        sort_by: "updated_at",
        sort_direction: "desc",
      }),
    enabled: Boolean(wsId && userId),
  });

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

  const issues = (issuesData?.issues ?? []).slice(0, 3);
  if (issues.length === 0) return null;

  const stateLabels: Record<SimpleTaskState, string> = {
    working: t(($) => $.state.working),
    waiting_machine: t(($) => $.state.waiting_machine),
    needs_you: t(($) => $.state.needs_you),
    done: t(($) => $.state.done),
    cancelled: t(($) => $.state.cancelled),
  };

  return (
    <section className="flex flex-col gap-3">
      <div className="flex items-center justify-between gap-2">
        <h2 className="font-heading text-title-sm font-medium text-foreground">
          {t(($) => $.recent_tasks.heading)}
        </h2>
        <AppLink
          href={wsPaths.tasks()}
          className="inline-flex items-center gap-1 text-caption font-medium text-muted-foreground hover:text-foreground"
        >
          {t(($) => $.recent_tasks.view_all)}
          <ChevronRight className="size-3.5" aria-hidden="true" />
        </AppLink>
      </div>

      <Card size="sm" className="gap-0 divide-y divide-surface-border py-0">
        {issues.map((issue) => {
          const squad =
            issue.assignee_type === "squad" && issue.assignee_id
              ? squads.find((s) => s.id === issue.assignee_id)
              : undefined;
          const leader = squad
            ? agents.find((a) => a.id === squad.leader_id && !a.archived_at)
            : undefined;
          const machineOffline = runtimesFetched
            ? leader
              ? !leader.runtime_id ||
                !runtimes.some((r) => r.id === leader.runtime_id && r.status === "online")
              : !runtimes.some((r) => r.status === "online")
            : false;

          const state = simpleTaskState({
            status: issue.status,
            category: categoryOf(issue.status) ?? issue.status_category,
            machineOffline,
          });

          return (
            <AppLink
              key={issue.id}
              href={wsPaths.taskDetail(issueRouteRef(issue))}
              className="flex items-center justify-between gap-3 px-4 py-3 transition-colors hover:bg-surface-hover"
            >
              <span className="min-w-0 flex-1 truncate text-body font-medium text-foreground">
                {issue.title}
              </span>
              <Badge variant={STATE_BADGE_VARIANT[state]} className="shrink-0">
                {stateLabels[state]}
              </Badge>
            </AppLink>
          );
        })}
      </Card>
    </section>
  );
}
