"use client";

import { useMemo, useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { toast } from "sonner";
import {
  BUDGET_SCOPE_TYPES,
  budgetHoldsOptions,
  budgetPace,
  budgetPeriodsOptions,
  budgetsOptions,
  canGovern,
  useExtendBudget,
  useReleaseBudgetHolds,
  useUpdateBudget,
  type Budget,
  type BudgetHold,
  type BudgetScopeType,
  type BudgetState,
} from "@delegora/core/governance";
import { useWorkspaceId } from "@delegora/core/hooks";
import { useCurrentMember } from "@delegora/core/permissions";
import { Button } from "@delegora/ui/components/ui/button";
import { Input } from "@delegora/ui/components/ui/input";
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from "@delegora/ui/components/ui/table";
import {
  AlertTriangle,
  Building2,
  ChevronRight,
  Coins,
  History,
  Layers,
  Plus,
  Rocket,
  Users,
  type IconComponent,
} from "@delegora/ui/icons";
import { cn } from "@delegora/ui/lib/utils";
import { useT } from "../i18n";
import { GovernanceBudgetCreateDialog } from "./governance-budget-create-dialog";
import {
  GovernanceCard,
  GovernanceCountBadge,
  GovernanceReadOnlyBanner,
  GovernanceSection,
  GovernanceStatusPill,
  GovernanceTabBody,
  type GovernanceTone,
} from "./governance-layout";
import { GovernancePlaceholder } from "./governance-placeholder";

const SCOPE_ICON: Record<BudgetScopeType, IconComponent> = {
  company: Building2,
  floor: Layers,
  squad: Users,
  initiative: Rocket,
};

const STATE_TONE: Record<BudgetState, GovernanceTone> = {
  ok: "success",
  soft: "warning",
  hard: "destructive",
  unknown: "neutral",
};

const BAR_TONE: Record<BudgetState, string> = {
  ok: "bg-brand",
  soft: "bg-warning",
  hard: "bg-destructive",
  unknown: "bg-muted-foreground",
};

/** Dollars from millionths, with the currency's own grouping. */
export function formatBudgetUsd(micros: number): string {
  return new Intl.NumberFormat(undefined, { style: "currency", currency: "USD", maximumFractionDigits: 2 }).format(
    micros / 1_000_000,
  );
}

function formatDay(iso: string | null | undefined): string {
  if (!iso) return "";
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return "";
  return new Intl.DateTimeFormat(undefined, { month: "short", day: "numeric" }).format(d);
}

/**
 * The Budgets tab (spec 4.2): every budget grouped by scope, its spend against
 * the limit with the elapsed share of the period marked and the projected
 * overrun date, the runs held for it, and its history by period. Only an owner
 * or an admin changes a budget; a member reads the same figures.
 */
export function GovernanceBudgetsTab() {
  const { t } = useT("governance");
  const wsId = useWorkspaceId();
  const { role } = useCurrentMember(wsId);
  const editable = canGovern(role);
  const budgets = useQuery(budgetsOptions(wsId));
  const holds = useQuery(budgetHoldsOptions(wsId));
  const [openBudget, setOpenBudget] = useState<string | null>(null);
  const [creating, setCreating] = useState(false);

  const list = useMemo(() => budgets.data?.budgets ?? [], [budgets.data]);
  const grouped = useMemo(
    () => BUDGET_SCOPE_TYPES.map((scope) => ({ scope, items: list.filter((b) => b.scope_type === scope) })),
    [list],
  );
  const holdsByBudget = useMemo(() => {
    const map = new Map<string, BudgetHold[]>();
    for (const h of holds.data ?? []) {
      map.set(h.budget_id, [...(map.get(h.budget_id) ?? []), h]);
    }
    return map;
  }, [holds.data]);

  const createButton = editable ? (
    <Button type="button" size="sm" onClick={() => setCreating(true)}>
      <Plus aria-hidden="true" />
      {t(($) => $.budgets.create.button)}
    </Button>
  ) : null;

  if (budgets.isSuccess && list.length === 0) {
    return (
      <GovernanceTabBody>
        {!editable ? <GovernanceReadOnlyBanner>{t(($) => $.budgets.read_only)}</GovernanceReadOnlyBanner> : null}
        <GovernancePlaceholder icon={Coins} action={createButton} />
        {editable ? <GovernanceBudgetCreateDialog open={creating} onOpenChange={setCreating} /> : null}
      </GovernanceTabBody>
    );
  }

  return (
    <GovernanceTabBody>
      {editable ? (
        <div className="flex flex-wrap items-center justify-end gap-2">
          {createButton}
          <GovernanceBudgetCreateDialog open={creating} onOpenChange={setCreating} />
        </div>
      ) : (
        <GovernanceReadOnlyBanner>{t(($) => $.budgets.read_only)}</GovernanceReadOnlyBanner>
      )}

      {grouped.map(({ scope, items }) =>
        items.length === 0 ? null : (
          <GovernanceSection
            key={scope}
            icon={SCOPE_ICON[scope]}
            title={t(($) => $.budgets.scope[scope])}
            badge={<GovernanceCountBadge count={items.length} />}
          >
            <ul className="flex flex-col gap-3">
              {items.map((b) => (
                <BudgetRow
                  key={b.id}
                  budget={b}
                  scope={scope}
                  wsId={wsId}
                  editable={editable}
                  open={openBudget === b.id}
                  onToggleHistory={() => setOpenBudget(openBudget === b.id ? null : b.id)}
                  holdCount={holdsByBudget.get(b.id)?.length ?? 0}
                />
              ))}
            </ul>
          </GovernanceSection>
        ),
      )}

      <HoldsSection wsId={wsId} editable={editable} holds={holds.data ?? []} budgets={list} />
    </GovernanceTabBody>
  );
}

function BudgetRow({
  budget,
  scope,
  wsId,
  editable,
  open,
  onToggleHistory,
  holdCount,
}: {
  budget: Budget;
  scope: BudgetScopeType;
  wsId: string;
  editable: boolean;
  open: boolean;
  onToggleHistory: () => void;
  holdCount: number;
}) {
  const { t } = useT("governance");
  const pace = budgetPace(budget, new Date());
  const limit = budget.limit_micros;
  const width = Math.min(100, Math.round(pace.used * 100));
  const elapsedAt = Math.round(pace.elapsed * 100);
  const update = useUpdateBudget(wsId);
  const [amount, setAmount] = useState("");
  const scopeLabel = budget.scope_id
    ? `${t(($) => $.budgets.scope[scope])} ${budget.scope_id.slice(0, 8)}`
    : t(($) => $.budgets.scope.company);

  const save = () => {
    const dollars = Number(amount);
    if (!Number.isFinite(dollars) || dollars < 0) return;
    update.mutate(
      { id: budget.id, patch: { amount_micros: Math.round(dollars * 1_000_000) } },
      {
        onSuccess: () => setAmount(""),
        onError: () => toast.error(t(($) => $.budgets.save_failed)),
      },
    );
  };

  return (
    <li>
      <GovernanceCard className="overflow-hidden">
        <div className="flex flex-col gap-3.5 p-4 sm:p-5">
          <div className="flex flex-wrap items-start justify-between gap-2.5">
            <div className="flex min-w-0 flex-wrap items-center gap-2">
              <span className="text-body font-semibold text-foreground">{scopeLabel}</span>
              <span className="rounded-md bg-muted px-2 py-0.5 text-caption text-muted-foreground">
                {t(($) => $.budgets.period[budget.period])}
              </span>
              <span className="text-caption text-muted-foreground">{t(($) => $.budgets.mode[budget.mode])}</span>
            </div>
            <GovernanceStatusPill tone={STATE_TONE[budget.state]} dot data-testid="budget-state">
              {t(($) => $.budgets.state[budget.state])}
            </GovernanceStatusPill>
          </div>

          <div className="flex flex-col gap-2">
            <div className="flex flex-wrap items-baseline justify-between gap-2">
              <p className="text-body font-medium tabular-nums text-foreground">
                {t(($) => $.budgets.spent, { spent: formatBudgetUsd(budget.spent_micros), limit: formatBudgetUsd(limit) })}
              </p>
              <span className="text-caption tabular-nums text-muted-foreground">
                {t(($) => $.budgets.elapsed, { percent: elapsedAt })}
              </span>
            </div>

            <div
              className="relative h-2.5 w-full overflow-hidden rounded-full bg-muted"
              role="progressbar"
              aria-label={t(($) => $.budgets.spent_label)}
              aria-valuemin={0}
              aria-valuemax={100}
              aria-valuenow={Math.min(100, width)}
            >
              <div
                className={cn("h-full transition-[width] duration-200 ease-[cubic-bezier(0.23,1,0.32,1)] motion-reduce:transition-none", BAR_TONE[budget.state])}
                style={{ width: `${width}%` }}
              />
              <div
                className="absolute top-0 h-full w-0.5 bg-foreground/70"
                style={{ left: `${elapsedAt}%` }}
                data-testid="budget-elapsed"
              />
            </div>

            <p className="text-caption text-muted-foreground">
              {pace.overrunAt
                ? t(($) => $.budgets.overrun, { date: formatDay(pace.overrunAt.toISOString()) })
                : t(($) => $.budgets.no_overrun)}
              {holdCount > 0 ? ` · ${t(($) => $.budgets.holds_count, { count: holdCount })}` : ""}
            </p>
          </div>
        </div>

        <div className="flex flex-wrap items-center justify-between gap-3 border-t border-surface-border bg-muted/25 px-4 py-3 sm:px-5">
          <Button
            type="button"
            size="sm"
            variant="ghost"
            aria-expanded={open}
            onClick={onToggleHistory}
          >
            <History aria-hidden="true" />
            {t(($) => $.budgets.history)}
            <ChevronRight
              aria-hidden="true"
              className={cn(
                "size-3.5 text-muted-foreground transition-transform duration-200 ease-[cubic-bezier(0.23,1,0.32,1)] motion-reduce:transition-none",
                open && "rotate-90",
              )}
            />
          </Button>

          {editable ? (
            <div className="flex flex-wrap items-center gap-2">
              <Input
                aria-label={t(($) => $.budgets.amount_label)}
                className="h-8 w-36 bg-surface"
                inputMode="decimal"
                placeholder={t(($) => $.budgets.amount_placeholder)}
                value={amount}
                onChange={(e) => setAmount(e.target.value)}
              />
              <Button
                type="button"
                size="sm"
                variant="outline"
                disabled={!amount || update.isPending}
                aria-busy={update.isPending || undefined}
                onClick={save}
              >
                {t(($) => $.budgets.set_amount)}
              </Button>
            </div>
          ) : null}
        </div>

        {open ? (
          <div className="border-t border-surface-border px-4 py-3.5 sm:px-5">
            <BudgetHistory wsId={wsId} budget={budget} />
          </div>
        ) : null}
      </GovernanceCard>
    </li>
  );
}

function BudgetHistory({ wsId, budget }: { wsId: string; budget: Budget }) {
  const { t } = useT("governance");
  const periods = useQuery(budgetPeriodsOptions(wsId, budget.id));
  const rows = periods.data ?? [];
  if (periods.isSuccess && rows.length === 0) {
    return <p className="py-1 text-caption text-muted-foreground">{t(($) => $.budgets.history_empty)}</p>;
  }
  return (
    <div className="overflow-hidden rounded-lg border border-surface-border">
      <Table className="text-caption" aria-label={t(($) => $.budgets.history)}>
        <TableHeader className="bg-muted/35">
          <TableRow className="hover:bg-transparent">
            <TableHead className="h-9 px-3 text-caption font-medium text-muted-foreground">
              {t(($) => $.budgets.columns.period)}
            </TableHead>
            <TableHead className="h-9 px-3 text-caption font-medium text-muted-foreground">
              {t(($) => $.budgets.columns.spent)}
            </TableHead>
            <TableHead className="h-9 px-3 text-caption font-medium text-muted-foreground">
              {t(($) => $.budgets.columns.extended)}
            </TableHead>
            <TableHead className="h-9 px-3 text-caption font-medium text-muted-foreground">
              {t(($) => $.budgets.columns.runs)}
            </TableHead>
            <TableHead className="h-9 px-3 text-caption font-medium text-muted-foreground">
              {t(($) => $.budgets.columns.state)}
            </TableHead>
          </TableRow>
        </TableHeader>
        <TableBody>
          {rows.map((p) => (
            <TableRow key={p.period_start}>
              <TableCell className="px-3 py-2 tabular-nums text-foreground">
                {formatDay(p.period_start)} – {formatDay(p.period_end)}
              </TableCell>
              <TableCell className="px-3 py-2 font-medium tabular-nums text-foreground">
                {formatBudgetUsd(p.spent_micros)}
              </TableCell>
              <TableCell className="px-3 py-2 tabular-nums text-muted-foreground">
                {formatBudgetUsd(p.extended_micros)}
              </TableCell>
              <TableCell className="px-3 py-2 tabular-nums text-muted-foreground">{p.runs}</TableCell>
              <TableCell className="px-3 py-2">
                <GovernanceStatusPill tone={STATE_TONE[p.state]} dot>
                  {t(($) => $.budgets.state[p.state])}
                </GovernanceStatusPill>
              </TableCell>
            </TableRow>
          ))}
        </TableBody>
      </Table>
    </div>
  );
}

function HoldsSection({
  wsId,
  editable,
  holds,
  budgets,
}: {
  wsId: string;
  editable: boolean;
  holds: BudgetHold[];
  budgets: Budget[];
}) {
  const { t } = useT("governance");
  const release = useReleaseBudgetHolds(wsId);
  const extend = useExtendBudget(wsId);
  const [amounts, setAmounts] = useState<Record<string, string>>({});

  const byBudget = new Map<string, BudgetHold[]>();
  for (const h of holds) byBudget.set(h.budget_id, [...(byBudget.get(h.budget_id) ?? []), h]);

  if (byBudget.size === 0) {
    return (
      <GovernanceSection title={t(($) => $.budgets.holds_title)}>
        <GovernanceCard tone="muted" className="px-4 py-3.5">
          <p className="text-label text-muted-foreground">{t(($) => $.budgets.holds_empty)}</p>
        </GovernanceCard>
      </GovernanceSection>
    );
  }

  return (
    <GovernanceSection
      icon={AlertTriangle}
      title={t(($) => $.budgets.holds_title)}
      description={t(($) => $.budgets.release_hint)}
      badge={<GovernanceCountBadge count={holds.length} />}
    >
      <GovernanceCard className="overflow-hidden border-warning/40">
        <ul className="flex flex-col divide-y divide-surface-border">
          {[...byBudget.entries()].map(([budgetId, items]) => {
            const budget = budgets.find((b) => b.id === budgetId);
            const amount = amounts[budgetId] ?? "";
            return (
              <li
                key={budgetId}
                className="flex flex-wrap items-center justify-between gap-3 px-4 py-3.5 sm:px-5"
              >
                <div className="flex min-w-0 flex-wrap items-center gap-2">
                  <GovernanceStatusPill tone="warning" dot>
                    <span>{t(($) => $.budgets.holds_count, { count: items.length })}</span>
                  </GovernanceStatusPill>
                  {budget ? (
                    <span className="text-label font-medium text-foreground">
                      {t(($) => $.budgets.scope[budget.scope_type])}
                    </span>
                  ) : null}
                </div>

                {editable ? (
                  <div className="flex flex-wrap items-center gap-2">
                    <Button
                      type="button"
                      size="sm"
                      variant="outline"
                      disabled={release.isPending}
                      aria-busy={release.isPending || undefined}
                      onClick={() =>
                        release.mutate(
                          { id: budgetId },
                          {
                            onSuccess: (res) =>
                              toast.success(t(($) => $.budgets.released, { count: res?.released ?? 0 })),
                            onError: () => toast.error(t(($) => $.budgets.save_failed)),
                          },
                        )
                      }
                    >
                      {t(($) => $.budgets.release)}
                    </Button>
                    <Input
                      aria-label={t(($) => $.budgets.extend_amount)}
                      className="h-8 w-36"
                      inputMode="decimal"
                      placeholder={t(($) => $.budgets.amount_placeholder)}
                      value={amount}
                      onChange={(e) => setAmounts({ ...amounts, [budgetId]: e.target.value })}
                    />
                    <Button
                      type="button"
                      size="sm"
                      variant="default"
                      disabled={!amount || extend.isPending}
                      aria-busy={extend.isPending || undefined}
                      onClick={() => {
                        const dollars = Number(amount);
                        if (!Number.isFinite(dollars) || dollars <= 0) return;
                        extend.mutate(
                          { id: budgetId, amount_micros: Math.round(dollars * 1_000_000) },
                          {
                            onSuccess: () => {
                              setAmounts({ ...amounts, [budgetId]: "" });
                              toast.success(t(($) => $.budgets.extended));
                            },
                            onError: () => toast.error(t(($) => $.budgets.save_failed)),
                          },
                        );
                      }}
                    >
                      {t(($) => $.budgets.extend)}
                    </Button>
                  </div>
                ) : null}
              </li>
            );
          })}
        </ul>
      </GovernanceCard>
    </GovernanceSection>
  );
}
