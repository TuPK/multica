"use client";

import type { ReactNode } from "react";
import { Bar, BarChart, CartesianGrid, XAxis, YAxis } from "recharts";
import {
  ChartContainer,
  ChartTooltip,
  ChartTooltipContent,
  type ChartConfig,
} from "@delegora/ui/components/ui/chart";
import { TruncatedTooltip } from "@delegora/ui/components/common/truncated-tooltip";
import { cn } from "@delegora/ui/lib/utils";

const costChartConfig = { cost: { label: "USD", color: "var(--chart-1)" } } satisfies ChartConfig;

const usd = new Intl.NumberFormat(undefined, { style: "currency", currency: "USD", maximumFractionDigits: 2 });
const usdWhole = new Intl.NumberFormat(undefined, { style: "currency", currency: "USD", maximumFractionDigits: 0 });
export const formatUsd = (value: number) => (Math.abs(value) >= 1000 ? usdWhole : usd).format(value);
export const percent = (share: number) => (Number.isFinite(share) ? `${Math.round(share * 100)}%` : "∞");

const MAX_AXIS_LABEL = 18;
function truncateAxisLabel(value: string): string {
  if (value.length <= MAX_AXIS_LABEL) return value;
  return `${value.slice(0, MAX_AXIS_LABEL - 1).trimEnd()}…`;
}

export type KpiTone = "warning" | "danger" | "success" | "info";

export function Kpi({
  label,
  value,
  hint,
  icon,
  tone,
  progress,
  progressTone = "default",
}: {
  label: string;
  value: ReactNode;
  hint?: ReactNode;
  icon?: ReactNode;
  tone?: KpiTone;
  /** Optional 0–100 bar shown under the value (e.g. budget utilization). */
  progress?: number | null;
  progressTone?: "default" | "warning" | "danger";
}) {
  const clampedProgress =
    progress == null || !Number.isFinite(progress) ? null : Math.max(0, Math.min(100, progress));

  return (
    <div
      className={cn(
        "flex min-w-0 flex-col justify-between gap-2.5 rounded-xl border border-surface-border bg-surface p-4 shadow-(--surface-shadow) transition-colors motion-reduce:transition-none",
        tone === "warning" && "border-warning/35 bg-warning/[0.04]",
        tone === "danger" && "border-destructive/35 bg-destructive/[0.04]",
      )}
    >
      <div className="flex items-start justify-between gap-2">
        <dt className="min-w-0 text-caption font-medium leading-snug text-muted-foreground">{label}</dt>
        {icon ? (
          <span
            aria-hidden="true"
            className={cn(
              "mt-0.5 shrink-0 [&_svg]:size-3.5",
              tone === "warning"
                ? "text-warning"
                : tone === "danger"
                  ? "text-destructive"
                  : tone === "success"
                    ? "text-success"
                    : tone === "info"
                      ? "text-info"
                      : "text-faint-foreground",
            )}
          >
            {icon}
          </span>
        ) : null}
      </div>

      <div className="flex min-w-0 flex-col gap-1.5">
        <dd
          className={cn(
            "text-display-sm font-semibold leading-none tracking-tight tabular-nums text-foreground",
            tone === "warning" && "text-warning",
            tone === "danger" && "text-destructive",
            tone === "success" && "text-success",
          )}
        >
          {value}
        </dd>
        {clampedProgress !== null ? (
          <div className="h-1.5 w-full overflow-hidden rounded-full bg-muted">
            <div
              className={cn(
                "h-full rounded-full transition-[width] duration-200 ease-[cubic-bezier(0.23,1,0.32,1)] motion-reduce:transition-none",
                progressTone === "danger"
                  ? "bg-destructive"
                  : progressTone === "warning"
                    ? "bg-warning"
                    : "bg-chart-1",
              )}
              style={{ width: `${clampedProgress}%` }}
            />
          </div>
        ) : null}
        {hint ? <p className="text-caption leading-snug text-muted-foreground">{hint}</p> : null}
      </div>
    </div>
  );
}

