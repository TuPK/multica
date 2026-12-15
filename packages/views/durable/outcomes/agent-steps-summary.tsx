"use client";

import type { EvolutionCode, EvolutionSteps, EvolutionStepProject } from "@delegora/core/durable/evolution";
import { useT } from "../../i18n";

function percent(rate: number | null): string {
  return rate === null ? "—" : `${Math.round(rate * 100)}%`;
}

function dateOf(iso: string): string {
  return iso.slice(0, 10);
}

// Reason codes are a fixed set from the Reviewer and QA skills; any other code shows as written.
function codeLabel(code: string, t: ReturnType<typeof useT<"durable">>["t"]): string {
  switch (code) {
    case "missing_test":
      return t(($) => $.evolution.steps.codes.missing_test);
    case "criteria_unmet":
      return t(($) => $.evolution.steps.codes.criteria_unmet);
    case "spec_mismatch":
      return t(($) => $.evolution.steps.codes.spec_mismatch);
    case "build_break":
      return t(($) => $.evolution.steps.codes.build_break);
    case "regression":
      return t(($) => $.evolution.steps.codes.regression);
    case "security":
      return t(($) => $.evolution.steps.codes.security);
    case "env_config":
      return t(($) => $.evolution.steps.codes.env_config);
    case "scope_creep":
      return t(($) => $.evolution.steps.codes.scope_creep);
    default:
      return code;
  }
}

/**
 * The agent's work steps as one glance: whether the first attempt usually passes and how many
 * extra rounds a story takes, the projects in order, and the reasons behind the failures.
 */
export function AgentStepsSummary({ steps }: { steps: EvolutionSteps }) {
  const { t } = useT("durable");
  const statusLabel =
    steps.status === "good"
      ? t(($) => $.evolution.steps.status.good)
      : steps.status === "watch"
        ? t(($) => $.evolution.steps.status.watch)
        : t(($) => $.evolution.steps.status.insufficient);

  return (
    <section aria-label={t(($) => $.evolution.steps.title)} className="flex flex-col gap-3">
      <div className="flex items-center gap-2">
        <h3 className="text-caption font-medium">{t(($) => $.evolution.steps.title)}</h3>
        <span data-status={steps.status} className="rounded-full border px-2 py-0.5 text-caption">
          {statusLabel}
        </span>
      </div>

      <dl className="grid grid-cols-1 gap-3 sm:grid-cols-3">
        <div className="flex flex-col">
          <dt className="text-caption text-muted-foreground">{t(($) => $.evolution.steps.first_pass_rate)}</dt>
          <dd className="text-heading">{percent(steps.first_pass_rate)}</dd>
        </div>
        <div className="flex flex-col">
          <dt className="text-caption text-muted-foreground">{t(($) => $.evolution.steps.loops_per_story)}</dt>
          <dd className="text-heading">
            {steps.loops_per_story === null ? "—" : steps.loops_per_story.toFixed(1)}
          </dd>
        </div>
        <div className="flex flex-col">
          <dt className="text-caption text-muted-foreground">{t(($) => $.evolution.steps.tokens_per_accepted_story)}</dt>
          <dd className="text-heading">
            {steps.tokens_per_accepted_story === null
              ? "—"
              : Math.round(steps.tokens_per_accepted_story).toLocaleString()}
          </dd>
        </div>
      </dl>

      {steps.projects.length > 0 && (
        <div className="flex flex-col gap-2">
          <h4 className="text-caption font-medium">{t(($) => $.evolution.steps.projects_title)}</h4>
          <ol className="flex flex-col gap-1">
            {steps.projects.map((p: EvolutionStepProject) => (
              <li key={p.project_id ?? "none"} className="flex flex-wrap items-baseline gap-x-2 text-caption">
                <span className="font-medium">{p.title || t(($) => $.evolution.no_project)}</span>
                <span className="text-muted-foreground">
                  {t(($) => $.evolution.steps.project_row, {
                    settled: p.settled,
                    rate: percent(p.pass_rate),
                  })}{" "}
                  <time dateTime={p.last_settled_at}>{dateOf(p.last_settled_at)}</time>
                </span>
              </li>
            ))}
          </ol>
        </div>
      )}

      <div className="flex flex-col gap-2">
        <h4 className="text-caption font-medium">{t(($) => $.evolution.steps.top_codes_title)}</h4>
        {steps.top_codes.length === 0 ? (
          <p className="text-caption text-muted-foreground">{t(($) => $.evolution.steps.top_codes_empty)}</p>
        ) : (
          <ul className="flex flex-col gap-1">
            {steps.top_codes.map((c: EvolutionCode) => (
              <li key={c.code} className="flex gap-2 text-caption">
                <span>{codeLabel(c.code, t)}</span>
                <span className="text-muted-foreground">
                  {t(($) => $.evolution.steps.code_count, { count: c.count })}
                </span>
              </li>
            ))}
          </ul>
        )}
      </div>
    </section>
  );
}
