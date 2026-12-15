"use client";

import { useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { toast } from "sonner";
import { useAuthStore } from "@delegora/core/auth";
import { useWorkspaceId } from "@delegora/core/hooks";
import { runtimeListOptions } from "@delegora/core/runtimes";
import { pickRuntime, starterTeamTemplate, useAddSampleTeam } from "@delegora/core/simple";
import { squadListOptions } from "@delegora/core/workspace/queries";
import { Button } from "@delegora/ui/components/ui/button";
import { Card } from "@delegora/ui/components/ui/card";
import { useT } from "../i18n";

/**
 * The starter team for the person's profession, offered until it is installed.
 * Installing needs an online machine; without one the card shows the team as
 * waiting for a machine and offers no install. Installing twice does not make a
 * second team: the quickstart reuses the team it already made.
 */
export function StarterTeamCard({ role }: { role: string | null | undefined }) {
  const { t } = useT("simple");
  const wsId = useWorkspaceId();
  const userId = useAuthStore((s) => s.user?.id ?? "");
  const template = starterTeamTemplate(role);
  const { data: squads = [] } = useQuery({ ...squadListOptions(wsId), enabled: Boolean(wsId) });
  const { data: runtimes = [] } = useQuery({ ...runtimeListOptions(wsId), enabled: Boolean(wsId) });
  const addTeam = useAddSampleTeam(wsId, runtimes, userId);
  const [pending, setPending] = useState(false);
  const machineReady = pickRuntime({ runtimes, squadRuntimeId: null, userId }) !== null;

  if (!template) return null;
  const installed = squads.some((s) => !s.archived_at && s.template_key === template.id);
  if (installed) return null;

  const install = () => {
    setPending(true);
    addTeam.mutateAsync(template).then(
      (result) => {
        setPending(false);
        if (result.kind === "installed") {
          toast.success(t(($) => $.sample_team.added, { name: template.name }));
        } else if (result.kind === "no_machine") {
          toast.error(t(($) => $.sample_team.no_machine));
        } else {
          toast.error(t(($) => $.sample_team.failed));
        }
      },
      () => {
        setPending(false);
        toast.error(t(($) => $.sample_team.failed));
      },
    );
  };

  return (
    <Card size="sm" className="flex-col gap-3 p-4">
      <p className="text-caption text-muted-foreground">{t(($) => $.starter_team.title)}</p>
      <p className="text-body font-medium text-foreground">{template.name}</p>
      <p className="text-caption text-muted-foreground">{template.description}</p>
      {machineReady ? (
        <div>
          <Button type="button" size="sm" disabled={pending} onClick={install}>
            {pending ? t(($) => $.sample_team.adding) : t(($) => $.starter_team.install)}
          </Button>
        </div>
      ) : (
        <p className="text-caption text-muted-foreground">{t(($) => $.starter_team.waiting_machine)}</p>
      )}
    </Card>
  );
}