export function Card({
  title,
  icon,
  count,
  action,
  className,
  bodyClassName,
  children,
}: {
  title: string;
  icon?: ReactNode;
  count?: number;
  action?: ReactNode;
  className?: string;
  bodyClassName?: string;
  children: ReactNode;
}) {
  return (
    <section
      className={cn(
        "flex min-w-0 flex-col overflow-hidden rounded-xl border border-surface-border bg-surface shadow-(--surface-shadow)",
        className,
      )}
    >
      <header className="flex flex-wrap items-center justify-between gap-x-3 gap-y-2 border-b border-border/60 px-4 py-3">
        <div className="flex min-w-0 items-center gap-2">
          {icon ? (
            <span aria-hidden="true" className="shrink-0 text-muted-foreground [&_svg]:size-4">
              {icon}
            </span>
          ) : null}
          <h3 className="min-w-0 truncate text-body font-semibold text-foreground">{title}</h3>
          {count !== undefined ? (
            <span className="shrink-0 rounded-md bg-muted px-1.5 py-0.5 text-micro font-medium tabular-nums text-muted-foreground">
              {count}
            </span>
          ) : null}
        </div>
        {action ? <div className="flex shrink-0 items-center gap-2">{action}</div> : null}
      </header>
      <div className={cn("min-w-0 flex-1 p-4", bodyClassName)}>{children}</div>
    </section>
  );
}

export function Empty({ icon, children }: { icon?: ReactNode; children: ReactNode }) {
  return (
    <div className="flex flex-col items-center justify-center gap-2 px-4 py-8 text-center">
      {icon ? (
        <span
          aria-hidden="true"
          className="flex size-9 items-center justify-center rounded-lg bg-muted/70 text-faint-foreground [&_svg]:size-4"
        >
          {icon}
        </span>
      ) : null}
      <p className="text-label text-muted-foreground">{children}</p>
    </div>
  );
}

export type StatusTone = "neutral" | "info" | "success" | "warning" | "danger";

const STATUS_BADGE_TONE: Record<StatusTone, { pill: string; dot: string }> = {
  neutral: { pill: "bg-muted text-muted-foreground", dot: "bg-muted-foreground" },
  info: { pill: "bg-info/12 text-info", dot: "bg-info" },
  success: { pill: "bg-success/12 text-success", dot: "bg-success" },
  warning: { pill: "bg-warning/15 text-warning", dot: "bg-warning" },
  danger: { pill: "bg-destructive/12 text-destructive", dot: "bg-destructive" },
};

export function StatusPill({
  tone = "neutral",
  children,
  className,
}: {
  tone?: StatusTone;
  children: ReactNode;
  className?: string;
}) {
  const styles = STATUS_BADGE_TONE[tone];
  return (
    <span
      className={cn(
        "inline-flex shrink-0 items-center gap-1.5 rounded-full px-2 py-0.5 text-micro font-medium whitespace-nowrap",
        styles.pill,
        className,
      )}
    >
      <span aria-hidden="true" className={cn("size-1.5 rounded-full", styles.dot)} />
      {children}
    </span>
  );
}

export function CostBars({ lines }: { lines: { id: string; name: string; cost: number }[] }) {
  return (
    <ChartContainer
      config={costChartConfig}
      className="w-full"
      style={{ height: Math.max(96, lines.length * 36 + 24) }}
    >
      <BarChart data={lines} layout="vertical" margin={{ left: 4, right: 12, top: 4, bottom: 4 }}>
        <CartesianGrid horizontal={false} strokeDasharray="3 3" strokeOpacity={0.5} />
        <XAxis
          type="number"
          tickLine={false}
          axisLine={false}
          tick={{ fontSize: 11 }}
          tickFormatter={(v: number) => formatUsd(v)}
        />
        <YAxis
          dataKey="name"
          type="category"
          tickLine={false}
          axisLine={false}
          width={128}
          tick={{ fontSize: 12 }}
          tickFormatter={(v: string) => truncateAxisLabel(String(v))}
        />
        <ChartTooltip
          content={
            <ChartTooltipContent
              formatter={(value) => (typeof value === "number" ? formatUsd(value) : String(value))}
            />
          }
        />
        <Bar dataKey="cost" fill="var(--color-cost)" radius={[0, 4, 4, 0]} barSize={20} />
      </BarChart>
    </ChartContainer>
  );
}

