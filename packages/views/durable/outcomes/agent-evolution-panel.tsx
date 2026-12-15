"use client";

import { useMemo } from "react";
import { useWorkspaceId } from "@delegora/core/hooks";
import { useAgentEvolution, type EvolutionWeek, type AgentEvolution } from "@delegora/core/durable/evolution";
import { useTrackRecords } from "@delegora/core/durable/track-records";
import type { OutcomeVerdict } from "@delegora/core/durable/outcomes";
import { useT } from "../../i18n";
import { VerdictChip } from "./verdict-chip";
import { AgentStepsSummary } from "./agent-steps-summary";

const WEEK_MS = 7 * 24 * 60 * 60 * 1000;

function usd(micros: number): string {
  return new Intl.NumberFormat(undefined, { style: "currency", currency: "USD", maximumFractionDigits: 2 }).format(micros / 1_000_000);
}

function percent(rate: number | null): string {
  return rate === null ? "—" : `${Math.round(rate * 100)}%`;
}

function dateOf(iso: string): string {
  return iso.slice(0, 10);
}

/** Pass rate over a set of weeks, with the number of checked outcomes behind it. */
function windowRate(weeks: EvolutionWeek[]): { rate: number | null; checked: number } {
  let pass = 0;
  let partial = 0;
  let fail = 0;
  for (const w of weeks) {
    pass += w.pass;
    partial += w.partial;
    fail += w.fail;
  }
  const checked = pass + partial + fail;
  return { rate: checked === 0 ? null : (pass + 0.5 * partial) / checked, checked };
}

/**
 * How an agent's work has gone (durable spec 3.5): the last twelve weeks of settled work as bars,
 * the last four weeks against the four before, the projects it worked in, and its competence by
 * kind of work. Every figure comes from settled outcomes; nothing here is estimated.
 */
