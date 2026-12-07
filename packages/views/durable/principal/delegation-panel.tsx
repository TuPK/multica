"use client";

import { useState } from "react";
import { toast } from "sonner";
import {
  DEFAULT_DELEGATION_MIN_CONFIDENCE,
  isForbiddenDelegationKind,
  useDisablePrincipalDelegation,
  useEnablePrincipalDelegation,
  usePrincipalDelegations,
  type PrincipalDelegation,
  type PrincipalKindAccuracy,
} from "@delegora/core/durable/principal";
import { Button } from "@delegora/ui/components/ui/button";
import { Input } from "@delegora/ui/components/ui/input";
import { Label } from "@delegora/ui/components/ui/label";
import { AlertCircle, Loader2, Lock, ShieldCheck } from "@delegora/ui/icons";
import {
  GovernanceCard,
  GovernanceSection,
  GovernanceStatusPill,
} from "../../governance/governance-layout";
import { useT } from "../../i18n";
import { decisionKindLabel, principalErrorMessage } from "./error-copy";

// Standard decision kinds from durable spec 6.2 & 6.5. Delegatable kinds show live delegation
// status and accuracy from GET /api/principal/delegations; forbidden kinds stay locked in the UI
// (the server enforces the same rule).
const DELEGATABLE_KINDS = [
  "general",
  "inquiry",
  "outcome",
  "proposal:general",
  "proposal:hire",
  "proposal:promote",
  "effect:write",
  "effect:send",
] as const;

const LOCKED_KINDS = [
  "proposal:org_change",
  "proposal:launch",
  "proposal:stage_gate",
  "effect:spend",
  "effect:share",
  "proposal:budget",
  "proposal:autonomy",
  "proposal:envelope",
  "proposal:policy",
  "proposal:profile",
] as const;

/**
 * Per-kind delegation status, accuracy and enable/disable controls (durable spec 6.5).
 * Reads active/latest-disabled delegations and per-kind accuracy from GET /api/principal/delegations.
 */
