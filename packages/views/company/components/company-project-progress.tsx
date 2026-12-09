"use client";

import { useMemo, useState } from "react";
import type { Project, ProjectStatus, Squad } from "@delegora/core/types";
import type { ProjectProgressScopePreference, ProjectProgressStatusFilter } from "@delegora/core/company";
import { PROJECT_STATUS_ORDER } from "@delegora/core/projects/config";
import { isProjectArchived } from "@delegora/core/projects";
import { Button } from "@delegora/ui/components/ui/button";
import { Skeleton } from "@delegora/ui/components/ui/skeleton";
import { TruncatedTooltip } from "@delegora/ui/components/common/truncated-tooltip";
import { ArrowUpRight, Calendar, CalendarClock, ChevronRight, FolderKanban, Users } from "@delegora/ui/icons";
import { cn } from "@delegora/ui/lib/utils";
import { Segmented } from "../../dashboard/components/dashboard-shared";
import { PanelDisclosure } from "../../layout/panel-nav";
import { AppLink, useOptionalNavigation } from "../../navigation";
import { useLocale, useT } from "../../i18n";
import {
  projectProgressRows,
  projectStats,
  resolveProjectProgressScope,
  type ProjectProgressRow,
} from "../lib/company-insights";
import { Card, Empty, StackedBar, StatusPill, type StatusTone } from "./company-insights-parts";

const INITIAL_VISIBLE = 8;

const PROJECT_STATUS_BAR: Record<ProjectStatus, string> = {
  planned: "bg-chart-4",
  in_progress: "bg-chart-1",
  paused: "bg-warning",
  completed: "bg-success",
  cancelled: "bg-muted-foreground/40",
};

const PROJECT_STATUS_TONE: Record<ProjectStatus, StatusTone> = {
  planned: "neutral",
  in_progress: "info",
  paused: "warning",
  completed: "success",
  cancelled: "neutral",
};

function formatDueDate(date: string, locale: string): string {
  const ts = Date.parse(`${date}T00:00:00Z`);
  if (Number.isNaN(ts)) return date;
  return new Intl.DateTimeFormat(locale, { month: "short", day: "numeric", timeZone: "UTC" }).format(ts);
}

/**
 * Per-project progress overview for the org chart: shows status distribution,
 * aggregate completion, and individual progress bars with done/total issue
 * counts and readable status badges for every live project in scope.
 */
