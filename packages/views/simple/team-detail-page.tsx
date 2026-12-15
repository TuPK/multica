"use client";

import { useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { AlertCircle, ChevronRight } from "@delegora/ui/icons";
import { api } from "@delegora/core/api";
import { useWorkspaceId } from "@delegora/core/hooks";
import { issueRouteRef, useWorkspacePaths } from "@delegora/core/paths";
import { simpleTaskState, teamAssistants } from "@delegora/core/simple";
import { agentListOptions, squadListOptions, workspaceKeys } from "@delegora/core/workspace/queries";
import { Alert, AlertTitle } from "@delegora/ui/components/ui/alert";
import { Badge } from "@delegora/ui/components/ui/badge";
import { Button } from "@delegora/ui/components/ui/button";
import { Card } from "@delegora/ui/components/ui/card";
import { Skeleton } from "@delegora/ui/components/ui/skeleton";
import { useT } from "../i18n";
import { PageHeader } from "../layout/page-header";
import { AppLink } from "../navigation";
import { SIMPLE_STATE_BADGE_VARIANT } from "./use-simple-tasks";
import { AssignWorkDialog } from "./assign-work-dialog";
import { useTeamIssues } from "./use-team-issues";

const RECENT_WORK_LIMIT = 5;

export interface TeamDetailPageProps {
  squadId: string;
}

/**
 * Simple-mode team page: the team's assistants in plain words and its recent
 * work. Read-only: assistants cannot be edited, renamed, or moved here.
 */
export function TeamDetailPage({ squadId }: TeamDetailPageProps) {
  const { t } = useT("simple");
  const wsId = useWorkspaceId();
  const wsPaths = useWorkspacePaths();
  const [assignOpen, setAssignOpen] = useState(false);

  const squadsQuery = useQuery({ ...squadListOptions(wsId), enabled: Boolean(wsId) });
  const membersQuery = useQuery({
    queryKey: [...workspaceKeys.squads(wsId), squadId, "simple-members"],
    queryFn: () => api.listSquadMembers(squadId),
    enabled: Boolean(wsId) && Boolean(squadId),
  });
  const agentsQuery = useQuery({ ...agentListOptions(wsId), enabled: Boolean(wsId) });
  const issuesQuery = useTeamIssues(wsId);

  const squad = (squadsQuery.data ?? []).find((s) => s.id === squadId);
  const loading = squadsQuery.isPending || membersQuery.isPending || agentsQuery.isPending;
  const failed = squadsQuery.isError || membersQuery.isError || agentsQuery.isError;

  const assistants =
    squad && membersQuery.data && agentsQuery.data
      ? teamAssistants(squad, membersQuery.data, agentsQuery.data)
      : [];
  const recent = (issuesQuery.data ?? [])
    .filter((issue) => issue.assignee_id === squadId)
    .slice(0, RECENT_WORK_LIMIT);

  const stateLabel = {
    working: t(($) => $.state.working),
    waiting_machine: t(($) => $.state.waiting_machine),
    needs_you: t(($) => $.state.needs_you),
    done: t(($) => $.state.done),
    cancelled: t(($) => $.state.cancelled),
  } as const;

  return (
    <div className="flex min-h-0 flex-1 flex-col overflow-y-auto">
      <PageHeader>
        <AppLink
          href={wsPaths.team()}
          className="text-body font-medium text-muted-foreground hover:text-foreground"
        >
          {t(($) => $.team_detail.back)}
        </AppLink>
      </PageHeader>

      <div className="mx-auto flex w-full max-w-2xl flex-col gap-6 px-4 py-6">
        {loading && (
          <div className="flex flex-col gap-3">
            <Skeleton className="h-6 w-40" />
            <Skeleton className="h-16 w-full rounded-card" />
          </div>
        )}

        {!loading && failed && (
          <Alert variant="destructive">
            <AlertCircle aria-hidden="true" />
            <AlertTitle>{t(($) => $.team.load_failed)}</AlertTitle>
          </Alert>
        )}

        {!loading && !failed && !squad && (
          <Card size="sm" className="p-6">
            <p className="text-body font-medium text-foreground">
              {t(($) => $.team_detail.not_found)}
            </p>
          </Card>
        )}

        {!loading && !failed && squad && (
          <>
            <header className="flex items-start justify-between gap-3">
              <div className="flex min-w-0 flex-col gap-1">
                <h1 className="font-heading text-title-sm font-medium text-foreground">
                  {squad.name}
                </h1>
                {squad.description && (
                  <p className="text-body text-muted-foreground">{squad.description}</p>
                )}
              </div>
              <Button
                type="button"
                size="sm"
                className="shrink-0"
                onClick={() => setAssignOpen(true)}
              >
                {t(($) => $.team.assign)}
              </Button>
            </header>

            <section className="flex flex-col gap-2.5">
              <h2 className="font-heading text-title-sm font-medium text-foreground">
                {t(($) => $.team_detail.assistants_heading)}
              </h2>
              {assistants.length === 0 ? (
                <Card size="sm" className="p-4">
                  <p className="text-caption text-muted-foreground">
                    {t(($) => $.team_detail.no_assistants)}
                  </p>
                </Card>
              ) : (
                <Card size="sm" className="gap-0 divide-y divide-surface-border py-0">
                  {assistants.map((a) => (
                    <div key={a.agentId} className="flex flex-col gap-1 px-4 py-3">
                      <div className="flex flex-wrap items-center gap-2">
                        <p className="text-body font-medium text-foreground">{a.name}</p>
                        {a.isLeader && (
                          <Badge variant="secondary">{t(($) => $.team_detail.leader)}</Badge>
                        )}
                        {a.managed && (
                          <Badge variant="outline">{t(($) => $.team_detail.managed)}</Badge>
                        )}
                      </div>
                      {a.description && (
                        <p className="line-clamp-2 text-caption text-muted-foreground">
                          {a.description}
                        </p>
                      )}
                    </div>
                  ))}
                </Card>
              )}
            </section>

            <section className="flex flex-col gap-2.5">
              <h2 className="font-heading text-title-sm font-medium text-foreground">
                {t(($) => $.team_detail.recent_heading)}
              </h2>
              {recent.length === 0 ? (
                <Card size="sm" className="p-4">
                  <p className="text-caption text-muted-foreground">
                    {t(($) => $.team_detail.no_recent)}
                  </p>
                </Card>
              ) : (
                <Card size="sm" className="gap-0 divide-y divide-surface-border py-0">
                  {recent.map((issue) => {
                    const state = simpleTaskState({
                      status: issue.status,
                      category: issue.status_category,
                      machineOffline: false,
                    });
                    return (
                      <AppLink
                        key={issue.id}
                        href={wsPaths.taskDetail(issueRouteRef(issue))}
                        className="flex items-center justify-between gap-3 px-4 py-3 transition-colors hover:bg-surface-hover focus-visible:outline-2 focus-visible:outline-solid focus-visible:outline-ring"
                      >
                        <p className="min-w-0 flex-1 truncate text-body font-medium text-foreground">
                          {issue.title}
                        </p>
                        <div className="flex shrink-0 items-center gap-2">
                          <Badge variant={SIMPLE_STATE_BADGE_VARIANT[state]}>
                            {stateLabel[state]}
                          </Badge>
                          <ChevronRight className="size-4 text-muted-foreground" aria-hidden="true" />
                        </div>
                      </AppLink>
                    );
                  })}
                </Card>
              )}
            </section>
          </>
        )}
      </div>

      {squad && wsId && (
        <AssignWorkDialog
          open={assignOpen}
          onOpenChange={setAssignOpen}
          wsId={wsId}
          target={{ assignee_type: "squad", assignee_id: squad.id }}
          targetName={squad.name}
        />
      )}
    </div>
  );
}
