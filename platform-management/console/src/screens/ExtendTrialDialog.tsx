import { useEffect, useState } from "react";
import { Banner } from "@astryxdesign/core/Banner";
import { Button } from "@astryxdesign/core/Button";
import { Dialog, DialogHeader } from "@astryxdesign/core/Dialog";
import { NumberInput } from "@astryxdesign/core/NumberInput";
import { getApiErrorMessage } from "../api/client";
import { useExtendUserTrials } from "../api/hooks";
import type { TrialExtensionResult } from "../api/schemas";
import { t } from "../i18n";

const DEFAULT_DAYS = 7;
const MIN_DAYS = 1;
const MAX_DAYS = 365;

export interface TrialAccount {
  id: string;
  email: string;
}

interface ExtendTrialDialogProps {
  isOpen: boolean;
  onOpenChange: (open: boolean) => void;
  /** The accounts selected on the users screen. */
  accounts: TrialAccount[];
  /** Called once the server has answered; the text says which accounts moved. */
  onDone: (message: string) => void;
}

/**
 * The result line the users screen shows: the accounts that started a trial, the
 * accounts whose trial was extended, and the ids that match no account.
 */
export function trialResultMessage(result: TrialExtensionResult, accounts: TrialAccount[]): string {
  const emailOf = (id: string) => accounts.find((a) => a.id === id)?.email ?? id;
  const started = result.updated.filter((u) => u.new_trial).map((u) => emailOf(u.user_id));
  const extended = result.updated.filter((u) => !u.new_trial).map((u) => emailOf(u.user_id));
  const parts: string[] = [];
  if (started.length > 0) {
    parts.push(t("Trial started for {0}.", started.join(", ")));
  }
  if (extended.length > 0) {
    parts.push(t("Trial extended for {0}.", extended.join(", ")));
  }
  if (result.skipped.length > 0) {
    parts.push(t("No account found for {0}.", result.skipped.map(emailOf).join(", ")));
  }
  return parts.join(" ");
}

/**
 * Adds days to the trial of the selected accounts. The dialog closes only after
 * the server accepts the request; a refusal keeps it open with the message.
 */
export function ExtendTrialDialog({ isOpen, onOpenChange, accounts, onDone }: ExtendTrialDialogProps) {
  const extend = useExtendUserTrials();
  const [days, setDays] = useState<number | null>(DEFAULT_DAYS);
  const [error, setError] = useState<string | null>(null);

  useEffect(() => {
    if (!isOpen) return;
    setDays(DEFAULT_DAYS);
    setError(null);
  }, [isOpen]);

  const daysValid = days !== null && Number.isInteger(days) && days >= MIN_DAYS && days <= MAX_DAYS;
  const canSubmit = accounts.length > 0 && daysValid && !extend.isPending;

  const submit = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!canSubmit || days === null) return;
    setError(null);
    try {
      const result = await extend.mutateAsync({ userIds: accounts.map((a) => a.id), days });
      onDone(trialResultMessage(result, accounts));
      onOpenChange(false);
    } catch (err: unknown) {
      setError(getApiErrorMessage(err, t("Failed to extend the trial")));
    }
  };

  return (
    <Dialog
      isOpen={isOpen}
      onOpenChange={(open) => !extend.isPending && onOpenChange(open)}
      purpose="form"
    >
      <form onSubmit={submit} className="space-y-4">
        <DialogHeader
          title={t("Extend trial")}
          subtitle={t(
            "Adds days to the trial of the selected accounts. An account with no trial gets one that lasts this many days. An expired trial starts again from today.",
          )}
        />

        <ul className="space-y-1 text-sm">
          {accounts.map((account) => (
            <li key={account.id} className="truncate">
              {account.email}
            </li>
          ))}
        </ul>

        <NumberInput
          id="extend-trial-days"
          label={t("Days")}
          isRequired
          min={MIN_DAYS}
          max={MAX_DAYS}
          value={days}
          onChange={(value) => setDays(value)}
          isDisabled={extend.isPending}
          width="100%"
        />

        {error && <Banner status="error" role="alert" title={error} />}

        <div className="flex justify-end gap-2">
          <Button
            type="button"
            isDisabled={extend.isPending}
            variant="secondary"
            label={t("Cancel")}
            onClick={() => onOpenChange(false)}
          />
          <Button
            type="submit"
            variant="primary"
            label={t("Extend trial")}
            isDisabled={!canSubmit}
            isLoading={extend.isPending}
          />
        </div>
      </form>
    </Dialog>
  );
}
