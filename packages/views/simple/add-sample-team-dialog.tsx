"use client";

import { useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { toast } from "sonner";
import { useAuthStore } from "@delegora/core/auth";
import { useWorkspaceId } from "@delegora/core/hooks";
import { runtimeListOptions } from "@delegora/core/runtimes";
import { SQUAD_TEMPLATES, useAddSampleTeam, type SquadTemplate } from "@delegora/core/simple";
import { Alert, AlertDescription } from "@delegora/ui/components/ui/alert";
import { Button } from "@delegora/ui/components/ui/button";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
} from "@delegora/ui/components/ui/dialog";
import { useT } from "../i18n";

export interface AddSampleTeamDialogProps {
  open: boolean;
  onOpenChange: (open: boolean) => void;
}

/**
 * Lists the sample teams and installs the one picked. Installing needs an online
 * machine; without one the dialog says so and installs nothing.
 */
export function AddSampleTeamDialog({ open, onOpenChange }: AddSampleTeamDialogProps) {
  const { t } = useT("simple");
  const wsId = useWorkspaceId();
  const userId = useAuthStore((s) => s.user?.id ?? "");
  const { data: runtimes = [] } = useQuery({
    ...runtimeListOptions(wsId),
    enabled: Boolean(wsId),
  });
  const [pendingId, setPendingId] = useState<string | null>(null);
  const [noMachine, setNoMachine] = useState(false);
  const addTeam = useAddSampleTeam(wsId, runtimes, userId);

  const install = (template: SquadTemplate) => {
    setPendingId(template.id);
    setNoMachine(false);
    addTeam.mutateAsync(template).then(
      (result) => {
        setPendingId(null);
        if (result.kind === "installed") {
          toast.success(t(($) => $.sample_team.added, { name: template.name }));
          onOpenChange(false);
        } else if (result.kind === "no_machine") {
          setNoMachine(true);
        } else {
          toast.error(t(($) => $.sample_team.failed));
        }
      },
      () => {
        setPendingId(null);
        toast.error(t(($) => $.sample_team.failed));
      },
    );
  };

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="max-h-[85vh] overflow-y-auto">
        <DialogHeader>
          <DialogTitle>{t(($) => $.sample_team.title)}</DialogTitle>
          <DialogDescription>{t(($) => $.sample_team.description)}</DialogDescription>
        </DialogHeader>

        {noMachine && (
          <Alert>
            <AlertDescription>{t(($) => $.sample_team.no_machine)}</AlertDescription>
          </Alert>
        )}

        <ul className="flex flex-col divide-y divide-surface-border rounded-card border border-surface-border">
          {SQUAD_TEMPLATES.map((template) => (
            <li key={template.id} className="flex items-center justify-between gap-3 p-3">
              <div className="min-w-0 flex-1">
                <p className="truncate text-body font-medium text-foreground">{template.name}</p>
                <p className="line-clamp-2 text-caption text-muted-foreground">
                  {template.description}
                </p>
              </div>
              <Button
                type="button"
                size="sm"
                variant="outline"
                disabled={pendingId !== null}
                onClick={() => install(template)}
              >
                {pendingId === template.id
                  ? t(($) => $.sample_team.adding)
                  : t(($) => $.sample_team.add)}
              </Button>
            </li>
          ))}
        </ul>
      </DialogContent>
    </Dialog>
  );
}
