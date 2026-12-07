"use client";

import { useQuery } from "@tanstack/react-query";
import { governanceHealthOptions, type HealthReport, type ScheduledJobStatus } from "@delegora/core/governance";
import { useWorkspaceId } from "@delegora/core/hooks";
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from "@delegora/ui/components/ui/table";
import { Activity, AlertCircle, AlertTriangle, CheckCircle2 } from "@delegora/ui/icons";
import { useT } from "../i18n";
import { useTimeAgo } from "../i18n/use-time-ago";
import { GovernanceCard, GovernanceStatusPill, type GovernanceTone } from "./governance-layout";

/**
 * System health (spec 4.9), shown in the Controls tab: what the company's
 * machinery did last, what is stuck, and what is failing. A reading that could
 * not be taken is said so, never shown as healthy.
 */
export function GovernanceHealthSection() {
  const { t } = useT("governance");
  const wsId = useWorkspaceId();
  const health = useQuery(governanceHealthOptions(wsId));
  const timeAgo = useTimeAgo();

  return (
    <section aria-labelledby="governance-health-heading">
      <GovernanceCard className="overflow-hidden">
        <div className="flex items-center gap-2 border-b border-surface-border bg-muted/25 px-5 py-3.5">
          <Activity aria-hidden="true" className="size-4 shrink-0 text-muted-foreground" />
          <h2 id="governance-health-heading" className="text-title-sm font-semibold text-foreground">
            {t(($) => $.health.heading)}
          </h2>
        </div>

        <div className="p-5">
          {health.isError ? (
            <div className="flex items-center gap-2 text-body text-destructive">
              <AlertCircle aria-hidden="true" className="size-4 shrink-0" />
              <p role="alert">{t(($) => $.health.unreadable)}</p>
            </div>
          ) : !health.data ? null : (
            <HealthBody report={health.data} timeAgo={timeAgo} />
          )}
        </div>
      </GovernanceCard>
    </section>
  );
}

const KNOWLEDGE_TONE: Record<(typeof KNOWN_KNOWLEDGE_STATES)[number] | "unknown", GovernanceTone> = {
  ready: "success",
  provisioning: "info",
  offline: "warning",
  failed: "destructive",
  disabled: "neutral",
  unknown: "neutral",
};

