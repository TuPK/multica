"use client";

import type { ComponentProps, ReactNode } from "react";
import { Eye, type IconComponent } from "@delegora/ui/icons";
import { cn } from "@delegora/ui/lib/utils";
import { PAGE_GUTTER } from "../layout/page-header";

/**
 * Shared content column width for Governance: fills standard desktop viewports
 * without leaving an empty void on the right, and centres cleanly on ultrawide
 * monitors. Both the tab strip and every tab body read this constant so their
 * edges always align.
 */
export const GOVERNANCE_CONTAINER = "mx-auto w-full max-w-6xl";

/**
 * Shared tab-trigger geometry across Governance core tabs and durable/reach
 * extension tabs so all ten tabs sit on one steady horizontal track.
 */
export const GOVERNANCE_TAB_TRIGGER_CLASS =
  "h-10 flex-none rounded-none px-2.5 text-label font-medium text-muted-foreground hover:text-foreground data-active:text-foreground";

/** Standard scrollable body wrapper inside every Governance tab panel. */
export function GovernanceTabBody({
  children,
  className,
}: {
  children: ReactNode;
  className?: string;
}) {
  return (
    <div
      className={cn(
        PAGE_GUTTER,
        GOVERNANCE_CONTAINER,
        "flex flex-col gap-6 py-6 pb-[calc(2rem+var(--chat-launcher-clearance))]",
        className,
      )}
    >
      {children}
    </div>
  );
}

/**
 * Bounded card surface for Governance settings, summaries, lists, and forms.
 * Keeps consistent radius, hairline border, and subtle elevation across light
 * and dark themes.
 */
export function GovernanceCard({
  children,
  className,
  tone = "default",
}: {
  children: ReactNode;
  className?: string;
  tone?: "default" | "muted" | "dashed";
}) {
  return (
    <div
      className={cn(
        "rounded-xl border border-surface-border text-surface-foreground",
        tone === "default" && "bg-surface shadow-[var(--surface-shadow)]",
        tone === "muted" && "bg-muted/35",
        tone === "dashed" && "border-dashed bg-surface/60",
        className,
      )}
    >
      {children}
    </div>
  );
}

/**
 * Consistent section wrapper with an accessible heading or landmark label,
 * optional icon, count/status badge, readable description, and right-aligned
 * action slot.
 */
export function GovernanceSection({
  headingId,
  ariaLabel,
  title,
  description,
  icon: Icon,
  badge,
  action,
  children,
  className,
}: {
  headingId?: string;
  ariaLabel?: string;
  title?: ReactNode;
  description?: ReactNode;
  icon?: IconComponent;
  badge?: ReactNode;
  action?: ReactNode;
  children: ReactNode;
  className?: string;
}) {
  return (
    <section
      aria-label={ariaLabel}
      aria-labelledby={!ariaLabel && headingId ? headingId : undefined}
      className={cn("flex min-w-0 flex-col gap-3", className)}
    >
      {title || description || action ? (
        <div className="flex flex-wrap items-start justify-between gap-3">
          <div className="flex min-w-0 flex-1 flex-col gap-1">
            {title ? (
              <div className="flex flex-wrap items-center gap-2">
                {Icon ? (
                  <Icon aria-hidden="true" className="size-4 shrink-0 text-muted-foreground" />
                ) : null}
                <h2
                  id={headingId}
                  className="text-title-sm font-semibold tracking-tight text-foreground"
                >
                  {title}
                </h2>
                {badge}
              </div>
            ) : null}
            {description ? (
              <p className="text-label leading-relaxed text-muted-foreground">{description}</p>
            ) : null}
          </div>
          {action ? (
            <div className="flex min-w-0 max-w-full flex-wrap items-center gap-2">{action}</div>
          ) : null}
        </div>
      ) : null}
      {children}
    </section>
  );
}

/** Quiet banner informing non-governing workspace members that controls are read-only. */
export function GovernanceReadOnlyBanner({
  children,
  className,
}: {
  children: ReactNode;
  className?: string;
}) {
  return (
    <div
      role="note"
      className={cn(
        "flex items-start gap-2.5 rounded-xl border border-surface-border bg-muted/35 px-4 py-3 text-label text-muted-foreground",
        className,
      )}
    >
      <Eye aria-hidden="true" className="mt-0.5 size-4 shrink-0 text-muted-foreground" />
      <p className="min-w-0 flex-1 leading-relaxed">{children}</p>
    </div>
  );
}

export type GovernanceTone = "neutral" | "brand" | "success" | "warning" | "destructive" | "info";

const DOT_TONE: Record<GovernanceTone, string> = {
  neutral: "bg-muted-foreground",
  brand: "bg-brand",
  success: "bg-success",
  warning: "bg-warning",
  destructive: "bg-destructive",
  info: "bg-info",
};

const PILL_TONE: Record<GovernanceTone, string> = {
  neutral: "border-surface-border bg-muted/60 text-muted-foreground",
  brand: "border-brand/25 bg-brand/10 text-brand",
  success: "border-success/30 bg-success/10 text-foreground",
  warning: "border-warning/40 bg-warning/15 text-foreground",
  destructive: "border-destructive/30 bg-destructive/10 text-destructive",
  info: "border-info/30 bg-info/10 text-foreground",
};

/**
 * Readable status pill with an optional semantic dot. Keeps AA foreground
 * contrast on warning/info/success tints in both light and dark themes.
 */
export function GovernanceStatusPill({
  tone = "neutral",
  dot = false,
  children,
  className,
  ...props
}: ComponentProps<"span"> & {
  tone?: GovernanceTone;
  dot?: boolean;
}) {
  return (
    <span
      className={cn(
        "inline-flex w-fit shrink-0 items-center gap-1.5 rounded-md border px-2 py-0.5 text-caption font-medium whitespace-nowrap",
        PILL_TONE[tone],
        className,
      )}
      {...props}
    >
      {dot ? <span aria-hidden="true" className={cn("size-1.5 shrink-0 rounded-full", DOT_TONE[tone])} /> : null}
      {children}
    </span>
  );
}

/** Compact count badge for section headers and filter summaries. */
export function GovernanceCountBadge({
  count,
  className,
}: {
  count: number;
  className?: string;
}) {
  return (
    <span
      className={cn(
        "inline-flex h-5 min-w-5 items-center justify-center rounded-md bg-muted px-1.5 text-caption font-medium tabular-nums text-muted-foreground",
        className,
      )}
    >
      {count}
    </span>
  );
}