export function CostTable<T extends { id: string; name: string; cost: number }>({
  lines,
  total,
  detail,
}: {
  lines: T[];
  total: number;
  detail?: (line: T) => string;
}) {
  return (
    <ol className="flex flex-col gap-3">
      {lines.map((line, index) => {
        const share = total > 0 ? Math.min(100, (line.cost / total) * 100) : 0;
        const detailText = detail ? detail(line) : null;
        return (
          <li key={line.id} className="flex flex-col gap-1.5">
            <div className="flex items-baseline justify-between gap-3">
              <div className="flex min-w-0 items-baseline gap-2">
                <span className="w-4 shrink-0 text-right text-micro tabular-nums text-faint-foreground">
                  {index + 1}
                </span>
                <TruncatedTooltip content={line.name}>
                  <span className="min-w-0 truncate text-label font-medium text-foreground">{line.name}</span>
                </TruncatedTooltip>
                {detailText ? (
                  <TruncatedTooltip content={detailText}>
                    <span className="hidden shrink-0 truncate rounded-md bg-muted px-1.5 py-0.5 text-micro text-muted-foreground @md:inline-block @md:max-w-36">
                      {detailText}
                    </span>
                  </TruncatedTooltip>
                ) : null}
              </div>
              <div className="flex shrink-0 items-baseline gap-2 tabular-nums">
                {total > 0 ? (
                  <span className="text-caption text-muted-foreground">{`${Math.round(share)}%`}</span>
                ) : null}
                <span className="text-label font-semibold text-foreground">{formatUsd(line.cost)}</span>
              </div>
            </div>
            <div className="ml-6 h-1.5 overflow-hidden rounded-full bg-muted">
              <div
                className="h-full rounded-full bg-chart-1 transition-[width] duration-200 ease-[cubic-bezier(0.23,1,0.32,1)] motion-reduce:transition-none"
                style={{ width: `${share}%` }}
              />
            </div>
          </li>
        );
      })}
    </ol>
  );
}

export function StackedBar({
  segments,
}: {
  segments: { key: string; label: string; count: number; className: string }[];
}) {
  const total = segments.reduce((sum, s) => sum + s.count, 0);
  return (
    <div className="flex flex-col gap-3">
      <div className="flex h-2.5 w-full gap-0.5 overflow-hidden rounded-full bg-muted">
        {total > 0
          ? segments
              .filter((s) => s.count > 0)
              .map((s) => (
                <div
                  key={s.key}
                  className={cn(
                    "h-full first:rounded-l-full last:rounded-r-full transition-[width] duration-200 ease-[cubic-bezier(0.23,1,0.32,1)] motion-reduce:transition-none",
                    s.className,
                  )}
                  style={{ width: `${(s.count / total) * 100}%` }}
                />
              ))
          : null}
      </div>
      <ul className="flex flex-wrap gap-x-4 gap-y-1.5 text-caption">
        {segments.map((s) => (
          <li key={s.key} className="flex items-center gap-1.5">
            <span aria-hidden="true" className={cn("size-2 shrink-0 rounded-full", s.className)} />
            <span className="text-muted-foreground">{s.label}</span>
            <span className={cn("font-medium tabular-nums", s.count > 0 ? "text-foreground" : "text-faint-foreground")}>
              {s.count}
            </span>
          </li>
        ))}
      </ul>
    </div>
  );
}
