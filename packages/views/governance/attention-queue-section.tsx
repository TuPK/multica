"use client";

import { useQuery } from "@tanstack/react-query";
import { queuedAttentionOptions } from "@delegora/core/governance";
import { AlertCircle, Hourglass, Loader2 } from "@delegora/ui/icons";
import { useT, useTimeAgo } from "../i18n";
import { GovernanceCard, GovernanceCountBadge, GovernanceStatusPill } from "./governance-layout";

/**
 * Questions queued for the caller while a squad has spent its weekly attention share
 * (durable spec 7.5). Mounted by the Controls tab only when `durable_principal` is on.
 */
export function AttentionQueueSection({ wsId }: { wsId: string }) {
  const { t } = useT("governance");
  const timeAgo = useTimeAgo();
  const query = useQuery(queuedAttentionOptions(wsId));

  const asks = query.data?.asks ?? [];

  return (
    <section className="flex min-w-0 flex-col" aria-labelledby="governance-attention-queue-heading">
      <GovernanceCard className="flex h-full flex-col overflow-hidden">
        <div className="flex items-center justify-between gap-2 border-b border-surface-border bg-muted/25 px-5 py-3.5">
          <div className="flex min-w-0 items-center gap-2">
            <Hourglass aria-hidden="true" className="size-4 shrink-0 text-muted-foreground" />
            <h2 id="governance-attention-queue-heading" className="text-title-sm font-semibold text-foreground">
              {t(($) => $.controls.attention_queue_heading)}
            </h2>
          </div>
          {!query.isPending && !query.isError ? <GovernanceCountBadge count={asks.length} /> : null}
        </div>

        <div className="flex flex-1 flex-col">
          {query.isError ? (
            <div className="flex items-center gap-2 p-5 text-caption text-destructive">
              <AlertCircle aria-hidden="true" className="size-4 shrink-0" />
              <p role="alert">{t(($) => $.controls.attention_queue_load_failed)}</p>
            </div>
          ) : query.isPending ? (
            <div className="flex items-center justify-center py-8">
              <Loader2 className="size-4 animate-spin text-muted-foreground motion-reduce:animate-none" />
            </div>
          ) : asks.length === 0 ? (
            <div className="p-5">
              <p className="text-label text-muted-foreground">{t(($) => $.controls.attention_queue_empty)}</p>
            </div>
          ) : (
            <ul className="flex flex-col divide-y divide-surface-border">
              {asks.map((ask) => {
                const age = formatCreatedAge(ask.created_at, timeAgo);
                return (
                  <li
                    key={`${ask.subject_type}:${ask.subject_id}`}
                    className="flex flex-wrap items-center justify-between gap-2.5 px-5 py-3 text-body"
                  >
                    <div className="flex min-w-0 flex-wrap items-center gap-2">
                      <span className="text-body font-medium text-foreground">
                        {t(($) => $.controls.attention_subject_type[ask.subject_type])}
                      </span>
                      <GovernanceStatusPill tone="neutral">
                        {t(($) => $.controls.attention_reason[ask.reason])}
                      </GovernanceStatusPill>
                    </div>
                    <div className="flex shrink-0 items-center gap-x-2 text-caption tabular-nums text-muted-foreground">
                      <span>
                        {t(($) => $.controls.attention_queue_minutes, {
                          minutes: formatMinutes(ask.estimated_minutes),
                        })}
                      </span>
                      {age ? (
                        <>
                          <span aria-hidden="true">·</span>
                          <time dateTime={ask.created_at}>{age}</time>
                        </>
                      ) : null}
                    </div>
                  </li>
                );
              })}
            </ul>
          )}
        </div>
      </GovernanceCard>
    </section>
  );
}

function formatMinutes(minutes: number): string {
  const rounded = Math.round(minutes * 10) / 10;
  return Number.isInteger(rounded) ? String(rounded) : rounded.toFixed(1);
}

function formatCreatedAge(createdAt: string, timeAgo: (iso: string) => string): string {
  if (!createdAt || Number.isNaN(Date.parse(createdAt))) return "";
  return timeAgo(createdAt);
}
