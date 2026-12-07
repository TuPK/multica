"use client";

import { useEffect, useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { toast } from "sonner";
import {
  DEFAULT_AUTONOMY_LEVEL,
  squadAutonomyOptions,
  useSetSquadAutonomy,
  type AutonomyLevel,
} from "@delegora/core/governance";
import type { Squad } from "@delegora/core/types";
import { Button } from "@delegora/ui/components/ui/button";
import { Label } from "@delegora/ui/components/ui/label";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@delegora/ui/components/ui/select";
import { Textarea } from "@delegora/ui/components/ui/textarea";
import { useT } from "../i18n";
import { AUTONOMY_LEVEL_KEYS } from "./autonomy-levels";
import { GovernanceStatusPill, type GovernanceTone } from "./governance-layout";

const LEVELS: readonly AutonomyLevel[] = [0, 1, 2, 3];

const LEVEL_TONE: Record<AutonomyLevel, GovernanceTone> = {
  0: "neutral",
  1: "info",
  2: "brand",
  3: "success",
};

/**
 * One squad's autonomy level: the level, the reason of its last change, and, for
 * the boss (`editable`), a change with a reason. The Governance tab and the
 * company room's panel both show it, so they share the server state and the copy.
 */
export function SquadAutonomyEditor({ wsId, squad, editable }: { wsId: string; squad: Squad; editable: boolean }) {
  const { t } = useT("governance");
  const { data: view } = useQuery(squadAutonomyOptions(wsId, squad.id));
  const level = view?.level ?? squad.autonomy_level ?? DEFAULT_AUTONOMY_LEVEL;
  const reason = view?.reason ?? "";
  const changedAt = view?.changed_at ?? null;
  const change = useSetSquadAutonomy(wsId, squad.id);

  const [draftLevel, setDraftLevel] = useState<number>(level);
  const [reasonText, setReasonText] = useState("");
  useEffect(() => setDraftLevel(level), [level]);

  const levelKey = AUTONOMY_LEVEL_KEYS[level as AutonomyLevel];
  const levelTone = LEVEL_TONE[level as AutonomyLevel] ?? "neutral";
  const canSave = editable && !change.isPending && draftLevel !== level && reasonText.trim() !== "";

  const levelItems = LEVELS.map((value) => ({
    value: String(value),
    label: `L${value} ${t(($) => $.autonomy.levels[AUTONOMY_LEVEL_KEYS[value]].name)}`,
  }));

  return (
    <div className="@container flex flex-col gap-3">
      <div className="flex min-w-0 flex-wrap items-center gap-x-2.5 gap-y-1">
        <GovernanceStatusPill tone={levelTone} dot>
          {t(($) => $.autonomy.level_tag, { level })}
          {levelKey ? ` ${t(($) => $.autonomy.levels[levelKey].name)}` : ""}
        </GovernanceStatusPill>
        {reason ? (
          <span className="min-w-0 break-words text-caption text-muted-foreground">
            {reason}
            {changedAt ? ` · ${new Date(changedAt).toLocaleDateString()}` : ""}
          </span>
        ) : (
          <span className="text-caption text-muted-foreground">{t(($) => $.autonomy.default_level)}</span>
        )}
      </div>

      {editable ? (
        <form
          className="flex flex-col gap-3 rounded-lg border border-surface-border bg-muted/25 p-3 @lg:flex-row @lg:items-end"
          onSubmit={(event) => {
            event.preventDefault();
            if (!canSave) return;
            change.mutate(
              { level: draftLevel as AutonomyLevel, reason: reasonText.trim() },
              {
                onSuccess: () => {
                  setReasonText("");
                  toast.success(t(($) => $.autonomy.level_saved));
                },
                onError: () => toast.error(t(($) => $.autonomy.level_save_failed)),
              },
            );
          }}
        >
          <div className="flex shrink-0 flex-col gap-1.5">
            <Label className="text-caption font-medium text-foreground">{t(($) => $.autonomy.level_label)}</Label>
            <Select
              items={levelItems}
              value={String(draftLevel)}
              disabled={change.isPending}
              onValueChange={(value) => {
                if (value) setDraftLevel(Number(value));
              }}
            >
              <SelectTrigger aria-label={t(($) => $.autonomy.level_label)} className="w-full bg-surface @lg:w-44">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                {levelItems.map((item) => (
                  <SelectItem key={item.value} value={item.value}>
                    {item.label}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
          </div>
          <div className="flex min-w-0 flex-1 flex-col gap-1.5">
            <Label htmlFor={`autonomy-reason-${squad.id}`} className="text-caption font-medium text-foreground">
              {t(($) => $.autonomy.reason_label)}
            </Label>
            <Textarea
              id={`autonomy-reason-${squad.id}`}
              value={reasonText}
              maxLength={500}
              rows={2}
              placeholder={t(($) => $.autonomy.reason_placeholder)}
              disabled={change.isPending}
              className="min-h-9 bg-surface"
              onChange={(event) => setReasonText(event.target.value)}
            />
          </div>
          <Button
            type="submit"
            size="sm"
            disabled={!canSave}
            aria-busy={change.isPending || undefined}
            className="shrink-0 self-start @lg:self-end"
          >
            {t(($) => $.autonomy.save_level)}
          </Button>
        </form>
      ) : null}
    </div>
  );
}
