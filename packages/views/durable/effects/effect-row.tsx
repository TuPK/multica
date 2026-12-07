"use client";

import type { Decision, Effect, EffectStatus } from "@delegora/core/durable/effects";
import { Button } from "@delegora/ui/components/ui/button";
import { Undo2 } from "@delegora/ui/icons";
import { cn } from "@delegora/ui/lib/utils";
import { GovernanceStatusPill, type GovernanceTone } from "../../governance/governance-layout";
import { useLocale, useT } from "../../i18n";

const DECISION_TONE: Record<Decision, GovernanceTone> = {
  allow: "success",
  confirm: "info",
  rehearse: "warning",
  block: "destructive",
};

const STATUS_TONE: Record<EffectStatus, GovernanceTone> = {
  executed: "success",
  blocked: "destructive",
  awaiting: "warning",
  failed: "destructive",
  undone: "neutral",
  declared: "info",
};

/**
 * One effect event: what was done or held, where, and by which source (durable spec 4.4).
 * The undo button appears only while the server says the undo window is open.
 */
export function EffectRow({
  effect,
  onUndo,
  undoing = false,
  className,
}: {
  effect: Effect;
  onUndo?: (id: string) => void;
  undoing?: boolean;
  className?: string;
}) {
  const { t } = useT("durable");
  const locale = useLocale();
  const when = new Date(effect.created_at);
  const undoUntil = effect.undo_until ? new Date(effect.undo_until) : null;

  return (
    <li className={cn("flex flex-col gap-2.5 py-3 sm:flex-row sm:items-start sm:justify-between", className)}>
      <div className="flex min-w-0 flex-1 flex-col gap-1.5">
        <span className="break-words text-body font-medium text-foreground">
          {effect.summary || effect.target}
        </span>
        <div className="flex flex-wrap items-center gap-x-2 gap-y-1.5 text-caption text-muted-foreground">
          <GovernanceStatusPill tone={DECISION_TONE[effect.decision]}>
            {t(($) => $.effects.decision[effect.decision])}
          </GovernanceStatusPill>
          <GovernanceStatusPill tone={STATUS_TONE[effect.status]} dot>
            {t(($) => $.effects.status[effect.status])}
          </GovernanceStatusPill>
          <span className="rounded-md bg-muted px-1.5 py-0.5 text-caption text-foreground">
            {t(($) => $.intent.effect_class[effect.effect_class])}
          </span>
          <span>{t(($) => $.intent.source[effect.source])}</span>
          <span aria-hidden="true">·</span>
          <time dateTime={effect.created_at} className="tabular-nums">
            {when.toLocaleString(locale)}
          </time>
        </div>
      </div>
      {effect.undo_available && onUndo ? (
        <Button
          type="button"
          variant="outline"
          size="sm"
          disabled={undoing}
          aria-busy={undoing || undefined}
          title={undoUntil ? t(($) => $.effects.undo_until, { time: undoUntil.toLocaleString(locale) }) : undefined}
          onClick={() => onUndo(effect.id)}
        >
          <Undo2 className="size-3.5" aria-hidden="true" />
          {t(($) => $.effects.undo)}
        </Button>
      ) : null}
    </li>
  );
}
