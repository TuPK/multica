"use client";

import { useState } from "react";
import { toast } from "sonner";
import { errorCode } from "@delegora/core/api";
import { useExtendUserTrials } from "@delegora/core/trial";
import type { MemberWithUser } from "@delegora/core/types";
import { Button } from "@delegora/ui/components/ui/button";
import { Checkbox } from "@delegora/ui/components/ui/checkbox";
import {
  Dialog,
  DialogClose,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@delegora/ui/components/ui/dialog";
import { Input } from "@delegora/ui/components/ui/input";
import { Label } from "@delegora/ui/components/ui/label";
import { useT } from "../../i18n";

const DEFAULT_DAYS = 7;
const MIN_DAYS = 1;
const MAX_DAYS = 365;

interface TrialExtensionDialogProps {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  members: MemberWithUser[];
  workspaceId: string;
  /** A system admin extends any account, so the request names no workspace. */
  systemAdmin: boolean;
}

/**
 * Adds days to the trial of the selected members. The server decides who may be
 * extended; a refusal keeps the dialog open with its message. The dialog closes
 * only after the server accepts the request.
 */
export function TrialExtensionDialog({
  open,
  onOpenChange,
  members,
  workspaceId,
  systemAdmin,
}: TrialExtensionDialogProps) {
  const { t } = useT("members");
  const { t: tCommon } = useT("common");
  const extend = useExtendUserTrials();
  const [selected, setSelected] = useState<string[]>([]);
  const [daysText, setDaysText] = useState(String(DEFAULT_DAYS));

  const days = Number(daysText);
  const daysValid = Number.isInteger(days) && days >= MIN_DAYS && days <= MAX_DAYS;
  const canSubmit = selected.length > 0 && daysValid && !extend.isPending;

  const nameOf = (userId: string) =>
    members.find((m) => m.user_id === userId)?.name ?? userId;

  const refusalMessage = (code: string | undefined) => {
    switch (code) {
      case "trial_extension_forbidden":
        return t(($) => $.trial_extension.error_forbidden);
      case "trial_extension_requires_business":
        return t(($) => $.trial_extension.error_needs_business);
      case "trial_target_not_in_workspace":
        return t(($) => $.trial_extension.error_not_in_workspace);
      default:
        return t(($) => $.trial_extension.error_generic);
    }
  };

  const submit = async () => {
    if (!canSubmit) return;
    try {
      const result = await extend.mutateAsync({
        userIds: selected,
        days,
        workspaceId: systemAdmin ? null : workspaceId,
      });
      const updated = result.updated.map((row) => nameOf(row.user_id));
      const skipped = result.skipped.map(nameOf);
      if (updated.length > 0) {
        toast.success(t(($) => $.trial_extension.success, { names: updated.join(", ") }));
      }
      if (skipped.length > 0) {
        toast.info(t(($) => $.trial_extension.skipped, { names: skipped.join(", ") }));
      }
      setSelected([]);
      onOpenChange(false);
    } catch (err) {
      toast.error(refusalMessage(errorCode(err)));
    }
  };

  const toggle = (userId: string, on: boolean) =>
    setSelected((prev) => (on ? [...prev, userId] : prev.filter((id) => id !== userId)));

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="max-w-lg">
        <DialogHeader>
          <DialogTitle>{t(($) => $.trial_extension.title)}</DialogTitle>
          <DialogDescription>{t(($) => $.trial_extension.description)}</DialogDescription>
        </DialogHeader>
        <div className="flex flex-col gap-4">
          <div className="flex flex-col gap-1.5">
            <Label htmlFor="trial-extension-days">{t(($) => $.trial_extension.days_label)}</Label>
            <Input
              id="trial-extension-days"
              type="number"
              min={MIN_DAYS}
              max={MAX_DAYS}
              step={1}
              value={daysText}
              aria-invalid={!daysValid || undefined}
              onChange={(e) => setDaysText(e.target.value)}
            />
            {!daysValid ? (
              <p className="text-caption text-destructive">
                {t(($) => $.trial_extension.days_invalid)}
              </p>
            ) : null}
          </div>
          <fieldset className="flex max-h-72 flex-col gap-1 overflow-y-auto">
            <legend className="mb-1 text-caption text-muted-foreground">
              {t(($) => $.trial_extension.accounts_label)}
            </legend>
            {members.map((member) => {
              const id = `trial-extension-${member.user_id}`;
              return (
                <label
                  key={member.user_id}
                  htmlFor={id}
                  className="flex cursor-pointer items-center gap-3 rounded-md px-2 py-1.5 hover:bg-muted/40"
                >
                  <Checkbox
                    id={id}
                    checked={selected.includes(member.user_id)}
                    onCheckedChange={(checked) => toggle(member.user_id, checked === true)}
                  />
                  <span className="min-w-0 truncate text-body">
                    {member.name}
                    <span className="text-muted-foreground"> · {member.email}</span>
                  </span>
                </label>
              );
            })}
          </fieldset>
        </div>
        <DialogFooter>
          <DialogClose render={<Button variant="outline" />}>
            {tCommon(($) => $.cancel)}
          </DialogClose>
          <Button onClick={() => void submit()} disabled={!canSubmit} aria-busy={extend.isPending || undefined}>
            {t(($) => $.trial_extension.submit)}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