export function AgentEvolutionPanel({ agentId }: { agentId: string }) {
  const { t } = useT("durable");
  const wsId = useWorkspaceId();
  const trendText = (word: "up" | "down" | "flat" | null, recent: string, previous: string) => {
    const vars = { recent, previous };
    if (word === "up") return t(($) => $.evolution.trend_up, vars);
    if (word === "down") return t(($) => $.evolution.trend_down, vars);
    return t(($) => $.evolution.trend_flat, vars);
  };
  const evolution = useAgentEvolution(wsId, agentId);
  const records = useTrackRecords(wsId, { agent_id: agentId });

  const data: AgentEvolution | undefined = evolution.data;
  const weekStarts = useMemo(() => {
    if (!data?.since) return [];
    const start = new Date(data.since).getTime();
    return Array.from({ length: data.weeks }, (_, i) => new Date(start + i * WEEK_MS).toISOString().slice(0, 10));
  }, [data?.since, data?.weeks]);

  const byWeek = useMemo(() => {
    const map = new Map<string, EvolutionWeek>();
    for (const w of data?.series ?? []) map.set(dateOf(w.week_start), w);
    return map;
  }, [data?.series]);

  const trend = useMemo(() => {
    const weeks = data?.series ?? [];
    if (weeks.length === 0 || weekStarts.length === 0) return null;
    const recentFrom = weekStarts[weekStarts.length - 4] ?? "";
    const previousFrom = weekStarts[weekStarts.length - 8] ?? "";
    const recent = windowRate(weeks.filter((w) => dateOf(w.week_start) >= recentFrom));
    const previous = windowRate(
      weeks.filter((w) => dateOf(w.week_start) >= previousFrom && dateOf(w.week_start) < recentFrom),
    );
    return { recent, previous };
  }, [data?.series, weekStarts]);

  if (evolution.isError) {
    return (
      <section aria-label={t(($) => $.evolution.title)} className="flex flex-col gap-2">
        <h2 className="text-heading">{t(($) => $.evolution.title)}</h2>
        <p role="alert" className="text-caption text-destructive">
          {t(($) => $.evolution.load_failed)}
        </p>
      </section>
    );
  }
  if (!data) return null;

  const { totals } = data;
  const trendWord =
    !trend || trend.recent.rate === null || trend.previous.rate === null
      ? null
      : trend.recent.rate > trend.previous.rate + 0.05
        ? "up"
        : trend.recent.rate < trend.previous.rate - 0.05
          ? "down"
          : "flat";
  const competence = (records.data ?? []).filter((r) => r.window_days === 90);

  return (
    <section aria-label={t(($) => $.evolution.title)} className="flex flex-col gap-4">
      <div className="flex flex-col gap-1">
        <h2 className="text-heading">{t(($) => $.evolution.title)}</h2>
        <p className="text-caption text-muted-foreground">{t(($) => $.evolution.explainer)}</p>
      </div>

      {totals.settled === 0 ? (
        <p className="text-caption text-muted-foreground">{t(($) => $.evolution.empty)}</p>
      ) : (
        <>
          {data.steps.settled > 0 && <AgentStepsSummary steps={data.steps} />}

          <dl className="grid grid-cols-2 gap-3 sm:grid-cols-4">
            <div className="flex flex-col">
              <dt className="text-caption text-muted-foreground">{t(($) => $.evolution.stat_rate)}</dt>
              <dd className="text-heading">{percent(totals.pass_rate)}</dd>
            </div>
            <div className="flex flex-col">
              <dt className="text-caption text-muted-foreground">{t(($) => $.evolution.stat_settled)}</dt>
              <dd className="text-heading">{totals.settled}</dd>
            </div>
            <div className="flex flex-col">
              <dt className="text-caption text-muted-foreground">{t(($) => $.evolution.stat_breakdown)}</dt>
              <dd className="text-caption">
                {t(($) => $.evolution.breakdown, {
                  pass: totals.pass,
                  partial: totals.partial,
                  fail: totals.fail,
                  unverified: totals.unverified,
                })}
              </dd>
            </div>
            <div className="flex flex-col">
              <dt className="text-caption text-muted-foreground">{t(($) => $.evolution.stat_trend)}</dt>
              <dd className="text-caption">
                {trend === null || trend.recent.rate === null || trend.previous.rate === null
                  ? t(($) => $.evolution.trend_none)
                  : trendText(trendWord, percent(trend.recent.rate), percent(trend.previous.rate))}
              </dd>
            </div>
          </dl>

          <div className="flex flex-col gap-2">
            <h3 className="text-caption font-medium">{t(($) => $.evolution.weekly_title)}</h3>
            <div role="list" className="flex h-32 items-end gap-1" aria-label={t(($) => $.evolution.weekly_title)}>
              {weekStarts.map((day) => {
                const w = byWeek.get(day);
                const rate = w?.pass_rate ?? null;
                const label = w
                  ? t(($) => $.evolution.week_row, {
                      week: day,
                      settled: w.settled,
                      rate: percent(rate),
                    })
                  : t(($) => $.evolution.week_empty, { week: day });
                return (
                  <div key={day} role="listitem" className="flex h-full min-w-0 flex-1 flex-col justify-end gap-1" title={label}>
                    <div
                      aria-label={label}
                      className="w-full rounded-t bg-primary/70"
                      style={{ height: rate === null ? "2px" : `${Math.max(4, Math.round(rate * 100))}%` }}
                    />
                    <span className="text-center text-[10px] text-muted-foreground">{day.slice(5)}</span>
                  </div>
                );
              })}
            </div>
            <p className="text-caption text-muted-foreground">{t(($) => $.evolution.weekly_hint)}</p>
          </div>

          <div className="flex flex-col gap-2">
            <h3 className="text-caption font-medium">{t(($) => $.evolution.projects_title)}</h3>
            <ul className="flex flex-col divide-y divide-surface-border">
              {data.projects.map((p) => (
                <li key={`${p.project_id ?? "none"}`} className="flex flex-wrap items-center justify-between gap-2 py-2">
                  <span className="text-caption">{p.title || t(($) => $.evolution.no_project)}</span>
                  <span className="text-caption text-muted-foreground">
                    {t(($) => $.evolution.project_row, {
                      settled: p.settled,
                      rate: percent(p.pass_rate),
                      last: dateOf(p.last_settled_at),
                    })}
                  </span>
                </li>
              ))}
            </ul>
          </div>
        </>
      )}

      <div className="flex flex-col gap-2">
        <h3 className="text-caption font-medium">{t(($) => $.evolution.works_title)}</h3>
        {data.works.length === 0 ? (
          <p className="text-caption text-muted-foreground">{t(($) => $.evolution.works_empty)}</p>
        ) : (
          <ul className="flex flex-col divide-y divide-surface-border">
            {data.works.map((w) => (
              <li key={w.outcome_id} className="flex flex-wrap items-center justify-between gap-2 py-2">
                <span className="flex min-w-0 items-center gap-2">
                  <VerdictChip verdict={w.verdict as OutcomeVerdict} />
                  <span className="truncate text-caption">{w.issue_title}</span>
                </span>
                <span className="text-caption text-muted-foreground">
                  {t(($) => $.evolution.works_row, { cost: usd(w.cost_micros), date: dateOf(w.settled_at) })}
                </span>
              </li>
            ))}
          </ul>
        )}
      </div>

      <div className="flex flex-col gap-2">
        <h3 className="text-caption font-medium">{t(($) => $.evolution.recurring_title)}</h3>
        <p className="text-caption text-muted-foreground">{t(($) => $.evolution.recurring_hint)}</p>
        {data.recurring.length === 0 ? (
          <p className="text-caption text-muted-foreground">{t(($) => $.evolution.recurring_empty)}</p>
        ) : (
          <ul className="flex flex-col divide-y divide-surface-border">
            {data.recurring.map((r) => (
              <li key={`${r.title}-${r.first_seen_at}`} className="flex flex-col gap-0.5 py-2">
                <div className="flex flex-wrap items-center justify-between gap-2">
                  <span className="text-caption">{r.title}</span>
                  <span className="text-caption text-muted-foreground">
                    {t(($) => $.evolution.recurring_row, { count: r.occurrences, last: dateOf(r.last_seen_at) })}
                  </span>
                </div>
                {r.failed_checks.length > 0 && (
                  <span className="text-caption text-muted-foreground">
                    {t(($) => $.evolution.recurring_checks, { checks: r.failed_checks.join(", ") })}
                  </span>
                )}
              </li>
            ))}
          </ul>
        )}
      </div>

      <div className="flex flex-col gap-2">
        <h3 className="text-caption font-medium">{t(($) => $.evolution.competence_title)}</h3>
        {competence.length === 0 ? (
          <p className="text-caption text-muted-foreground">{t(($) => $.evolution.competence_empty)}</p>
        ) : (
          <ul className="flex flex-col divide-y divide-surface-border">
            {competence.map((r) => (
              <li key={`${r.work_class}-${r.model}`} className="flex flex-wrap items-center justify-between gap-2 py-2">
                <span className="text-caption">{r.work_class}</span>
                <span className="text-caption text-muted-foreground">
                  {t(($) => $.evolution.competence_row, {
                    pass: r.n_pass,
                    partial: r.n_partial,
                    fail: r.n_fail,
                    score: percent(r.score_lower),
                  })}
                </span>
              </li>
            ))}
          </ul>
        )}
      </div>
    </section>
  );
}
