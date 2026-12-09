"use client";

import { useQuery } from "@tanstack/react-query";
import { hubQuotaOptions, type HubQuotaUsage } from "@delegora/core/hub";
import { cn } from "@delegora/ui/lib/utils";
import { useT } from "../i18n";
import { formatHubSize } from "./hub-files";
import { HubStatusPill } from "./hub-layout";
import { hubQuotaLevel, type HubQuotaLevel } from "./hub-quota-state";

/**
 * Item count and storage against the workspace limits. Renders nothing when the
 * quota cannot be read, so the Hub still works without it.
 */
export function HubQuotaMeter({
  wsId,
  className,
}: {
  wsId: string;
  className?: string;
}) {
  const { t } = useT("hub");
  const quota = useQuery({ ...hubQuotaOptions(wsId), retry: false });
  if (!quota.data) return null;

  return (
    <div
      role="group"
      aria-label={t(($) => $.quota.label)}
      className={cn(
        "flex min-w-0 flex-wrap items-center gap-x-4 gap-y-1.5 text-caption",
        className,
      )}
    >
      <QuotaUsage
        label={t(($) => $.quota.items)}
        usage={quota.data.items}
        format={formatCount}
      />
      <span aria-hidden="true" className="hidden h-3 w-px shrink-0 bg-surface-border sm:inline-block" />
      <QuotaUsage
        label={t(($) => $.quota.storage)}
        usage={quota.data.storage_bytes}
        format={formatHubSize}
      />
    </div>
  );
}

function formatCount(value: number): string {
  return new Intl.NumberFormat().format(value);
}

function QuotaUsage({
  label,
  usage,
  format,
}: {
  label: string;
  usage: HubQuotaUsage;
  format: (value: number) => string;
}) {
  const { t } = useT("hub");
  const level = hubQuotaLevel(usage.used, usage.limit);
  const used = format(usage.used);

  if (level === "unlimited") {
    return (
      <span className="inline-flex min-w-0 items-center gap-1.5 text-muted-foreground">
        <span>{label}</span>
        <span className="font-medium tabular-nums text-foreground">
          {t(($) => $.quota.usage_unlimited, { used })}
        </span>
      </span>
    );
  }

  const text = t(($) => $.quota.usage, { used, limit: format(usage.limit) });
  const ratio = Math.min(1, usage.used / usage.limit);

  return (
    <div className="flex min-w-0 flex-wrap items-center gap-2">
      <span className="text-muted-foreground">{label}</span>
      <div
        role="meter"
        aria-label={label}
        aria-valuemin={0}
        aria-valuemax={usage.limit}
        aria-valuenow={usage.used}
        aria-valuetext={text}
        className="h-1.5 w-16 shrink-0 overflow-hidden rounded-full bg-muted sm:w-20"
      >
        <div
          className={cn(
            "h-full rounded-full transition-[width] duration-200 ease-[cubic-bezier(0.23,1,0.32,1)] motion-reduce:transition-none",
            barClass(level),
          )}
          style={{ width: `${ratio * 100}%` }}
        />
      </div>
      <span className={cn("font-medium tabular-nums", textClass(level))}>{text}</span>
      {level === "warning" ? (
        <HubStatusPill tone="warning" className="px-1.5 py-0 text-micro">
          {t(($) => $.quota.warning)}
        </HubStatusPill>
      ) : null}
      {level === "full" ? (
        <HubStatusPill tone="destructive" className="px-1.5 py-0 text-micro">
          {t(($) => $.quota.full)}
        </HubStatusPill>
      ) : null}
    </div>
  );
}

function barClass(level: HubQuotaLevel): string {
  if (level === "full") return "bg-destructive";
  if (level === "warning") return "bg-warning";
  return "bg-brand";
}

function textClass(level: HubQuotaLevel): string {
  if (level === "full") return "text-destructive";
  if (level === "warning") return "text-foreground";
  return "text-muted-foreground";
}
