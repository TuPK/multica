"use client";

import type { OutcomeVerdict } from "@delegora/core/durable/outcomes";
import { GovernanceStatusPill, type GovernanceTone } from "../../governance/governance-layout";
import { useT } from "../../i18n";

// The colour follows the verdict's meaning: a pass and a fail read apart at a glance, and an
// unverified or pending result stays neutral, because nothing was checked yet.
const TONE: Record<OutcomeVerdict, GovernanceTone> = {
  pass: "success",
  partial: "warning",
  fail: "destructive",
  unverified: "neutral",
  pending: "neutral",
};

/** A verdict as a small label. `label` replaces the verdict's own text, such as a countdown. */
export function VerdictChip({ verdict, label }: { verdict: OutcomeVerdict; label?: string }) {
  const { t } = useT("durable");
  const text = label ?? t(($) => $.outcomes.verdict[verdict]);
  return (
    <GovernanceStatusPill tone={TONE[verdict]} dot>
      {text}
    </GovernanceStatusPill>
  );
}
