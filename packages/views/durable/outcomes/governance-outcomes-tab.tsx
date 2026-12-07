"use client";

import { useEffect, useMemo, useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { Bar, BarChart, CartesianGrid, XAxis, YAxis } from "recharts";
import {
  OUTCOME_VERDICTS,
  useOutcomeSummary,
  useOutcomesInfinite,
  type Outcome,
  type OutcomeSummaryGroup,
  type OutcomeVerdict,
} from "@delegora/core/durable/outcomes";
import { useWorkspaceId } from "@delegora/core/hooks";
import { agentListOptions, squadListOptions } from "@delegora/core/workspace/queries";
import {
  ChartContainer,
  ChartTooltip,
  ChartTooltipContent,
  type ChartConfig,
} from "@delegora/ui/components/ui/chart";
import { Button } from "@delegora/ui/components/ui/button";
import { Progress } from "@delegora/ui/components/ui/progress";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@delegora/ui/components/ui/select";
import { AlertCircle, BarChart3, CheckCircle2, Loader2 } from "@delegora/ui/icons";
import {
  GovernanceCard,
  GovernanceTabBody,
} from "../../governance/governance-layout";
import { GovernancePlaceholder } from "../../governance/governance-placeholder";
import { useT } from "../../i18n";
import { VerdictChip } from "./verdict-chip";

const PAGE_SIZE = 100;
const ALL = "all";
// The chart covers this many weeks, the current one included.
const CHART_WEEKS = 8;

type SelectItemValue = { value: string; label: string };

/**
 * Governance → Outcomes (durable spec 2.9): every settled and pending outcome, filtered by agent,
 * squad and verdict, with the verified coverage of the last week above the list.
 */
export function GovernanceOutcomesTab() {
  const { t } = useT("durable");
  const { t: tGov } = useT("governance");
  const wsId = useWorkspaceId();
  const [agentId, setAgentId] = useState(ALL);
  const [squadId, setSquadId] = useState(ALL);
  const [verdict, setVerdict] = useState(ALL);

  const agents = useQuery(agentListOptions(wsId));
  const squads = useQuery(squadListOptions(wsId));
  const outcomes = useOutcomesInfinite(wsId, {
    agent_id: agentId === ALL ? undefined : agentId,
    squad_id: squadId === ALL ? undefined : squadId,
    verdict: verdict === ALL ? undefined : (verdict as OutcomeVerdict),
    limit: PAGE_SIZE,
  });
  const summary = useOutcomeSummary(wsId);
  // The chart reads its own window, unfiltered by the table. The window is fixed when the tab mounts.
  const [chartFrom] = useState(() => weekStart(new Date(), -(CHART_WEEKS - 1)));
  const recent = useOutcomesInfinite(wsId, { since: chartFrom.toISOString(), limit: PAGE_SIZE });
  useEffect(() => {
    if (recent.hasNextPage && !recent.isFetching && !recent.isError) void recent.fetchNextPage();
  }, [recent.hasNextPage, recent.isFetching, recent.isError, recent.fetchNextPage]);
  const weeks = weeklyPassRates(recent.data?.pages.flatMap((page) => page.outcomes) ?? [], chartFrom, CHART_WEEKS);
  const chartConfig = {
    rate: { label: t(($) => $.outcomes.tab.weekly_title), color: "var(--chart-1)" },
  } satisfies ChartConfig;

  const agentNames = useMemo(
    () => new Map((agents.data ?? []).map((agent) => [agent.id, agent.name])),
    [agents.data],
  );
  const rows = outcomes.data?.pages.flatMap((page) => page.outcomes) ?? [];
  const percent = verifiedCoverage(summary.data?.groups ?? []);

  const agentItems: SelectItemValue[] = [
    { value: ALL, label: t(($) => $.outcomes.tab.all) },
    ...(agents.data ?? []).map((agent) => ({ value: agent.id, label: agent.name })),
  ];
  const squadItems: SelectItemValue[] = [
    { value: ALL, label: t(($) => $.outcomes.tab.all) },
    ...(squads.data ?? []).map((squad) => ({ value: squad.id, label: squad.name })),
  ];
  const verdictItems: SelectItemValue[] = [
    { value: ALL, label: t(($) => $.outcomes.tab.all) },
    ...OUTCOME_VERDICTS.map((value) => ({ value, label: t(($) => $.outcomes.verdict[value]) })),
  ];

  return (
    <GovernanceTabBody>
      <div className="grid grid-cols-1 gap-6 lg:grid-cols-[minmax(0,2fr)_minmax(17rem,1fr)]">
        <section aria-label={t(($) => $.outcomes.tab.weekly_title)} className="flex min-w-0 flex-col">
          <GovernanceCard className="flex h-full flex-col gap-4 p-5">
            <div className="flex flex-col gap-1">
              <div className="flex items-center gap-2">
                <BarChart3 aria-hidden="true" className="size-4 shrink-0 text-muted-foreground" />
                <h2 className="text-title-sm font-semibold text-foreground">
                  {t(($) => $.outcomes.tab.weekly_title)}
                </h2>
              </div>
              <p className="text-caption leading-relaxed text-muted-foreground">
                {t(($) => $.outcomes.tab.weekly_hint)}
              </p>
            </div>
            <ChartContainer config={chartConfig} className="h-52 w-full aspect-auto">
              <BarChart
                data={weeks.map((week) => ({ label: weekLabel(week.start), rate: week.rate }))}
                margin={{ left: 0, right: 0, top: 8, bottom: 0 }}
              >
                <CartesianGrid vertical={false} />
                <XAxis dataKey="label" tickLine={false} axisLine={false} tickMargin={8} interval="preserveStartEnd" />
                <YAxis hide domain={[0, 100]} />
                <ChartTooltip content={<ChartTooltipContent />} />
                <Bar dataKey="rate" fill="var(--color-rate)" radius={4} />
              </BarChart>
            </ChartContainer>
            {/* The same numbers as text, for a screen reader and for anyone who needs the exact values. */}
            <ul className="sr-only">
              {weeks.map((week) => (
                <li key={week.start.getTime()}>
                  {week.rate === null
                    ? t(($) => $.outcomes.tab.weekly_none, { week: weekLabel(week.start) })
                    : t(($) => $.outcomes.tab.weekly_row, {
                        week: weekLabel(week.start),
                        rate: week.rate,
                        pass: week.pass,
                        verified: week.verified,
                      })}
                </li>
              ))}
            </ul>
          </GovernanceCard>
        </section>

        <section aria-label={t(($) => $.outcomes.tab.coverage)} className="flex min-w-0 flex-col">
          <GovernanceCard className="flex h-full flex-col justify-between gap-4 p-5">
            <div className="flex items-center gap-2">
              <CheckCircle2 aria-hidden="true" className="size-4 shrink-0 text-muted-foreground" />
              <h2 className="text-title-sm font-semibold text-foreground">
                {t(($) => $.outcomes.tab.coverage)}
              </h2>
            </div>

            <div className="flex flex-col gap-3">
              <p className="text-display font-semibold tabular-nums tracking-tight text-foreground">
                {percent === null ? "—" : `${percent}%`}
              </p>
              {percent !== null ? <Progress value={percent} className="w-full" /> : null}
            </div>

            <p className="text-caption leading-relaxed text-muted-foreground">
              {t(($) => $.outcomes.tab.coverage_hint)}
            </p>
          </GovernanceCard>
        </section>
      </div>

      <section aria-label={tGov(($) => $.tabs.outcomes)} className="flex flex-col gap-4">
        <GovernanceCard className="p-4">
          <div className="flex flex-wrap items-end gap-3">
            <FilterSelect label={t(($) => $.outcomes.tab.agent)} value={agentId} items={agentItems} onChange={setAgentId} />
            <FilterSelect label={t(($) => $.outcomes.tab.squad)} value={squadId} items={squadItems} onChange={setSquadId} />
            <FilterSelect label={t(($) => $.outcomes.tab.verdict)} value={verdict} items={verdictItems} onChange={setVerdict} />
          </div>
        </GovernanceCard>

        {outcomes.isError ? (
          <GovernanceCard className="flex items-center gap-2.5 px-4 py-3.5 text-caption text-destructive">
            <AlertCircle aria-hidden="true" className="size-4 shrink-0" />
            <p role="alert">{t(($) => $.outcomes.tab.load_failed)}</p>
          </GovernanceCard>
        ) : null}

        {!outcomes.isPending && !outcomes.isError && rows.length === 0 ? (
          <GovernancePlaceholder icon={CheckCircle2} title={t(($) => $.outcomes.tab.empty)} />
        ) : null}

        {rows.length > 0 ? (
          <GovernanceCard className="overflow-hidden">
            <ul className="flex flex-col divide-y divide-surface-border">
              {rows.map((outcome) => (
                <li
                  key={outcome.id}
                  className="flex flex-wrap items-center justify-between gap-3 px-4 py-3.5 transition-colors hover:bg-surface-hover/50 motion-reduce:transition-none sm:px-5"
                >
                  <div className="flex min-w-0 flex-1 flex-col gap-0.5">
                    <span className="break-words text-body font-medium text-foreground">{outcome.work_class}</span>
                    {outcome.agent_id && agentNames.get(outcome.agent_id) ? (
                      <span className="truncate text-caption text-muted-foreground">
                        {agentNames.get(outcome.agent_id)}
                      </span>
                    ) : null}
                  </div>
                  <div className="flex shrink-0 items-center gap-3">
                    <VerdictChip verdict={outcome.verdict} />
                    <span className="text-caption tabular-nums text-muted-foreground">
                      {new Date(outcome.created_at).toLocaleDateString()}
                    </span>
                  </div>
                </li>
              ))}
            </ul>
          </GovernanceCard>
        ) : null}

        {outcomes.hasNextPage ? (
          <div className="flex justify-center">
            <Button
              type="button"
              variant="outline"
              size="sm"
              disabled={outcomes.isFetching}
              aria-busy={outcomes.isFetching || undefined}
              onClick={() => void outcomes.fetchNextPage()}
            >
              {outcomes.isFetching ? <Loader2 className="animate-spin motion-reduce:animate-none" /> : null}
              {tGov(($) => $.log.load_more)}
            </Button>
          </div>
        ) : null}
      </section>
    </GovernanceTabBody>
  );
}

function FilterSelect({
  label,
  value,
  items,
  onChange,
}: {
  label: string;
  value: string;
  items: SelectItemValue[];
  onChange: (value: string) => void;
}) {
  return (
    <div className="flex w-full flex-col gap-1.5 sm:w-48">
      <span className="text-caption font-medium text-muted-foreground">{label}</span>
      <Select
        items={items}
        value={value}
        onValueChange={(next) => {
          if (next) onChange(next);
        }}
      >
        <SelectTrigger aria-label={label} className="w-full bg-background">
          <SelectValue />
        </SelectTrigger>
        <SelectContent>
          {items.map((item) => (
            <SelectItem key={item.value} value={item.value}>
              {item.label}
            </SelectItem>
          ))}
        </SelectContent>
      </Select>
    </div>
  );
}

/**
 * Share of outcomes with a verified check: pass, partial and fail over all of them, pending and
 * unverified included. Null when there is nothing to count.
 */
export function verifiedCoverage(groups: OutcomeSummaryGroup[]): number | null {
  const total = groups.reduce((sum, group) => sum + group.total, 0);
  if (total === 0) return null;
  const verified = groups.reduce((sum, group) => sum + group.pass + group.partial + group.fail, 0);
  return Math.round((verified * 100) / total);
}

export type WeekRate = {
  start: Date;
  pass: number;
  verified: number;
  /** Passed as a share of the checked outcomes, rounded; null while the week has none checked. */
  rate: number | null;
};

/** The Monday at local midnight of the week holding `date`, moved by `weeks` whole weeks. */
export function weekStart(date: Date, weeks = 0): Date {
  const start = new Date(date);
  start.setHours(0, 0, 0, 0);
  start.setDate(start.getDate() - ((start.getDay() + 6) % 7) + 7 * weeks);
  return start;
}

/**
 * Pass rate of each week from `first` on, for `weeks` weeks. An outcome counts in the week it was
 * created. Pending and unverified outcomes are not checked yet, so they are left out.
 */
export function weeklyPassRates(outcomes: Outcome[], first: Date, weeks: number): WeekRate[] {
  const buckets: WeekRate[] = Array.from({ length: weeks }, (_, i) => ({
    start: weekStart(first, i),
    pass: 0,
    verified: 0,
    rate: null,
  }));
  for (const outcome of outcomes) {
    if (outcome.verdict === "pending" || outcome.verdict === "unverified") continue;
    const at = weekStart(new Date(outcome.created_at)).getTime();
    const bucket = buckets.find((week) => week.start.getTime() === at);
    if (!bucket) continue;
    bucket.verified += 1;
    if (outcome.verdict === "pass") bucket.pass += 1;
  }
  return buckets.map((week) => ({
    ...week,
    rate: week.verified > 0 ? Math.round((week.pass * 100) / week.verified) : null,
  }));
}

function weekLabel(start: Date): string {
  return start.toLocaleDateString(undefined, { month: "short", day: "numeric" });
}