export function CompanyProjectProgress({
  departmentProjects,
  allProjects,
  squads,
  hasDepartment,
  isPending,
  now,
  statusLabels,
  projectHref,
  scopePreference,
  onScopeChange,
  statusFilter,
  onStatusFilterChange,
}: {
  departmentProjects: readonly Project[];
  allProjects: readonly Project[];
  squads: readonly Pick<Squad, "id" | "name">[];
  hasDepartment: boolean;
  isPending: boolean;
  now: Date;
  statusLabels: Record<ProjectStatus, string>;
  projectHref?: (projectId: string) => string;
  scopePreference: ProjectProgressScopePreference;
  onScopeChange: (scope: ProjectProgressScopePreference) => void;
  statusFilter: ProjectProgressStatusFilter;
  onStatusFilterChange: (status: ProjectProgressStatusFilter) => void;
}) {
  const { t } = useT("company");
  const locale = useLocale();
  const navigation = useOptionalNavigation();
  const [expanded, setExpanded] = useState(false);

  const liveAll = useMemo(() => allProjects.filter((p) => !isProjectArchived(p)), [allProjects]);
  const liveDept = useMemo(() => departmentProjects.filter((p) => !isProjectArchived(p)), [departmentProjects]);

  const effectiveScope = resolveProjectProgressScope(hasDepartment, liveDept.length, liveAll.length, scopePreference);
  const activeProjects = effectiveScope === "department" ? liveDept : liveAll;

  const summary = useMemo(() => projectStats(activeProjects, now), [activeProjects, now]);
  const rows = useMemo(() => projectProgressRows(activeProjects, squads, now), [activeProjects, squads, now]);

  const presentStatuses = useMemo(
    () => PROJECT_STATUS_ORDER.filter((status) => (summary.byStatus.find((s) => s.status === status)?.count ?? 0) > 0),
    [summary.byStatus],
  );
  const activeStatusFilter: ProjectProgressStatusFilter =
    statusFilter === "all" || presentStatuses.includes(statusFilter) ? statusFilter : "all";

  const filteredRows = useMemo(
    () => (activeStatusFilter === "all" ? rows : rows.filter((row) => row.status === activeStatusFilter)),
    [rows, activeStatusFilter],
  );

  const visibleRows = filteredRows.slice(0, INITIAL_VISIBLE);
  const overflowRows = filteredRows.slice(INITIAL_VISIBLE);
  const showScopeSwitch = hasDepartment && liveAll.length > liveDept.length;
  const canNavigate = !!navigation && !!projectHref;

  return (
    <Card
      title={t(($) => $.insights_project_progress)}
      icon={<FolderKanban />}
      count={isPending ? undefined : summary.total}
      action={
        showScopeSwitch ? (
          <Segmented
            label={t(($) => $.insights_project_progress_scope_label)}
            value={effectiveScope}
            onChange={(next) => {
              setExpanded(false);
              onScopeChange(next);
            }}
            options={[
              {
                value: "department" as const,
                label: t(($) => $.insights_project_progress_scope_department, { count: liveDept.length }),
              },
              {
                value: "company" as const,
                label: t(($) => $.insights_project_progress_scope_company, { count: liveAll.length }),
              },
            ]}
          />
        ) : null
      }
      className="@3xl:col-span-2"
    >
      {isPending ? (
        <div className="flex flex-col gap-3">
          <Skeleton className="h-2.5 w-full rounded-full" />
          <div className="flex flex-col gap-2">
            <Skeleton className="h-16 w-full rounded-lg" />
            <Skeleton className="h-16 w-full rounded-lg" />
            <Skeleton className="h-16 w-full rounded-lg" />
          </div>
        </div>
      ) : summary.total === 0 ? (
        <Empty icon={<FolderKanban />}>{t(($) => $.insights_projects_empty)}</Empty>
      ) : (
        <div className="flex flex-col gap-4">
          <div className="grid gap-4 rounded-lg border border-border/60 bg-page-canvas/60 p-3.5 @2xl:grid-cols-[minmax(0,1.25fr)_minmax(0,1fr)]">
            <StackedBar
              segments={summary.byStatus.map(({ status, count }) => ({
                key: status,
                label: statusLabels[status],
                count,
                className: PROJECT_STATUS_BAR[status],
              }))}
            />
            <div className="flex flex-col justify-center gap-2 border-t border-border/60 pt-3 @2xl:border-t-0 @2xl:border-l @2xl:pt-0 @2xl:pl-4">
              <div className="flex flex-wrap items-baseline justify-between gap-2">
                <span className="text-caption font-medium text-muted-foreground">
                  {t(($) => $.insights_projects_completion)}
                </span>
                <span className="text-caption tabular-nums text-muted-foreground">
                  {t(($) => $.insights_projects_done_of, { done: summary.done, total: summary.issues })}
                </span>
              </div>
              <div className="flex items-center gap-2.5">
                <div className="h-2 min-w-0 flex-1 overflow-hidden rounded-full bg-muted">
                  <div
                    className="h-full rounded-full bg-chart-1 transition-[width] duration-200 ease-[cubic-bezier(0.23,1,0.32,1)] motion-reduce:transition-none"
                    style={{ width: `${Math.round(summary.completion * 100)}%` }}
                  />
                </div>
                <span className="shrink-0 text-label font-semibold tabular-nums text-foreground">
                  {`${Math.round(summary.completion * 100)}%`}
                </span>
              </div>
              {summary.overdue > 0 ? (
                <p className="inline-flex items-center gap-1 text-caption font-medium text-destructive">
                  <CalendarClock aria-hidden="true" className="size-3.5 shrink-0" />
                  {t(($) => $.insights_projects_overdue, { overdue: summary.overdue })}
                </p>
              ) : null}
            </div>
          </div>

          {presentStatuses.length > 1 ? (
            <div
              role="group"
              aria-label={t(($) => $.insights_project_progress_filter_label)}
              className="flex flex-wrap items-center gap-1.5"
            >
              <FilterChip
                active={activeStatusFilter === "all"}
                count={rows.length}
                onClick={() => {
                  setExpanded(false);
                  onStatusFilterChange("all");
                }}
              >
                {t(($) => $.insights_project_progress_filter_all)}
              </FilterChip>
              {presentStatuses.map((status) => {
                const count = summary.byStatus.find((s) => s.status === status)?.count ?? 0;
                return (
                  <FilterChip
                    key={status}
                    active={activeStatusFilter === status}
                    count={count}
                    dotClassName={PROJECT_STATUS_BAR[status]}
                    onClick={() => {
                      setExpanded(false);
                      onStatusFilterChange(status);
                    }}
                  >
                    {statusLabels[status]}
                  </FilterChip>
                );
              })}
            </div>
          ) : null}

          {filteredRows.length === 0 ? (
            <Empty icon={<FolderKanban />}>{t(($) => $.insights_project_progress_empty_filtered)}</Empty>
          ) : (
            <div className="flex flex-col gap-2">
              <ul className="flex flex-col gap-2">
                {visibleRows.map((row) => (
                  <ProjectProgressItem
                    key={row.id}
                    row={row}
                    statusLabel={statusLabels[row.status]}
                    href={canNavigate ? projectHref(row.id) : undefined}
                    locale={locale}
                  />
                ))}
              </ul>

              {overflowRows.length > 0 ? (
                <>
                  <PanelDisclosure open={expanded}>
                    <ul className="flex flex-col gap-2">
                      {overflowRows.map((row) => (
                        <ProjectProgressItem
                          key={row.id}
                          row={row}
                          statusLabel={statusLabels[row.status]}
                          href={canNavigate ? projectHref(row.id) : undefined}
                          locale={locale}
                        />
                      ))}
                    </ul>
                  </PanelDisclosure>
                  <div className="pt-1">
                    <Button
                      type="button"
                      variant="ghost"
                      size="sm"
                      aria-expanded={expanded}
                      onClick={() => setExpanded((open) => !open)}
                      className="text-muted-foreground hover:text-foreground"
                    >
                      <ChevronRight
                        aria-hidden="true"
                        className={cn(
                          "size-3.5 transition-[rotate] duration-150 ease-[cubic-bezier(0.23,1,0.32,1)] motion-reduce:transition-none",
                          expanded && "rotate-90",
                        )}
                      />
                      {expanded
                        ? t(($) => $.insights_project_progress_show_less)
                        : t(($) => $.insights_project_progress_show_all, { count: filteredRows.length })}
                    </Button>
                  </div>
                </>
              ) : null}
            </div>
          )}
        </div>
      )}
    </Card>
  );
}