export function DelegationPanel({ wsId, extraKinds = [] }: { wsId: string; extraKinds?: string[] }) {
  const { t } = useT("durable");
  const delegationsQuery = usePrincipalDelegations(wsId);
  const enable = useEnablePrincipalDelegation(wsId);
  const disable = useDisablePrincipalDelegation(wsId);
  const [minConfidence, setMinConfidence] = useState(String(DEFAULT_DELEGATION_MIN_CONFIDENCE));
  const [busyKind, setBusyKind] = useState<string | null>(null);

  const parsedConfidence = Number(minConfidence);
  const validConfidence =
    minConfidence.trim() !== "" &&
    Number.isFinite(parsedConfidence) &&
    parsedConfidence > 0 &&
    parsedConfidence <= 1;

  const apiDelegations = delegationsQuery.data?.delegations ?? [];
  const apiKinds = delegationsQuery.data?.kinds ?? [];

  const delegationByKind = new Map<string, PrincipalDelegation>(
    apiDelegations.map((entry) => [entry.decision_kind, entry]),
  );
  const accuracyByKind = new Map<string, PrincipalKindAccuracy>(
    apiKinds.map((entry) => [entry.decision_kind, entry]),
  );

  const discoveredKinds = [
    ...extraKinds,
    ...apiDelegations.map((d) => d.decision_kind),
    ...apiKinds.map((k) => k.decision_kind),
  ];
  const delegatable = uniqueKinds([
    ...DELEGATABLE_KINDS,
    ...discoveredKinds.filter((k) => !isForbiddenDelegationKind(k)),
  ]);
  const locked = uniqueKinds([
    ...LOCKED_KINDS,
    ...discoveredKinds.filter((k) => isForbiddenDelegationKind(k)),
  ]);

  const handleEnable = (kind: string) => {
    if (isForbiddenDelegationKind(kind) || !validConfidence || busyKind !== null) return;
    setBusyKind(kind);
    enable.mutateAsync({ decision_kind: kind, min_confidence: parsedConfidence }).then(
      () => {
        toast.success(t(($) => $.principal.delegation.enabled, { kind: decisionKindLabel(kind, t) }));
        setBusyKind((prev) => (prev === kind ? null : prev));
      },
      (err: unknown) => {
        toast.error(principalErrorMessage(err, t, t(($) => $.principal.delegation.enable_failed)));
        setBusyKind((prev) => (prev === kind ? null : prev));
      },
    );
  };

  const handleDisable = (kind: string) => {
    if (busyKind !== null) return;
    setBusyKind(kind);
    disable.mutateAsync(kind).then(
      () => {
        toast.success(t(($) => $.principal.delegation.disabled, { kind: decisionKindLabel(kind, t) }));
        setBusyKind((prev) => (prev === kind ? null : prev));
      },
      (err: unknown) => {
        toast.error(principalErrorMessage(err, t, t(($) => $.principal.delegation.disable_failed)));
        setBusyKind((prev) => (prev === kind ? null : prev));
      },
    );
  };

  return (
    <GovernanceSection
      icon={ShieldCheck}
      headingId="principal-delegation-heading"
      title={t(($) => $.principal.delegation.title)}
      description={t(($) => $.principal.delegation.rules_note)}
    >
      {delegationsQuery.isError ? (
        <GovernanceCard className="flex items-center gap-2.5 px-4 py-3.5 text-caption text-destructive">
          <AlertCircle aria-hidden="true" className="size-4 shrink-0" />
          <p role="alert">{t(($) => $.principal.delegation.load_failed)}</p>
        </GovernanceCard>
      ) : delegationsQuery.isPending ? (
        <div className="flex items-center justify-center py-6">
          <Loader2 className="size-4 animate-spin text-muted-foreground motion-reduce:animate-none" />
        </div>
      ) : (
        <GovernanceCard className="overflow-hidden">
          <div className="flex flex-wrap items-center justify-between gap-3 border-b border-surface-border bg-muted/25 px-4 py-3 sm:px-5">
            <Label htmlFor="principal-delegation-confidence" className="text-label font-medium text-foreground">
              {t(($) => $.principal.delegation.min_confidence)}
            </Label>
            <Input
              id="principal-delegation-confidence"
              type="number"
              inputMode="decimal"
              min={0.01}
              max={1}
              step={0.05}
              value={minConfidence}
              aria-invalid={!validConfidence}
              onChange={(e) => setMinConfidence(e.target.value)}
              className="w-28 bg-surface tabular-nums"
            />
          </div>

          <ul className="flex flex-col divide-y divide-surface-border">
            {delegatable.map((kind) => {
              const label = decisionKindLabel(kind, t);
              const delegation = delegationByKind.get(kind);
              const accuracy = accuracyByKind.get(kind);
              const isOn = delegation?.enabled === true;
              const eligible = accuracy?.eligible === true;
              const isBusy = busyKind === kind;
              return (
                <li
                  key={kind}
                  className="flex flex-col gap-3 px-4 py-3.5 sm:flex-row sm:items-center sm:justify-between sm:px-5"
                >
                  <div className="flex min-w-0 flex-1 flex-col gap-1">
                    <div className="flex flex-wrap items-center gap-2">
                      <span className="text-body font-medium text-foreground">{label}</span>
                      <GovernanceStatusPill tone={isOn ? "success" : "neutral"} dot>
                        {isOn
                          ? t(($) => $.principal.delegation.status_on)
                          : t(($) => $.principal.delegation.status_off)}
                      </GovernanceStatusPill>
                      {isOn && delegation ? (
                        <span className="rounded-md bg-muted px-1.5 py-0.5 text-caption tabular-nums text-muted-foreground">
                          {t(($) => $.principal.delegation.min_confidence_value, {
                            percent: Math.round(delegation.min_confidence * 100),
                          })}
                        </span>
                      ) : null}
                    </div>
                    <div className="flex flex-wrap items-center gap-x-2 gap-y-0.5 text-caption text-muted-foreground">
                      <code className="rounded-sm bg-muted px-1.5 py-0.5 font-mono text-micro">{kind}</code>
                      <span className="tabular-nums">
                        {accuracy && accuracy.n > 0
                          ? t(($) => $.principal.delegation.accuracy, {
                              matched: accuracy.matched,
                              n: accuracy.n,
                              lower: Math.round(accuracy.lower * 100),
                            })
                          : t(($) => $.principal.delegation.accuracy_none)}
                      </span>
                    </div>
                    {!isOn && !eligible ? (
                      <p className="text-caption text-muted-foreground">
                        {t(($) => $.principal.delegation.not_eligible_reason)}
                      </p>
                    ) : null}
                  </div>
                  <div className="flex shrink-0 items-center gap-2">
                    {isOn ? (
                      <Button
                        type="button"
                        size="sm"
                        variant="ghost"
                        disabled={busyKind !== null}
                        aria-busy={isBusy || undefined}
                        aria-label={`${t(($) => $.principal.delegation.disable)} ${label}`}
                        onClick={() => handleDisable(kind)}
                      >
                        {isBusy && disable.isPending ? (
                          <Loader2 className="size-3.5 animate-spin motion-reduce:animate-none" />
                        ) : null}
                        {t(($) => $.principal.delegation.disable)}
                      </Button>
                    ) : (
                      <Button
                        type="button"
                        size="sm"
                        variant="outline"
                        disabled={!eligible || !validConfidence || busyKind !== null}
                        aria-busy={isBusy || undefined}
                        aria-label={`${t(($) => $.principal.delegation.enable)} ${label}`}
                        onClick={() => handleEnable(kind)}
                      >
                        {isBusy && enable.isPending ? (
                          <Loader2 className="size-3.5 animate-spin motion-reduce:animate-none" />
                        ) : null}
                        {t(($) => $.principal.delegation.enable)}
                      </Button>
                    )}
                  </div>
                </li>
              );
            })}

            {locked.map((kind) => {
              const label = decisionKindLabel(kind, t);
              return (
                <li
                  key={kind}
                  className="flex flex-col gap-3 bg-muted/20 px-4 py-3.5 sm:flex-row sm:items-center sm:justify-between sm:px-5"
                >
                  <div className="flex min-w-0 flex-1 flex-col gap-1">
                    <span className="flex items-center gap-1.5 text-body font-medium text-muted-foreground">
                      <Lock className="size-3.5 shrink-0 text-faint-foreground" aria-hidden="true" />
                      {label}
                    </span>
                    <div className="flex flex-wrap items-center gap-2 text-caption text-muted-foreground">
                      <code className="rounded-sm bg-muted px-1.5 py-0.5 font-mono text-micro">{kind}</code>
                      <span>{t(($) => $.principal.delegation.locked_reason)}</span>
                    </div>
                  </div>
                  <Button
                    type="button"
                    size="sm"
                    variant="outline"
                    disabled
                    aria-label={`${t(($) => $.principal.delegation.enable)} ${label}`}
                  >
                    <Lock className="size-3.5" aria-hidden="true" />
                    {t(($) => $.principal.delegation.locked)}
                  </Button>
                </li>
              );
            })}
          </ul>
        </GovernanceCard>
      )}
    </GovernanceSection>
  );
}

function uniqueKinds(kinds: string[]): string[] {
  const seen = new Set<string>();
  const out: string[] = [];
  for (const kind of kinds) {
    const trimmed = kind.trim();
    if (!trimmed || seen.has(trimmed)) continue;
    seen.add(trimmed);
    out.push(trimmed);
  }
  return out;
}
