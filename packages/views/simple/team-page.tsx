"use client";

import { useState } from "react";
import { useQueries, useQuery } from "@tanstack/react-query";
import { useAuthStore } from "@delegora/core/auth";
import { api } from "@delegora/core/api";
import { AlertCircle } from "@delegora/ui/icons";
import { useWorkspaceId } from "@delegora/core/hooks";
import { soloAssistants, teamStatus, type AssignWorkTarget, type TeamStatus } from "@delegora/core/simple";
import type { Agent, Squad } from "@delegora/core/types";
import { agentListOptions, squadListOptions, workspaceKeys } from "@delegora/core/workspace/queries";
import { Alert, AlertDescription, AlertTitle } from "@delegora/ui/components/ui/alert";
import { Button } from "@delegora/ui/components/ui/button";
import { Card } from "@delegora/ui/components/ui/card";
import { Skeleton } from "@delegora/ui/components/ui/skeleton";
import { useT } from "../i18n";
import { PageHeader } from "../layout/page-header";
import { AddSampleTeamDialog } from "./add-sample-team-dialog";
import { AssignWorkDialog } from "./assign-work-dialog";
import { StarterTeamCard } from "./starter-team-card";
import { useTeamIssues } from "./use-team-issues";

/**
 * Simple-mode "Team" page: one card per team with its plain-language status.
 * Read-only apart from giving work and adding a sample team; teams are edited
 * in the full interface.
 */
export function TeamPage() {
  const { t } = useT("simple");
  const { t: tLayout } = useT("layout");
  const wsId = useWorkspaceId();
  const storedRole = useAuthStore((s) => s.user?.onboarding_questionnaire?.role);
  const role = typeof storedRole === "string" ? storedRole : null;
  const [assignTo, setAssignTo] = useState<{ target: AssignWorkTarget; name: string } | null>(null);
  const [addOpen, setAddOpen] = useState(false);
  const squadsQuery = useQuery({ ...squadListOptions(wsId), enabled: Boolean(wsId) });
  const agentsQuery = useQuery({ ...agentListOptions(wsId), enabled: Boolean(wsId) });
  const issuesQuery = useTeamIssues(wsId);

  const squads = (squadsQuery.data ?? []).filter((s) => !s.archived_at);
  const issues = issuesQuery.data ?? [];

  // Members of each team, from the same cache the team page reads. Assistants
  // outside every team are the ones no team lists.
  const membersQueries = useQueries({
    queries: squads.map((squad) => ({
      queryKey: [...workspaceKeys.squads(wsId), squad.id, "simple-members"],
      queryFn: () => api.listSquadMembers(squad.id),
      enabled: Boolean(wsId),
    })),
  });
  const membersLoaded = membersQueries.every((q) => q.isSuccess);
  const memberAgentIds = new Set(
    membersQueries.flatMap((q) =>
      (q.data ?? []).filter((m) => m.member_type === "agent").map((m) => m.member_id),
    ),
  );
  const solo: Agent[] =
    membersLoaded && agentsQuery.data ? soloAssistants(agentsQuery.data, memberAgentIds) : [];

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
            assignLabel={t(($) => $.team.assign)}
            onAssign={() =>
              setAssignTo({
                target: { assignee_type: "squad", assignee_id: squad.id },
                name: squad.name,
              })
            }
          />
        ))}

        {solo.length > 0 && (
          <section className="flex flex-col gap-2.5">
            <h2 className="font-heading text-title-sm font-medium text-foreground">
              {t(($) => $.team.solo_heading)}
            </h2>
            {solo.map((agent) => (
              <Card key={agent.id} size="sm" className="flex-row items-center justify-between gap-3 p-4">
                <div className="min-w-0 flex-1">
                  <p className="truncate text-body font-medium text-foreground">{agent.name}</p>
                  {agent.description && (
                    <p className="line-clamp-2 text-caption text-muted-foreground">
                      {agent.description}
                    </p>
                  )}
                </div>
                <Button
                  type="button"
                  size="sm"
                  className="shrink-0"
                  onClick={() =>
                    setAssignTo({
                      target: { assignee_type: "agent", assignee_id: agent.id },
                      name: agent.name,
                    })
                  }
                >
                  {t(($) => $.team.assign)}
                </Button>
              </Card>
            ))}
          </section>
        )}

        {!squadsQuery.isPending && !squadsQuery.isError && <StarterTeamCard role={role} />}

        {!squadsQuery.isPending && !squadsQuery.isError && (
          <div className="flex justify-center pt-2">
            <Button type="button" variant="outline" onClick={() => setAddOpen(true)}>
              {t(($) => $.team.add_sample)}
            </Button>
          </div>
        )}
      </div>

      {assignTo && wsId && (
        <AssignWorkDialog
          open
          onOpenChange={(open) => {
            if (!open) setAssignTo(null);
          }}
          wsId={wsId}
          target={assignTo.target}
          targetName={assignTo.name}
        />
      )}
      <AddSampleTeamDialog open={addOpen} onOpenChange={setAddOpen} />
    </div>
  );
}

function TeamCard({
  squad,
  statusText,
  assignLabel,
  onAssign,
}: {
  squad: Squad;
  statusText: string;
  assignLabel: string;
  onAssign: () => void;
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
      <Button type="button" size="sm" onClick={onAssign} className="shrink-0">
        {assignLabel}
      </Button>
    </Card>
  );
}
