"use client";

import type { ComponentProps, ReactNode } from "react";
import {
  BookOpenText,
  Bot,
  ExternalLink,
  Eye,
  Package,
  type IconComponent,
} from "@delegora/ui/icons";
import { cn } from "@delegora/ui/lib/utils";
import type { HubItemKind, HubSourceType } from "@delegora/core/hub";
import { useT } from "../i18n";
import { PAGE_GUTTER } from "../layout/page-header";
import { safeSourceLink } from "./hub-source-meta";

/**
 * Shared content column width for Hub list and item pages: fills standard
 * desktop viewports without leaving an empty void on the right, and centres
 * cleanly on ultrawide monitors. Both the tab strip and every tab body read
 * this constant so their edges always align.
 */
export const HUB_CONTAINER = "mx-auto w-full max-w-6xl";

/**
 * Shared tab-trigger geometry across Hub list and item pages so tabs sit on
 * one steady horizontal track.
 */
export const HUB_TAB_TRIGGER_CLASS =
  "h-10 flex-none rounded-none px-2.5 text-label font-medium text-muted-foreground hover:text-foreground data-active:text-foreground";

/** Standard scrollable body wrapper inside Hub tab panels. */
export function HubTabBody({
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
        HUB_CONTAINER,
        "@container flex flex-col gap-5 py-6 pb-[calc(2rem+var(--chat-launcher-clearance))]",
        className,
      )}
    >
      {children}
    </div>
  );
}

/**
 * Bounded card surface for Hub toolbars, grids, tables, activity feeds, and
 * item sections. Keeps consistent radius, hairline border, and subtle
 * elevation across light and dark themes.
 */
export function HubCard({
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
 * optional icon, count or status badge, readable description, and right-aligned
 * action slot.
 */
export function HubSection({
  headingId,
  ariaLabel,
  title,
  description,
  icon: Icon,
  count,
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
  count?: number;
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
                {count !== undefined ? <HubCountBadge count={count} /> : null}
                {badge}
              </div>
            ) : null}
            {description ? (
              <p className="min-w-0 break-words text-label leading-relaxed text-muted-foreground">
                {description}
              </p>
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

/** Quiet banner informing members without edit/manage permission that controls are read-only. */
export function HubReadOnlyBanner({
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
      <p className="min-w-0 flex-1 break-words leading-relaxed">{children}</p>
    </div>
  );
}

export type HubTone = "neutral" | "brand" | "success" | "warning" | "destructive" | "info";

const DOT_TONE: Record<HubTone, string> = {
  neutral: "bg-muted-foreground",
  brand: "bg-brand",
  success: "bg-success",
  warning: "bg-warning",
  destructive: "bg-destructive",
  info: "bg-info",
};

const ICON_TONE: Record<HubTone, string> = {
  neutral: "text-muted-foreground",
  brand: "text-brand",
  success: "text-success",
  warning: "text-warning",
  destructive: "text-destructive",
  info: "text-info",
};

const PILL_TONE: Record<HubTone, string> = {
  neutral: "border-surface-border bg-muted/60 text-muted-foreground",
  brand: "border-brand/25 bg-brand/10 text-brand",
  success: "border-success/30 bg-success/10 text-foreground",
  warning: "border-warning/40 bg-warning/15 text-foreground",
  destructive: "border-destructive/30 bg-destructive/10 text-destructive",
  info: "border-info/30 bg-info/10 text-foreground",
};

/**
 * Readable status, kind, or origin pill with an optional semantic dot or icon.
 * Keeps AA foreground contrast on warning/info/success tints in both light and
 * dark themes.
 */
export function HubStatusPill({
  tone = "neutral",
  dot = false,
  icon: Icon,
  children,
  className,
  ...props
}: ComponentProps<"span"> & {
  tone?: HubTone;
  dot?: boolean;
  icon?: IconComponent;
}) {
  return (
    <span
      className={cn(
        "inline-flex w-fit max-w-full shrink-0 items-center gap-1.5 rounded-md border px-2 py-0.5 text-caption font-medium",
        PILL_TONE[tone],
        className,
      )}
      {...props}
    >
      {dot ? (
        <span aria-hidden="true" className={cn("size-1.5 shrink-0 rounded-full", DOT_TONE[tone])} />
      ) : null}
      {Icon ? <Icon aria-hidden="true" className={cn("size-3 shrink-0", ICON_TONE[tone])} /> : null}
      <span className="min-w-0 break-words">{children}</span>
    </span>
  );
}

/** Compact count badge for section headers, tabs, and filter summaries. */
export function HubCountBadge({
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

export function hubKindIcon(kind: HubItemKind): IconComponent {
  if (kind === "skill") return BookOpenText;
  if (kind === "agent") return Bot;
  return Package;
}

/** Square icon mark for a Hub item in list rows, catalog cards, and the item header. */
export function HubKindIconTile({
  kind,
  size = "md",
  className,
}: {
  kind: HubItemKind;
  size?: "sm" | "md" | "lg";
  className?: string;
}) {
  const Icon = hubKindIcon(kind);
  return (
    <div
      className={cn(
        "flex shrink-0 items-center justify-center border transition-colors motion-reduce:transition-none",
        size === "sm" && "size-8 rounded-lg",
        size === "md" && "size-9 rounded-lg",
        size === "lg" && "size-11 rounded-xl sm:size-12",
        kind === "plugin"
          ? "border-brand/25 bg-brand/10 text-brand"
          : "border-surface-border bg-muted/40 text-muted-foreground group-hover:text-foreground",
        className,
      )}
    >
      <Icon
        aria-hidden="true"
        className={cn(size === "lg" ? "size-5" : "size-4")}
      />
    </div>
  );
}

/** Consistent kind pill shared across the list, catalog grid, and item header. */
export function HubKindBadge({
  kind,
  className,
}: {
  kind: HubItemKind;
  className?: string;
}) {
  const { t } = useT("hub");
  const Icon = hubKindIcon(kind);
  return (
    <HubStatusPill
      tone={kind === "plugin" ? "brand" : "neutral"}
      icon={Icon}
      className={cn(kind !== "plugin" && "text-foreground", className)}
    >
      {t(($) => $.kind_singular[kind])}
    </HubStatusPill>
  );
}

/** Source tag shared by Hub rows, cards, and item headers. Links out when the source has a safe web URL. */
export function HubSourceBadge({
  source,
  sourceUrl,
  className,
}: {
  source: HubSourceType;
  sourceUrl: string | null;
  className?: string;
}) {
  const { t } = useT("hub");
  const label = t(($) => $.source_types[source]);
  const link = sourceUrl ? safeSourceLink(sourceUrl) : null;
  const baseClass = cn(
    "inline-flex max-w-full items-center gap-1 rounded-md border border-surface-border bg-muted/40 px-2 py-0.5 text-caption text-muted-foreground transition-colors motion-reduce:transition-none",
    className,
  );
  if (link) {
    return (
      <a
        href={link}
        target="_blank"
        rel="noreferrer noopener"
        title={t(($) => $.open_source)}
        className={cn(
          baseClass,
          "outline-none hover:border-foreground/20 hover:bg-surface-hover hover:text-foreground focus-visible:outline-solid focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring",
        )}
      >
        <span className="min-w-0 truncate">{label}</span>
        <ExternalLink className="size-3 shrink-0 text-faint-foreground" aria-hidden="true" />
      </a>
    );
  }
  return (
    <span className={baseClass}>
      <span className="min-w-0 truncate">{label}</span>
    </span>
  );
}
