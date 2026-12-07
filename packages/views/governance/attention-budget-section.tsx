"use client";

import { useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { toast } from "sonner";
import {
  ATTENTION_SPLITS,
  attentionBudgetOptions,
  useSetAttentionBudget,
  type AttentionBudget,
  type AttentionSplit,
} from "@delegora/core/governance";
import { useFeatureEnabled } from "@delegora/core/config";
import { DURABLE_FLAGS } from "@delegora/core/durable";
import { Button } from "@delegora/ui/components/ui/button";
import { Input } from "@delegora/ui/components/ui/input";
import { Label } from "@delegora/ui/components/ui/label";
import { Progress } from "@delegora/ui/components/ui/progress";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@delegora/ui/components/ui/select";
import { Clock } from "@delegora/ui/icons";
import { useT } from "../i18n";
import { GovernanceCard } from "./governance-layout";

const MAX_MINUTES_PER_WEEK = 7 * 24 * 60;

/**
 * The weekly attention budget (durable spec 7.3): the minutes people spend on
 * questions each week, the split between squads, and what this week has used.
 * Shown only while durable_principal is on.
 */
export function AttentionBudgetSection({ wsId, editable }: { wsId: string; editable: boolean }) {
  // The live flag decides: a cached answer from before the flag changed must not show the form.
  const principalOn = useFeatureEnabled(DURABLE_FLAGS.principal, false);
  const { data } = useQuery({ ...attentionBudgetOptions(wsId), enabled: !!wsId && principalOn });
  if (!principalOn || !data?.enabled) return null;
  return (
    <AttentionBudgetForm
      key={`${data.minutes_per_week}:${data.split}`}
      wsId={wsId}
      initial={data}
      editable={editable}
    />
  );
}

/**
 * The budget as a draft. It is keyed by the saved value, so a saved change starts
 * the form again from the server's answer.
 */
function AttentionBudgetForm({
  wsId,
  initial,
  editable,
}: {
  wsId: string;
  initial: AttentionBudget;
  editable: boolean;
}) {
  const { t } = useT("governance");
  const save = useSetAttentionBudget(wsId);
  const [minutes, setMinutes] = useState(String(initial.minutes_per_week));
  const [split, setSplit] = useState<AttentionSplit>(initial.split);
  const parsed = Number(minutes);
  const valid = minutes.trim() !== "" && Number.isInteger(parsed) && parsed >= 0 && parsed <= MAX_MINUTES_PER_WEEK;
  const dirty = valid && (parsed !== initial.minutes_per_week || split !== initial.split);
  const busy = save.isPending;
  const usagePercent =
    initial.minutes_per_week > 0
      ? Math.min(100, Math.round((initial.spent_minutes / initial.minutes_per_week) * 100))
      : 0;

  return (
    <section className="flex min-w-0 flex-col" aria-labelledby="governance-attention-heading">
      <GovernanceCard className="flex h-full flex-col overflow-hidden">
        <form
          className="flex h-full flex-col"
          onSubmit={(event) => {
            event.preventDefault();
            if (!editable || !dirty || busy) return;
            save.mutate(
              { minutes_per_week: parsed, split },
              {
                onSuccess: () => toast.success(t(($) => $.controls.attention_saved)),
                onError: () => toast.error(t(($) => $.controls.attention_save_failed)),
              },
            );
          }}
        >
          <div className="flex items-center gap-2 border-b border-surface-border bg-muted/25 px-5 py-3.5">
            <Clock aria-hidden="true" className="size-4 shrink-0 text-muted-foreground" />
            <h2 id="governance-attention-heading" className="text-title-sm font-semibold text-foreground">
              {t(($) => $.controls.attention_heading)}
            </h2>
          </div>

          <div className="flex flex-1 flex-col gap-4 p-5">
            <div className="flex flex-col gap-1.5 rounded-lg border border-surface-border bg-muted/25 px-3.5 py-2.5">
              <p className="text-caption font-medium tabular-nums text-foreground">
                {t(($) => $.controls.attention_spent, {
                  spent: Math.round(initial.spent_minutes),
                  budget: initial.minutes_per_week,
                })}
              </p>
              <Progress value={usagePercent} className="w-full" />
            </div>

            <div className="grid grid-cols-1 gap-3 sm:grid-cols-[9rem_minmax(0,1fr)]">
              <div className="flex flex-col gap-1.5">
                <Label htmlFor="governance-attention-minutes" className="text-caption font-medium text-foreground">
                  {t(($) => $.controls.attention_minutes)}
                </Label>
                <Input
                  id="governance-attention-minutes"
                  type="number"
                  inputMode="numeric"
                  min={0}
                  max={MAX_MINUTES_PER_WEEK}
                  step={1}
                  value={minutes}
                  disabled={!editable || busy}
                  aria-invalid={!valid}
                  onChange={(event) => setMinutes(event.target.value)}
                  className="w-full"
                />
              </div>
              <div className="flex min-w-0 flex-col gap-1.5">
                <span className="text-caption font-medium text-foreground">{t(($) => $.controls.attention_split)}</span>
                <Select
                  items={ATTENTION_SPLITS.map((option) => ({
                    value: option,
                    label: t(($) => $.controls.attention_split_options[option]),
                  }))}
                  value={split}
                  disabled={!editable || busy}
                  onValueChange={(next) => {
                    if (next) setSplit(next as AttentionSplit);
                  }}
                >
                  <SelectTrigger aria-label={t(($) => $.controls.attention_split)} className="w-full">
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    {ATTENTION_SPLITS.map((option) => (
                      <SelectItem key={option} value={option}>
                        {t(($) => $.controls.attention_split_options[option])}
                      </SelectItem>
                    ))}
                  </SelectContent>
                </Select>
              </div>
            </div>

            {!valid ? (
              <p role="alert" className="text-caption text-destructive">
                {t(($) => $.controls.attention_invalid, { max: MAX_MINUTES_PER_WEEK })}
              </p>
            ) : null}

            <p className="text-caption leading-relaxed text-muted-foreground">{t(($) => $.controls.attention_hint)}</p>
          </div>

          <div className="flex justify-end border-t border-surface-border bg-muted/25 px-5 py-3">
            <Button type="submit" size="sm" disabled={!editable || !dirty || busy} aria-busy={busy || undefined}>
              {t(($) => $.controls.attention_save)}
            </Button>
          </div>
        </form>
      </GovernanceCard>
    </section>
  );
}
