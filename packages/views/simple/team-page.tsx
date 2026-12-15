"use client";

import { useQuery } from "@tanstack/react-query";
import { AlertCircle } from "@delegora/ui/icons";
import { api } from "@delegora/core/api";
import { issueKeys } from "@delegora/core/issues/queries";
import { useWorkspaceId } from "@delegora/core/hooks";
import { useWorkspacePaths } from "@delegora/core/paths";
import { teamStatus, type TeamStatus } from "@delegora/core/simple";
import type { Squad } from "@delegora/core/types";
import { squadListOptions } from "@delegora/core/workspace/queries";
import { Alert, AlertDescription, AlertTitle } from "@delegora/ui/components/ui/alert";
import { Button } from "@delegora/ui/components/ui/button";
import { Card } from "@delegora/ui/components/ui/card";
import { Skeleton } from "@delegora/ui/components/ui/skeleton";
import { useT } from "../i18n";
import { PageHeader } from "../layout/page-header";
import { AppLink } from "../navigation";

const TEAM_ISSUES_LIMIT = 200;

/**
 * Open and recent issues assigned to any team. Team status is derived from
 * these in the page; finished work past the first page is not counted.
 */
function useTeamIssues(wsId: string) {
  return useQuery({
    queryKey: [...issueKeys.all(wsId), "simple-team"],
    queryFn: async () => {
      const res = await api.listIssues({
        assignee_types: ["squad"],
        limit: TEAM_ISSUES_LIMIT,
        sort_by: "updated_at",
        sort_direction: "desc",
      });
      return res.issues;
    },
    enabled: Boolean(wsId),
  });
}

/**
 * Simple-mode "Team" page: one card per team with its plain-language status.
 * Read-only apart from giving work; teams are edited in the full interface.
 */
export function TeamPage() {
  const { t } = useT("simple");
  const { t: tLayout } = useT("layout");
  const wsId = useWorkspaceId();
  const wsPaths = useWorkspacePaths();
  const squadsQuery = useQuery({ ...squadListOptions(wsId), enabled: Boolean(wsId) });
  const issuesQuery = useTeamIssues(wsId);

  const squads = (squadsQuery.data ?? []).filter((s) => !s.archived_at);
  const issues = issuesQuery.data ?? [];

  const statusText = (status: TeamStatus) => {
    if (status.kind === "working") {
      return t(($) => $.team.status_working, { count: status.count });
    }
    if (status.kind === "needs_you") {
      return t(($) => $.team.status_needs_you, { count: status.count });
    }
    return t(($) => $.team.status_idle);
  };

  return (
    <div className="flex min-h-0 flex-1 flex-col overflow-y-auto">
      <PageHeader>
        <h1 className="text-body font-medium">{tLayout(($) => $.nav.team)}</h1>
      </PageHeader>

      <div className="mx-auto flex w-full max-w-2xl flex-col gap-4 px-4 py-6">
        {squadsQuery.isPending && (
          <div className="flex flex-col gap-3">
            <Skeleton className="h-20 w-full rounded-card" />
            <Skeleton className="h-20 w-full rounded-card" />
          </div>
        )}

        {!squadsQuery.isPending && squadsQuery.isError && (
          <Alert variant="destructive">
            <AlertCircle aria-hidden="true" />
            <AlertTitle>{t(($) => $.team.load_failed)}</AlertTitle>
            <AlertDescription>
              <Button
                type="button"
                variant="outline"
                size="sm"
                onClick={() => void squadsQuery.refetch()}
              >
                {t(($) => $.team.retry)}
              </Button>
            </AlertDescription>
          </Alert>
        )}

        {!squadsQuery.isPending && !squadsQuery.isError && squads.length === 0 && (
          <Card size="sm" className="p-6">
            <p className="text-body font-medium text-foreground">
              {t(($) => $.team.empty_title)}
            </p>
          </Card>
        )}

        {squads.map((squad) => (
          <TeamCard
            key={squad.id}
            squad={squad}
            statusText={statusText(teamStatus(issues, squad.id))}
            detailHref={wsPaths.teamDetail(squad.id)}
            assignLabel={t(($) => $.team.assign)}
          />
        ))}
      </div>
    </div>
  );
}

function TeamCard({
  squad,
  statusText,
  detailHref,
  assignLabel,
}: {
  squad: Squad;
  statusText: string;
  detailHref: string;
  assignLabel: string;
}) {
  return (
    <Card size="sm" className="flex-row items-center justify-between gap-3 p-4">
      <div className="min-w-0 flex-1">
        <p className="truncate text-body font-medium text-foreground">{squad.name}</p>
        {squad.description && (
          <p className="truncate text-caption text-muted-foreground">{squad.description}</p>
        )}
        <p className="text-caption text-muted-foreground">{statusText}</p>
      </div>
      <AppLink
        href={detailHref}
        className="inline-flex h-8 shrink-0 items-center rounded-md bg-primary px-3 text-caption font-medium text-primary-foreground transition-colors hover:bg-primary/90"
      >
        {assignLabel}
      </AppLink>
    </Card>
  );
}
