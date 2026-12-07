"use client";

import type { GoalConfidence, GoalStatus } from "@delegora/core/governance";
import { useT } from "../i18n";
import { GovernanceStatusPill, type GovernanceTone } from "./governance-layout";

const STATUS_TONE: Record<GoalStatus, GovernanceTone> = {
  draft: "neutral",
  active: "brand",
  achieved: "success",
  missed: "destructive",
  dropped: "neutral",
  unknown: "neutral",
};

/** A goal's status as a small badge. An unknown status reads as unknown. */
export function GoalStatusBadge({ status }: { status: GoalStatus }) {
  const { t } = useT("governance");
  return (
    <GovernanceStatusPill tone={STATUS_TONE[status]} dot data-testid="goal-status">
      {t(($) => $.goals.status[status])}
    </GovernanceStatusPill>
  );
}

const CONFIDENCE_TONE: Record<GoalConfidence, GovernanceTone> = {
  on_track: "success",
  at_risk: "warning",
  off_track: "destructive",
  unknown: "neutral",
};

/** A confidence chip. The label says so when the owner has overridden it. */
export function GoalConfidenceChip({ confidence, overridden }: { confidence: GoalConfidence; overridden?: boolean }) {
  const { t } = useT("governance");
  return (
    <GovernanceStatusPill tone={CONFIDENCE_TONE[confidence]} dot data-testid="goal-confidence">
      <span>{t(($) => $.goals.confidence[confidence])}</span>
      {overridden ? <span className="text-muted-foreground">{t(($) => $.goals.confidence.overridden)}</span> : null}
    </GovernanceStatusPill>
  );
}