function HealthBody({ report, timeAgo }: { report: HealthReport; timeAgo: (iso: string) => string }) {
  const { t } = useT("governance");
  const knowledgeKey = knowledgeStateKey(report.knowledge.state);

  return (
    <div className="flex flex-col gap-5">
      {report.risks.length === 0 ? (
        <div className="flex items-center gap-2.5 rounded-lg border border-success/30 bg-success/10 px-3.5 py-2.5 text-label text-foreground">
          <CheckCircle2 aria-hidden="true" className="size-4 shrink-0 text-success" />
          <p>{t(($) => $.health.nothing_at_risk)}</p>
        </div>
      ) : (
        <div className="flex items-start gap-2.5 rounded-lg border border-destructive/30 bg-destructive/10 px-4 py-3 text-label text-destructive">
          <AlertTriangle aria-hidden="true" className="mt-0.5 size-4 shrink-0" />
          <ul
            className="flex min-w-0 flex-1 list-disc flex-col gap-1 pl-4"
            aria-label={t(($) => $.health.risks_label)}
          >
            {report.risks.map((risk) => (
              <li key={risk} className="break-words">
                {risk}
              </li>
            ))}
          </ul>
        </div>
      )}

      <dl className="grid grid-cols-1 gap-3 sm:grid-cols-3">
        <div className="flex flex-col gap-1.5 rounded-lg border border-surface-border bg-muted/20 px-3.5 py-3">
          <dt className="text-caption text-muted-foreground">{t(($) => $.health.deliveries_label)}</dt>
          <dd className="text-title-sm font-semibold tabular-nums text-foreground">
            {report.delivery_failures > 0 ? (
              <span className="text-destructive">
                {t(($) => $.health.deliveries_value, { count: report.delivery_failures })}
              </span>
            ) : (
              t(($) => $.health.deliveries_value, { count: report.delivery_failures })
            )}
          </dd>
        </div>

        <div className="flex flex-col gap-1.5 rounded-lg border border-surface-border bg-muted/20 px-3.5 py-3">
          <dt className="text-caption text-muted-foreground">{t(($) => $.health.knowledge_label)}</dt>
          <dd>
            {report.knowledge.offered ? (
              <GovernanceStatusPill tone={KNOWLEDGE_TONE[knowledgeKey]} dot>
                {t(($) => $.health.knowledge_state[knowledgeKey])}
              </GovernanceStatusPill>
            ) : (
              <span className="text-label text-muted-foreground">{t(($) => $.health.knowledge_not_offered)}</span>
            )}
          </dd>
        </div>

        <div className="flex flex-col gap-1.5 rounded-lg border border-surface-border bg-muted/20 px-3.5 py-3">
          <dt className="text-caption text-muted-foreground">{t(($) => $.health.budget_gate_label)}</dt>
          <dd className="text-label font-medium text-foreground">
            {!report.budget_gate.reported ? (
              <span className="text-muted-foreground">{t(($) => $.health.budget_gate_not_reported)}</span>
            ) : report.budget_gate.cache_age_seconds == null ? (
              <span className="text-muted-foreground">{t(($) => $.health.budget_gate_no_cache)}</span>
            ) : (
              <span className="tabular-nums">
                {t(($) => $.health.budget_gate_age, { seconds: report.budget_gate.cache_age_seconds })}
              </span>
            )}
          </dd>
        </div>
      </dl>

      <div className="flex flex-col gap-2.5">
        <h3 className="text-label font-semibold text-foreground">{t(($) => $.health.jobs_heading)}</h3>
        {report.jobs.length === 0 ? (
          <p className="text-label text-muted-foreground">{t(($) => $.health.no_jobs)}</p>
        ) : (
          <div className="overflow-hidden rounded-lg border border-surface-border">
            <Table>
              <TableHeader className="bg-muted/35">
                <TableRow className="hover:bg-transparent">
                  <TableHead scope="col" className="h-9 px-3.5 text-caption font-medium text-muted-foreground">
                    {t(($) => $.health.col_job)}
                  </TableHead>
                  <TableHead scope="col" className="h-9 px-3.5 text-caption font-medium text-muted-foreground">
                    {t(($) => $.health.col_last_success)}
                  </TableHead>
                  <TableHead scope="col" className="h-9 px-3.5 text-caption font-medium text-muted-foreground">
                    {t(($) => $.health.col_state)}
                  </TableHead>
                </TableRow>
              </TableHeader>
              <TableBody>
                {report.jobs.map((job) => (
                  <JobRow key={job.name} job={job} timeAgo={timeAgo} />
                ))}
              </TableBody>
            </Table>
          </div>
        )}
      </div>
    </div>
  );
}

function JobRow({ job, timeAgo }: { job: ScheduledJobStatus; timeAgo: (iso: string) => string }) {
  const { t } = useT("governance");
  return (
    <TableRow data-job={job.name} data-stuck={job.stuck ? "true" : "false"}>
      <TableCell className="whitespace-normal px-3.5 py-2.5 text-body font-medium text-foreground">
        {job.label || job.name}
      </TableCell>
      <TableCell className="px-3.5 py-2.5 text-label tabular-nums text-muted-foreground">
        {job.last_success_at ? timeAgo(job.last_success_at) : t(($) => $.health.never_succeeded)}
      </TableCell>
      <TableCell className="px-3.5 py-2.5">
        {job.stuck ? (
          <GovernanceStatusPill tone="destructive" dot title={job.stuck_reason}>
            {t(($) => $.health.stuck)}
          </GovernanceStatusPill>
        ) : (
          <GovernanceStatusPill tone="success" dot>
            {t(($) => $.health.ok)}
          </GovernanceStatusPill>
        )}
      </TableCell>
    </TableRow>
  );
}

const KNOWN_KNOWLEDGE_STATES = ["ready", "offline", "provisioning", "failed", "disabled"] as const;

function knowledgeStateKey(state: string): (typeof KNOWN_KNOWLEDGE_STATES)[number] | "unknown" {
  return (KNOWN_KNOWLEDGE_STATES as readonly string[]).includes(state)
    ? (state as (typeof KNOWN_KNOWLEDGE_STATES)[number])
    : "unknown";
}
