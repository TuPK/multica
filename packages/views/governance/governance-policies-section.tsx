"use client";

import { useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { toast } from "sonner";
import {
  POLICY_KINDS,
  approvalPoliciesOptions,
  policyAutoApprovalsOptions,
  useCreateApprovalPolicy,
  useRevokeApprovalPolicy,
  type ApprovalPolicy,
  type CreateApprovalPolicyRequest,
  type PolicyKind,
} from "@delegora/core/governance";
import type { Squad } from "@delegora/core/types";
import { Button } from "@delegora/ui/components/ui/button";
import { Checkbox } from "@delegora/ui/components/ui/checkbox";
import { Input } from "@delegora/ui/components/ui/input";
import { Label } from "@delegora/ui/components/ui/label";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@delegora/ui/components/ui/select";
import { AlertTriangle, ChevronRight, History, ShieldCheck } from "@delegora/ui/icons";
import { cn } from "@delegora/ui/lib/utils";
import { useT } from "../i18n";
import {
  GovernanceCard,
  GovernanceCountBadge,
  GovernanceSection,
  GovernanceStatusPill,
} from "./governance-layout";

/** The most a policy may approve in one week (spec 4.4). */
const MAX_PER_WEEK_LIMIT = 50;
const DEFAULT_MAX_PER_WEEK = 3;

/**
 * Standing approvals (spec 4.4): the Policies list with each policy's weekly
 * count, its revoke action and its auto-approval history. Owners and admins create
 * and revoke; everyone reads.
 */
export function GovernancePoliciesSection({
  wsId,
  editable,
  squads,
}: {
  wsId: string;
  editable: boolean;
  squads: Squad[];
}) {
  const { t } = useT("governance");
  const { data: policies = [], isPending, isError } = useQuery(approvalPoliciesOptions(wsId));

  const listBlock = isError ? (
    <GovernanceCard className="px-4 py-3.5">
      <p role="alert" className="text-body text-destructive">
        {t(($) => $.autonomy.policies_load_failed)}
      </p>
    </GovernanceCard>
  ) : isPending ? null : policies.length === 0 ? (
    <GovernanceCard tone="muted" className="px-4 py-5">
      <p className="text-label text-muted-foreground">{t(($) => $.autonomy.policies_empty)}</p>
    </GovernanceCard>
  ) : (
    <GovernanceCard className="overflow-hidden">
      <ul className="flex flex-col divide-y divide-surface-border">
        {policies.map((policy) => (
          <PolicyRow key={policy.id} wsId={wsId} policy={policy} editable={editable} />
        ))}
      </ul>
    </GovernanceCard>
  );

  return (
    <GovernanceSection
      icon={ShieldCheck}
      ariaLabel={t(($) => $.autonomy.policies_heading)}
      title={t(($) => $.autonomy.policies_heading)}
      description={t(($) => $.autonomy.policies_note)}
      badge={<GovernanceCountBadge count={policies.length} />}
    >
      {editable ? (
        <div className="grid grid-cols-1 items-start gap-6 lg:grid-cols-[minmax(0,1.25fr)_minmax(20rem,0.9fr)]">
          <div className="min-w-0">{listBlock}</div>
          <div className="min-w-0">
            <CreatePolicyForm wsId={wsId} squads={squads} />
          </div>
        </div>
      ) : (
        listBlock
      )}
    </GovernanceSection>
  );
}

function PolicyRow({ wsId, policy, editable }: { wsId: string; policy: ApprovalPolicy; editable: boolean }) {
  const { t } = useT("governance");
  const [showHistory, setShowHistory] = useState(false);
  const revoke = useRevokeApprovalPolicy(wsId);
  const squadCount = policy.match.squad_ids?.length ?? 0;
  const kindLabel = (POLICY_KINDS as readonly string[]).includes(policy.kind)
    ? t(($) => $.autonomy.policy_kind[policy.kind as PolicyKind])
    : policy.kind;

  return (
    <li className="flex flex-col gap-3 p-4 sm:p-5">
      <div className="flex flex-wrap items-start justify-between gap-2.5">
        <div className="flex min-w-0 flex-1 flex-col gap-1.5">
          <div className="flex min-w-0 flex-wrap items-center gap-2">
            <span className="min-w-0 break-words text-body font-semibold text-foreground">{policy.name}</span>
            <GovernanceStatusPill tone="neutral">{kindLabel}</GovernanceStatusPill>
            <GovernanceStatusPill tone={policy.active ? "success" : "neutral"} dot>
              {policy.active ? t(($) => $.autonomy.policy_active) : t(($) => $.autonomy.policy_revoked)}
            </GovernanceStatusPill>
          </div>
          {policy.flagged ? (
            <div className="inline-flex w-fit items-center gap-1.5 rounded-md border border-destructive/30 bg-destructive/10 px-2 py-0.5 text-caption text-destructive">
              <AlertTriangle aria-hidden="true" className="size-3.5 shrink-0" />
              <span>{t(($) => $.autonomy.policy_flagged)}</span>
            </div>
          ) : null}
          <p className="text-caption tabular-nums text-muted-foreground">
            {squadCount > 0
              ? t(($) => $.autonomy.policy_scope_squads, { count: squadCount })
              : t(($) => $.autonomy.policy_scope_any)}
            {" · "}
            {t(($) => $.autonomy.policy_week, { count: policy.week_approvals, max: policy.max_per_week })}
            {policy.valid_until ? ` · ${t(($) => $.autonomy.policy_until, { date: policy.valid_until })}` : ""}
          </p>
        </div>

        <div className="flex shrink-0 flex-wrap items-center gap-2">
          <Button
            type="button"
            variant="ghost"
            size="sm"
            aria-expanded={showHistory}
            onClick={() => setShowHistory((v) => !v)}
          >
            <History aria-hidden="true" />
            {showHistory ? t(($) => $.autonomy.policy_history_hide) : t(($) => $.autonomy.policy_history)}
            <ChevronRight
              aria-hidden="true"
              className={cn(
                "size-3.5 text-muted-foreground transition-transform duration-200 ease-[cubic-bezier(0.23,1,0.32,1)] motion-reduce:transition-none",
                showHistory && "rotate-90",
              )}
            />
          </Button>
          {editable && policy.active ? (
            <Button
              type="button"
              variant="outline"
              size="sm"
              className="border-destructive/30 text-destructive hover:bg-destructive/10 hover:text-destructive"
              disabled={revoke.isPending}
              aria-busy={revoke.isPending || undefined}
              onClick={() =>
                revoke.mutate(policy.id, {
                  onSuccess: () => toast.success(t(($) => $.autonomy.policy_revoked_toast)),
                  onError: () => toast.error(t(($) => $.autonomy.policy_revoke_failed)),
                })
              }
            >
              {t(($) => $.autonomy.policy_revoke)}
            </Button>
          ) : null}
        </div>
      </div>

      {showHistory ? (
        <div className="rounded-lg border border-surface-border bg-muted/25 p-3">
          <PolicyHistory wsId={wsId} policyId={policy.id} />
        </div>
      ) : null}
    </li>
  );
}

/** A policy's recent auto-approvals, with the reversals a review recorded. */
function PolicyHistory({ wsId, policyId }: { wsId: string; policyId: string }) {
  const { t } = useT("governance");
  const { data, isPending, isError } = useQuery(policyAutoApprovalsOptions(wsId, policyId));
  if (isPending) return null;
  if (isError) return <p className="text-caption text-destructive">{t(($) => $.autonomy.history_load_failed)}</p>;
  const entries = data?.auto_approvals ?? [];
  if (entries.length === 0) {
    return <p className="text-caption text-muted-foreground">{t(($) => $.autonomy.history_empty)}</p>;
  }
  return (
    <ul className="flex flex-col divide-y divide-surface-border">
      {entries.map((entry) => (
        <li key={entry.proposal_id} className="flex flex-col gap-1 py-2 first:pt-0 last:pb-0 text-caption">
          <div className="flex flex-wrap items-baseline justify-between gap-2">
            <span className="min-w-0 break-words text-label font-medium text-foreground">
              {entry.identifier ? `${entry.identifier} ` : ""}
              {entry.title}
            </span>
            <span className="shrink-0 tabular-nums text-muted-foreground">
              {new Date(entry.decided_at).toLocaleDateString()}
            </span>
          </div>
          {entry.flagged ? (
            <span className="text-destructive">
              {t(($) => $.autonomy.history_reversed, { note: entry.reversal_note || "" })}
            </span>
          ) : null}
        </li>
      ))}
    </ul>
  );
}

/** The form that creates a policy. Empty squads means any squad at the right level. */
function CreatePolicyForm({ wsId, squads }: { wsId: string; squads: Squad[] }) {
  const { t } = useT("governance");
  const create = useCreateApprovalPolicy(wsId);
  const [name, setName] = useState("");
  const [kind, setKind] = useState<PolicyKind>("decision");
  const [picked, setPicked] = useState<string[]>([]);
  const [maxPerWeek, setMaxPerWeek] = useState(String(DEFAULT_MAX_PER_WEEK));
  const [maxCost, setMaxCost] = useState("");

  const trimmed = name.trim();
  const weekly = Number(maxPerWeek);
  const weeklyValid = Number.isInteger(weekly) && weekly >= 1 && weekly <= MAX_PER_WEEK_LIMIT;
  const costValid = maxCost === "" || (Number.isInteger(Number(maxCost)) && Number(maxCost) >= 0);
  const canSubmit = trimmed !== "" && weeklyValid && costValid && !create.isPending;

  return (
    <GovernanceCard className="overflow-hidden">
      <form
        aria-label={t(($) => $.autonomy.create_heading)}
        onSubmit={(event) => {
          event.preventDefault();
          if (!canSubmit) return;
          const body: CreateApprovalPolicyRequest = {
            name: trimmed,
            kind,
            match: {
              squad_ids: picked,
              ...(maxCost !== "" ? { max_cost_micros: Number(maxCost) } : {}),
            },
            max_per_week: weekly,
          };
          create.mutate(body, {
            onSuccess: () => {
              toast.success(t(($) => $.autonomy.create_done));
              setName("");
              setPicked([]);
              setMaxCost("");
              setMaxPerWeek(String(DEFAULT_MAX_PER_WEEK));
            },
            onError: () => toast.error(t(($) => $.autonomy.create_failed)),
          });
        }}
      >
        <div className="border-b border-surface-border bg-muted/30 px-4 py-3 sm:px-5">
          <h3 className="text-body font-semibold text-foreground">{t(($) => $.autonomy.create_heading)}</h3>
        </div>

        <div className="flex flex-col gap-4 p-4 sm:p-5">
          <div className="grid grid-cols-1 gap-3 sm:grid-cols-[minmax(0,1fr)_10rem]">
            <div className="flex min-w-0 flex-col gap-1.5">
              <Label htmlFor="policy-name" className="text-caption font-medium text-foreground">
                {t(($) => $.autonomy.create_name)}
              </Label>
              <Input id="policy-name" value={name} maxLength={100} onChange={(event) => setName(event.target.value)} />
            </div>
            <div className="flex flex-col gap-1.5">
              <Label className="text-caption font-medium text-foreground">{t(($) => $.autonomy.create_kind)}</Label>
              <Select
                items={POLICY_KINDS.map((value) => ({ value, label: t(($) => $.autonomy.policy_kind[value]) }))}
                value={kind}
                onValueChange={(value) => {
                  if (value) setKind(value as PolicyKind);
                }}
              >
                <SelectTrigger aria-label={t(($) => $.autonomy.create_kind)} className="w-full">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  {POLICY_KINDS.map((value) => (
                    <SelectItem key={value} value={value}>
                      {t(($) => $.autonomy.policy_kind[value])}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
            </div>
          </div>

          <fieldset className="flex flex-col gap-2">
            <legend className="text-caption font-medium text-foreground">{t(($) => $.autonomy.create_squads)}</legend>
            <p className="text-caption text-muted-foreground">{t(($) => $.autonomy.create_squads_hint)}</p>
            {squads.length > 0 ? (
              <div className="grid grid-cols-1 gap-2 sm:grid-cols-2 lg:grid-cols-1">
                {squads.map((squad) => {
                  const checked = picked.includes(squad.id);
                  return (
                    <label
                      key={squad.id}
                      className={cn(
                        "flex cursor-pointer items-center gap-2 rounded-lg border px-3 py-2 text-label transition-colors motion-reduce:transition-none",
                        checked
                          ? "border-brand/40 bg-surface-selected text-surface-selected-foreground hover:bg-surface-selected"
                          : "border-surface-border bg-background hover:bg-surface-hover",
                      )}
                    >
                      <Checkbox
                        checked={checked}
                        onCheckedChange={(next) =>
                          setPicked((current) =>
                            next ? [...current, squad.id] : current.filter((id) => id !== squad.id),
                          )
                        }
                      />
                      <span className="min-w-0 break-words leading-snug">{squad.name}</span>
                    </label>
                  );
                })}
              </div>
            ) : null}
          </fieldset>

          <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
            <div className="flex flex-col gap-1.5">
              <Label htmlFor="policy-max-week" className="text-caption font-medium text-foreground">
                {t(($) => $.autonomy.create_max_per_week)}
              </Label>
              <Input
                id="policy-max-week"
                type="number"
                min={1}
                max={MAX_PER_WEEK_LIMIT}
                value={maxPerWeek}
                onChange={(event) => setMaxPerWeek(event.target.value)}
              />
            </div>
            <div className="flex flex-col gap-1.5">
              <Label htmlFor="policy-max-cost" className="text-caption font-medium text-foreground">
                {t(($) => $.autonomy.create_max_cost)}
              </Label>
              <Input
                id="policy-max-cost"
                type="number"
                min={0}
                value={maxCost}
                onChange={(event) => setMaxCost(event.target.value)}
              />
            </div>
          </div>
        </div>

        <div className="flex justify-end border-t border-surface-border bg-muted/25 px-4 py-3 sm:px-5">
          <Button type="submit" size="sm" disabled={!canSubmit} aria-busy={create.isPending || undefined}>
            {t(($) => $.autonomy.create_submit)}
          </Button>
        </div>
      </form>
    </GovernanceCard>
  );
}
