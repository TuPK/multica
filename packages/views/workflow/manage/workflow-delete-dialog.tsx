"use client";

import { Button } from "@delegora/ui/components/ui/button";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@delegora/ui/components/ui/dialog";
import { AlertTriangle, Loader2 } from "@delegora/ui/icons";
import { useT } from "../../i18n";
import type { IssueWorkflow } from "@delegora/core/types";
import type { DeleteBlocker } from "../workflow-data";

export interface WorkflowDeleteDialogProps {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  workflow: IssueWorkflow | null;
  /** Why the workflow cannot be deleted. Any entry blocks the delete. */
  blockers?: DeleteBlocker[];
  onConfirmDelete: () => void;
  isDeleting?: boolean;
}

export function WorkflowDeleteDialog({
  open,
  onOpenChange,
  workflow,
  blockers = [],
  onConfirmDelete,
  isDeleting,
}: WorkflowDeleteDialogProps) {
  const { t } = useT("workflow");
  if (!workflow) return null;

  const isBlocked = blockers.length > 0;

  // Unknown codes fall back to the default message; the server's own text is
  // English and would not match the locale.
  const blockerMessage = (blocker: DeleteBlocker): string => {
    switch (blocker.code) {
      case "workflow_is_squad_active":
        return t(($) => $.manage.delete_dialog.blocked_squads, { count: blocker.count });
      default:
        return t(($) => $.manage.delete_dialog.blocked_default);
    }
  };

  if (isBlocked) {
    return (
      <Dialog open={open} onOpenChange={onOpenChange}>
        <DialogContent className="sm:max-w-md">
          <DialogHeader>
            <div className="flex items-center gap-2 text-destructive">
              <AlertTriangle aria-hidden="true" className="size-5 shrink-0" />
              <DialogTitle>{t(($) => $.manage.delete_dialog.blocked_title)}</DialogTitle>
            </div>
            <DialogDescription className="min-w-0 break-words pt-1 text-label font-medium text-foreground">
              {workflow.name}
            </DialogDescription>
          </DialogHeader>

          <div className="space-y-2 text-label text-muted-foreground">
            {blockers.map((blocker) => (
              <p
                key={blocker.code}
                className="min-w-0 break-words rounded-lg border border-surface-border bg-muted/45 px-3 py-2.5 leading-relaxed text-foreground"
              >
                {blockerMessage(blocker)}
              </p>
            ))}
          </div>

          <DialogFooter>
            <Button
              type="button"
              variant="outline"
              onClick={() => onOpenChange(false)}
            >
              {t(($) => $.manage.delete_dialog.cancel)}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
    );
  }

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="sm:max-w-md">
        <DialogHeader>
          <DialogTitle>{t(($) => $.manage.delete_dialog.title)}</DialogTitle>
          <DialogDescription>
            {t(($) => $.manage.delete_dialog.warning)}
          </DialogDescription>
        </DialogHeader>

        <div className="min-w-0 break-words rounded-lg border border-surface-border bg-muted/40 px-3 py-2.5 text-body font-medium text-foreground">
          {workflow.name}
        </div>

        <DialogFooter>
          <Button
            type="button"
            variant="outline"
            onClick={() => onOpenChange(false)}
            disabled={isDeleting}
          >
            {t(($) => $.manage.delete_dialog.cancel)}
          </Button>
          <Button
            type="button"
            variant="destructive"
            onClick={onConfirmDelete}
            disabled={isDeleting}
            aria-busy={isDeleting || undefined}
          >
            {isDeleting ? (
              <Loader2 aria-hidden="true" className="animate-spin motion-reduce:animate-none" />
            ) : null}
            <span>{t(($) => $.manage.delete_dialog.confirm)}</span>
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