function FilterChip({
  active,
  count,
  dotClassName,
  onClick,
  children,
}: {
  active: boolean;
  count: number;
  dotClassName?: string;
  onClick: () => void;
  children: React.ReactNode;
}) {
  return (
    <button
      type="button"
      aria-pressed={active}
      onClick={onClick}
      className={cn(
        "inline-flex items-center gap-1.5 rounded-md border px-2 py-1 text-caption font-medium transition-colors outline-none focus-visible:outline-2 focus-visible:outline-solid focus-visible:outline-ring motion-reduce:transition-none",
        active
          ? "border-brand/30 bg-surface-selected text-surface-selected-foreground hover:bg-surface-selected"
          : "border-border/70 bg-transparent text-muted-foreground hover:bg-surface-hover hover:text-foreground",
      )}
    >
      {dotClassName ? <span aria-hidden="true" className={cn("size-1.5 rounded-full", dotClassName)} /> : null}
      <span>{children}</span>
      <span className="text-micro tabular-nums opacity-75">{count}</span>
    </button>
  );
}

function ProjectProgressItem({
  row,
  statusLabel,
  href,
  locale,
}: {
  row: ProjectProgressRow;
  statusLabel: string;
  href?: string;
  locale: string;
}) {
  const { t } = useT("company");
  const completedWidth = row.total > 0 ? (row.completed / row.total) * 100 : 0;
  const startedWidth = row.total > 0 ? (row.started / row.total) * 100 : 0;
  const squadSummary = row.squadNames.join(", ");

  const inner = (
    <div className="flex min-w-0 flex-col gap-2">
      <div className="flex flex-wrap items-center justify-between gap-x-3 gap-y-1.5">
        <div className="flex min-w-0 flex-1 items-center gap-2">
          <span
            aria-hidden="true"
            className="flex size-6 shrink-0 items-center justify-center rounded-md bg-muted text-muted-foreground"
          >
            {row.icon ? (
              <span className="text-caption leading-none">{row.icon}</span>
            ) : (
              <FolderKanban className="size-3.5" />
            )}
          </span>
          <TruncatedTooltip content={row.title}>
            <span className="min-w-0 truncate text-label font-medium text-foreground">{row.title}</span>
          </TruncatedTooltip>
          <StatusPill tone={PROJECT_STATUS_TONE[row.status]}>{statusLabel}</StatusPill>
          {row.overdue ? (
            <StatusPill tone="danger">{t(($) => $.insights_project_progress_overdue)}</StatusPill>
          ) : null}
        </div>

        <div className="flex shrink-0 items-center gap-2.5 tabular-nums">
          <span className="text-caption text-muted-foreground">
            {row.total > 0
              ? t(($) => $.insights_project_progress_done_ratio, { done: row.completed, total: row.total })
              : t(($) => $.insights_project_progress_no_issues)}
          </span>
          <span className="min-w-9 text-right text-label font-semibold text-foreground">{`${row.percent}%`}</span>
          {href ? (
            <ArrowUpRight
              aria-hidden="true"
              className="size-3.5 text-faint-foreground transition-colors group-hover/project:text-foreground motion-reduce:transition-none"
            />
          ) : null}
        </div>
      </div>

      <div
        className="flex h-1.5 w-full overflow-hidden rounded-full bg-muted"
        role="progressbar"
        aria-label={row.title}
        aria-valuenow={row.percent}
        aria-valuemin={0}
        aria-valuemax={100}
      >
        {completedWidth > 0 ? (
          <div
            className={cn(
              "h-full transition-[width] duration-200 ease-[cubic-bezier(0.23,1,0.32,1)] motion-reduce:transition-none",
              row.status === "completed" || row.percent === 100 ? "bg-success" : "bg-chart-1",
            )}
            style={{ width: `${completedWidth}%` }}
          />
        ) : null}
        {startedWidth > 0 ? (
          <div
            className="h-full bg-warning/75 transition-[width] duration-200 ease-[cubic-bezier(0.23,1,0.32,1)] motion-reduce:transition-none"
            style={{ width: `${startedWidth}%` }}
          />
        ) : null}
      </div>

      {squadSummary || row.dueDate ? (
        <div className="flex flex-wrap items-center gap-x-3 gap-y-1 text-micro text-muted-foreground">
          {squadSummary ? (
            <TruncatedTooltip content={squadSummary}>
              <span className="inline-flex min-w-0 max-w-64 items-center gap-1 truncate">
                <Users aria-hidden="true" className="size-3 shrink-0 text-faint-foreground" />
                <span className="truncate">{squadSummary}</span>
              </span>
            </TruncatedTooltip>
          ) : null}
          {row.dueDate ? (
            <span
              className={cn(
                "inline-flex shrink-0 items-center gap-1 tabular-nums",
                row.overdue && "font-medium text-destructive",
              )}
            >
              <Calendar aria-hidden="true" className="size-3 shrink-0" />
              {formatDueDate(row.dueDate, locale)}
            </span>
          ) : null}
        </div>
      ) : null}
    </div>
  );

  const rowClassName =
    "group/project block rounded-lg border border-border/60 bg-page-canvas/50 px-3.5 py-2.5 transition-colors hover:border-surface-border hover:bg-surface-hover/70 outline-none focus-visible:outline-2 focus-visible:outline-solid focus-visible:outline-ring motion-reduce:transition-none";

  return (
    <li>
      {href ? (
        <AppLink href={href} newTabTitle={row.title} className={rowClassName}>
          {inner}
        </AppLink>
      ) : (
        <div className="rounded-lg border border-border/60 bg-page-canvas/50 px-3.5 py-2.5">{inner}</div>
      )}
    </li>
  );
}
