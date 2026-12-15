"use client";

import { useState } from "react";
import { toast } from "sonner";
import { assignWorkIssue, useAssignWork, type AssignWorkTarget } from "@delegora/core/simple";
import { Button } from "@delegora/ui/components/ui/button";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@delegora/ui/components/ui/dialog";
import { Textarea } from "@delegora/ui/components/ui/textarea";
import { useT } from "../i18n";

export interface AssignWorkDialogProps {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  wsId: string;
  target: AssignWorkTarget;
  targetName: string;
}

/**
 * Asks what a team or an assistant should do and creates the work for it. The
 * dialog closes only after the issue is created; on failure the text is kept.
 */
export function AssignWorkDialog({
  open,
  onOpenChange,
  wsId,
  target,
  targetName,
}: AssignWorkDialogProps) {
  const { t } = useT("simple");
  const [text, setText] = useState("");
  const assign = useAssignWork(wsId);
  const canSubmit = text.trim() !== "" && !assign.isPending;

  const submit = () => {
    const request = assignWorkIssue(text, target);
    if (!request) return;
    assign.mutateAsync(request).then(
      () => {
        toast.success(t(($) => $.assign_work.sent));
        setText("");
        onOpenChange(false);
      },
      () => {
        toast.error(t(($) => $.assign_work.failed));
      },
    );
  };

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent>
        <DialogHeader>
          <DialogTitle>{t(($) => $.assign_work.title, { name: targetName })}</DialogTitle>
          <DialogDescription>{t(($) => $.assign_work.description)}</DialogDescription>
        </DialogHeader>
        <label className="flex flex-col gap-1.5 text-caption text-muted-foreground">
          <span className="sr-only">{t(($) => $.assign_work.label)}</span>
          <Textarea
            value={text}
            onChange={(e) => setText(e.target.value)}
            placeholder={t(($) => $.assign_work.placeholder)}
            rows={5}
            disabled={assign.isPending}
          />
        </label>
        <DialogFooter>
          <Button
            type="button"
            variant="outline"
            onClick={() => onOpenChange(false)}
            disabled={assign.isPending}
          >
            {t(($) => $.assign_work.cancel)}
          </Button>
          <Button type="button" onClick={submit} disabled={!canSubmit}>
            {assign.isPending
              ? t(($) => $.assign_work.submitting)
              : t(($) => $.assign_work.submit)}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
