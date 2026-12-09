"use client";

import { useMemo } from "react";
import { useQueries, useQuery } from "@tanstack/react-query";
import { useWorkspaceId } from "@delegora/core/hooks";
import type { Agent, AgentStatus, ProjectStatus, Squad } from "@delegora/core/types";
import { isProjectArchived } from "@delegora/core/projects";
import { projectListOptions } from "@delegora/core/projects/queries";
import {
  attentionBudgetOptions,
  budgetPace,
  budgetsOptions,
  type Budget,
  type BudgetState,
} from "@delegora/core/governance";
import {
  COMPANY_INSIGHTS_RANGES,
  digestOptions,
  projectSquadIds,
  useCompanyInsightsStore,
} from "@delegora/core/company";
import {
  dashboardAgentRunTimeOptions,
  dashboardFailuresDailyOptions,
  dashboardRunTimeDailyOptions,
  dashboardUsageByAgentOptions,
  dashboardUsageDailyOptions,
} from "@delegora/core/dashboard";
import { NumberFlow } from "@delegora/ui/components/ui/number-flow";
import { TruncatedTooltip } from "@delegora/ui/components/common/truncated-tooltip";
import {
  Activity,
  AlertCircle,
  AlertTriangle,
  Ban,
  BarChart3,
  Bot,
  Building2,
  CheckCircle2,
  CircleDot,
  Clock,
  Coins,
  FolderKanban,
  Gauge,
  Hourglass,
  Layers,
  Target,
  Users,
  Workflow,
} from "@delegora/ui/icons";
import { cn } from "@delegora/ui/lib/utils";
import { useViewingTimezone } from "../../common/use-viewing-timezone";
import { DailyCostChart, DailyErrorsChart, DailyTasksChart } from "../../runtimes/components/charts";
import {
  aggregateAgentTokens,
  aggregateDailyCost,
  aggregateDailyErrors,
  aggregateDailyTasks,
  formatDuration,
} from "../../dashboard/utils";
import { Segmented } from "../../dashboard/components/dashboard-shared";
import { useT } from "../../i18n";
import { UNSEATED_DEPARTMENT } from "../lib/company-selection";
import {
  budgetTotals,
  budgetUsed,
  budgetsInScope,
  microsToUsd,
  pipelineSummary,
  projectStats,
  rollUpCost,
  runStats,
  runStatsBySquad,
  workHealth,
  inScope,
  type InsightScope,
} from "../lib/company-insights";
import {
  Card,
  CostBars,
  CostTable,
  Empty,
  Kpi,
  StackedBar,
  StatusPill,
  formatUsd,
  percent,
  type StatusTone,
} from "./company-insights-parts";
import { CompanyProjectProgress } from "./company-project-progress";

interface Department {
  id: string;
  name: string;
  squads: Squad[];
}

/** The digest looks back at most 35 days, so its work-health figures cap there. */
const DIGEST_MAX_DAYS = 35;
/** Projects whose own spend is fetched; each costs one request, so the busiest are enough for a ranking. */
const PROJECT_COST_LIMIT = 8;
const TOP_ROWS = 8;

const AGENT_STATUS_ORDER: AgentStatus[] = ["working", "idle", "blocked", "error", "offline"];
const AGENT_STATUS_BAR: Record<AgentStatus, string> = {
  working: "bg-chart-1",
  idle: "bg-chart-4",
  blocked: "bg-warning",
  error: "bg-destructive",
  offline: "bg-muted-foreground/40",
};

const BUDGET_STATE_TONE: Record<BudgetState, StatusTone> = {
  ok: "success",
  soft: "warning",
  hard: "danger",
  unknown: "neutral",
};

const CONFIDENCE_TONE: Record<string, StatusTone> = {
  on_track: "success",
  at_risk: "warning",
  off_track: "danger",
};

function useLabels() {
  const { t } = useT("company");
  return {
    project: {
      planned: t(($) => $.insights_project_status_planned),
      in_progress: t(($) => $.insights_project_status_in_progress),
      paused: t(($) => $.insights_project_status_paused),
      completed: t(($) => $.insights_project_status_completed),
      cancelled: t(($) => $.insights_project_status_cancelled),
    } satisfies Record<ProjectStatus, string>,
    agent: {
      working: t(($) => $.insights_agent_status_working),
      idle: t(($) => $.insights_agent_status_idle),
      blocked: t(($) => $.insights_agent_status_blocked),
      error: t(($) => $.insights_agent_status_error),
      offline: t(($) => $.insights_agent_status_offline),
    } satisfies Record<AgentStatus, string>,
    scope: {
      company: t(($) => $.insights_budget_scope_company),
      floor: t(($) => $.insights_budget_scope_floor),
      squad: t(($) => $.insights_budget_scope_squad),
      initiative: t(($) => $.insights_budget_scope_initiative),
    } satisfies Record<Budget["scope_type"], string>,
    period: {
      week: t(($) => $.insights_budget_period_week),
      month: t(($) => $.insights_budget_period_month),
      quarter: t(($) => $.insights_budget_period_quarter),
    } satisfies Record<Budget["period"], string>,
    state: {
      ok: t(($) => $.insights_budget_state_ok),
      soft: t(($) => $.insights_budget_state_soft),
      hard: t(($) => $.insights_budget_state_hard),
      unknown: t(($) => $.insights_budget_state_unknown),
    } satisfies Record<BudgetState, string>,
    confidence: {
      on_track: t(($) => $.insights_goal_on_track),
      at_risk: t(($) => $.insights_goal_at_risk),
      off_track: t(($) => $.insights_goal_off_track),
    } as Record<string, string>,
  };
}

/**
 * The picture for the person running the company, or for one department when
 * `department` is given: how projects and issues stand, what the agents have
 * cost and where, how reliable their runs are, and how the budgets are holding.
 * Everything is read from the dashboard, project, digest and budget queries the
 * app already has, so no figure here is a second source of truth. Series the
 * server only keeps company-wide (daily charts) are shown at company level only.
 */
export function CompanyInsights({
  departments,
  squads,
  agents,
  department,
  onSelectSquad,
  projectHref,
}: {
  departments: Department[];
  squads: Squad[];
  agents: Agent[];
  department: Department | null;
  onSelectSquad?: (squad: Squad) => void;
  projectHref?: (projectId: string) => string;
}) {
  const { t } = useT("company");
  const wsId = useWorkspaceId();
  const tz = useViewingTimezone();
  const labels = useLabels();
  const days = useCompanyInsightsStore((s) => s.days);
  const setDays = useCompanyInsightsStore((s) => s.setDays);
  const projectScope = useCompanyInsightsStore((s) => s.projectScope);
  const setProjectScope = useCompanyInsightsStore((s) => s.setProjectScope);
  const projectStatusFilter = useCompanyInsightsStore((s) => s.projectStatusFilter);
  const setProjectStatusFilter = useCompanyInsightsStore((s) => s.setProjectStatusFilter);
  const now = useMemo(() => new Date(), []);

  const scope = useMemo<InsightScope>(
    () => ({
      departmentId: department?.id ?? null,
      squadIds: new Set((department ? department.squads : squads).map((s) => s.id)),
    }),
    [department, squads],
  );
  const scopedSquads = department ? department.squads : squads;
  const squadById = useMemo(() => new Map(squads.map((squad) => [squad.id, squad])), [squads]);
  const scopedAgents = useMemo(
    () => (department ? agents.filter((a) => inScope(scope, a.home_squad_id)) : agents),
    [department, agents, scope],
  );
  const agentIds = useMemo(() => new Set(scopedAgents.map((a) => a.id)), [scopedAgents]);

  const digestDays = Math.min(days, DIGEST_MAX_DAYS);
  const since = useMemo(() => new Date(now.getTime() - digestDays * 86_400_000).toISOString(), [now, digestDays]);

  const { data: allProjects = [], isPending: projectsPending } = useQuery(projectListOptions(wsId));
  const { data: budgetList } = useQuery(budgetsOptions(wsId));
  const { data: digest } = useQuery(digestOptions(wsId, { since }));
  const { data: attention } = useQuery(attentionBudgetOptions(wsId));
  const { data: byAgent = [], isPending: costPending } = useQuery(dashboardUsageByAgentOptions(wsId, days, null, tz, null));
  const { data: runTime = [] } = useQuery(dashboardAgentRunTimeOptions(wsId, days, null, tz, null));
  const companyWide = department === null;
  const { data: daily = [] } = useQuery({
    ...dashboardUsageDailyOptions(wsId, days, null, tz, null),
    enabled: companyWide && !!wsId,
  });
  const { data: runTimeDaily = [] } = useQuery({
    ...dashboardRunTimeDailyOptions(wsId, days, null, tz, null),
    enabled: companyWide && !!wsId,
  });
  const { data: failuresDaily = [] } = useQuery({
    ...dashboardFailuresDailyOptions(wsId, days, null, tz, null),
    enabled: companyWide && !!wsId,
  });

  const liveProjects = useMemo(() => allProjects.filter((p) => !isProjectArchived(p)), [allProjects]);
  const projects = useMemo(
    () => (department ? liveProjects.filter((p) => projectSquadIds(p).some((id) => inScope(scope, id))) : liveProjects),
    [department, liveProjects, scope],
  );
  const projectIds = useMemo(() => new Set(projects.map((p) => p.id)), [projects]);
  const budgets = useMemo(() => budgetsInScope(budgetList?.budgets ?? [], scope, projectIds), [budgetList, scope, projectIds]);

  const projectSummary = useMemo(() => projectStats(projects, now), [projects, now]);
  const costProjects = useMemo(
    () =>
      projects
        .filter((project) => project.status === "in_progress")
        .toSorted((a, b) => b.updated_at.localeCompare(a.updated_at))
        .slice(0, PROJECT_COST_LIMIT),
    [projects],
  );
  const projectCosts = useQueries({
    queries: costProjects.map((project) => dashboardUsageByAgentOptions(wsId, days, project.id, tz, null)),
  });
  const projectCostLines = useMemo(
    () =>
      costProjects
        .map((project, index) => ({
          id: project.id,
          name: project.title,
          cost: aggregateAgentTokens(projectCosts[index]?.data ?? []).reduce((sum, row) => sum + row.cost, 0),
        }))
        .filter((line) => line.cost > 0)
        .toSorted((a, b) => b.cost - a.cost),
    [costProjects, projectCosts],
  );

  const rollup = useMemo(
    () =>
      rollUpCost({
        usage: department ? byAgent.filter((row) => agentIds.has(row.agent_id)) : byAgent,
        agents,
        squads,
        departments: departments.map((d) => ({ id: d.id, name: d.name })),
        unseatedName: t(($) => $.unseated),
      }),
    [byAgent, agentIds, department, agents, squads, departments, t],
  );
  const dailyCost = useMemo(() => aggregateDailyCost(daily), [daily]);
  const dailyTasks = useMemo(() => aggregateDailyTasks(runTimeDaily), [runTimeDaily]);
  const dailyErrors = useMemo(() => aggregateDailyErrors(failuresDaily), [failuresDaily]);
  const attributed = rollup.byDepartment.reduce((sum, line) => sum + line.cost, 0);
  const unattributed = department ? 0 : Math.max(0, rollup.total - attributed);

  const runs = useMemo(() => runStats(runTime, department ? agentIds : null), [runTime, department, agentIds]);
  const squadRuns = useMemo(
    () => runStatsBySquad(runTime, agents, scopedSquads),
    [runTime, agents, scopedSquads],
  );
  const squadCostById = useMemo(() => new Map(rollup.bySquad.map((s) => [s.id, s.cost])), [rollup]);
  const costPerRun = runs.runs > 0 ? rollup.total / runs.runs : null;

  const health = useMemo(
    () => workHealth(digest?.squads ?? [], digest?.quiet?.squads ?? [], scopedSquads, scope),
    [digest, scopedSquads, scope],
  );
  const pipeline = useMemo(() => pipelineSummary(digest?.pipeline ?? [], scope), [digest, scope]);
  const goals = useMemo(
    () =>
      (digest?.goals ?? []).filter((goal) => {
        if (goal.scope_type === "company") return department === null;
        if (goal.scope_type === "floor") return department === null || goal.scope_id === department.id;
        if (goal.scope_type === "squad") return inScope(scope, goal.scope_id);
        return department === null;
      }),
    [digest, department, scope],
  );
  const overdue = useMemo(
    () => (digest?.overdue_requests ?? []).filter((r) => inScope(scope, r.squad_id)),
    [digest, scope],
  );
  // A system question has no squad: it belongs to the company view, not to one department.
  const queuedAsks = useMemo(
    () =>
      (digest?.queued_asks ?? []).filter((a) => (a.squad_id ? inScope(scope, a.squad_id) : department === null)),
    [digest, department, scope],
  );

  const totals = useMemo(() => budgetTotals(budgets), [budgets]);
  const budgetLimit = department
    ? budgets.reduce((sum, b) => sum + (b.status === "active" ? b.limit_micros : 0), 0)
    : totals.companyLimit;
  const budgetSpent = department
    ? budgets.reduce((sum, b) => sum + (b.status === "active" ? b.spent_micros : 0), 0)
    : totals.companySpent;
  const budgetShare = budgetLimit > 0 ? budgetSpent / budgetLimit : null;
  const budgetHasHard = budgets.some((b) => b.state === "hard");
  const budgetHasSoft = budgets.some((b) => b.state === "soft");

  const agentStatusCounts = useMemo(() => {
    const counts = new Map<AgentStatus, number>();
    for (const agent of scopedAgents) counts.set(agent.status, (counts.get(agent.status) ?? 0) + 1);
    return AGENT_STATUS_ORDER.map((status) => ({ status, count: counts.get(status) ?? 0 }));
  }, [scopedAgents]);

  const scopeName = useMemo(() => {
    const names = new Map<string, string>();
    for (const d of departments) names.set(d.id, d.name);
    for (const squad of squads) names.set(squad.id, squad.name);
    for (const project of allProjects) names.set(project.id, project.title);
    return names;
  }, [departments, squads, allProjects]);

  const duration = (seconds: number) => formatDuration(seconds, t(($) => $.insights_under_a_minute));
  const successShare = (rate: number | null) => (rate === null ? "—" : percent(rate));
  const heading = department ? department.name : t(($) => $.insights_title);
  const seatedDepartmentCount = departments.filter((d) => d.id !== UNSEATED_DEPARTMENT).length;
  const activeProjectCount = projectSummary.byStatus.find((s) => s.status === "in_progress")?.count ?? 0;

  return (
    <div className="flex flex-col gap-5">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div className="flex min-w-0 items-center gap-2.5">
          <span
            aria-hidden="true"
            className="flex size-8 shrink-0 items-center justify-center rounded-lg border border-surface-border bg-surface text-muted-foreground shadow-(--surface-shadow)"
          >
            {department?.id === UNSEATED_DEPARTMENT ? (
              <Layers className="size-4" />
            ) : (
              <Building2 className="size-4" />
            )}
          </span>
          <TruncatedTooltip content={heading}>
            <h2 className="min-w-0 truncate text-title font-semibold tracking-tight text-foreground">{heading}</h2>
          </TruncatedTooltip>
        </div>

        <Segmented
          label={t(($) => $.insights_range)}
          value={days}
          onChange={setDays}
          options={COMPANY_INSIGHTS_RANGES.map((range) => ({
            value: range,
            label: t(($) => $.insights_days, { days: range }),
          }))}
        />
      </div>

      {/* Executive KPI overview: structure, spend/budget, and work delivery in balanced rows with full unwrapped labels. */}
      <div className="flex flex-col gap-3">
        <dl
          className={cn(
            "grid gap-3",
            companyWide ? "grid-cols-2 @2xl:grid-cols-4" : "grid-cols-1 @sm:grid-cols-3",
          )}
        >
          {companyWide ? (
            <Kpi
              label={t(($) => $.departments)}
              value={<NumberFlow value={seatedDepartmentCount} format={{ maximumFractionDigits: 0 }} />}
              icon={<Building2 />}
            />
          ) : null}
          <Kpi
            label={t(($) => $.squads)}
            value={<NumberFlow value={scopedSquads.length} format={{ maximumFractionDigits: 0 }} />}
            icon={<Users />}
          />
          <Kpi
            label={t(($) => $.agents)}
            value={<NumberFlow value={scopedAgents.length} format={{ maximumFractionDigits: 0 }} />}
            icon={<Bot />}
          />
          <Kpi
            label={t(($) => $.insights_kpi_projects)}
            value={<NumberFlow value={projectSummary.total} format={{ maximumFractionDigits: 0 }} />}
            hint={t(($) => $.insights_kpi_projects_active, { active: activeProjectCount })}
            icon={<FolderKanban />}
          />
        </dl>

        <dl className="grid grid-cols-1 gap-3 @lg:grid-cols-2">
          <Kpi
            label={t(($) => $.insights_kpi_spend, { days })}
            value={costPending ? "…" : formatUsd(rollup.total)}
            hint={costPerRun === null ? undefined : t(($) => $.insights_kpi_cost_per_run, { amount: formatUsd(costPerRun) })}
            icon={<Coins />}
          />
          <Kpi
            label={department ? t(($) => $.insights_kpi_budget_department) : t(($) => $.insights_kpi_budget)}
            value={budgetShare === null ? "—" : percent(budgetShare)}
            hint={
              budgetShare === null
                ? department
                  ? t(($) => $.insights_kpi_budget_department_none)
                  : t(($) => $.insights_kpi_budget_none)
                : `${formatUsd(microsToUsd(budgetSpent))} / ${formatUsd(microsToUsd(budgetLimit))}`
            }
            progress={budgetShare === null ? null : budgetShare * 100}
            progressTone={budgetHasHard ? "danger" : budgetHasSoft ? "warning" : "default"}
            tone={budgetHasHard ? "danger" : budgetHasSoft ? "warning" : undefined}
            icon={<Gauge />}
          />
        </dl>

        <dl className="grid grid-cols-2 gap-3 @2xl:grid-cols-3">
          <Kpi
            label={t(($) => $.insights_kpi_done, { days: digestDays })}
            value={<NumberFlow value={health.done} format={{ maximumFractionDigits: 0 }} />}
            icon={<CheckCircle2 />}
            tone={health.done > 0 ? "success" : undefined}
          />
          <Kpi
            label={t(($) => $.insights_kpi_in_progress)}
            value={<NumberFlow value={health.inProgress} format={{ maximumFractionDigits: 0 }} />}
            icon={<CircleDot />}
            tone={health.inProgress > 0 ? "info" : undefined}
          />
          <Kpi
            label={t(($) => $.insights_kpi_blocked)}
            value={<NumberFlow value={health.blocked} format={{ maximumFractionDigits: 0 }} />}
            icon={<Ban />}
            tone={health.blocked > 0 ? "warning" : undefined}
          />
          <Kpi
            label={t(($) => $.insights_kpi_stale)}
            value={<NumberFlow value={health.stale} format={{ maximumFractionDigits: 0 }} />}
            icon={<Hourglass />}
            tone={health.stale > 0 ? "warning" : undefined}
          />
          <Kpi
            label={t(($) => $.insights_kpi_success, { days })}
            value={successShare(runs.successRate)}
            hint={t(($) => $.insights_kpi_runs, { runs: runs.runs, time: duration(runs.seconds) })}
            icon={<Activity />}
            tone={runs.successRate !== null && runs.successRate < 0.8 ? "warning" : undefined}
          />
          <Kpi
            label={t(($) => $.insights_kpi_decisions)}
            value={<NumberFlow value={health.pendingProposals} format={{ maximumFractionDigits: 0 }} />}
            icon={<Clock />}
            tone={health.pendingProposals > 0 ? "info" : undefined}
          />
        </dl>
      </div>

      {/* Main insight cards grid */}
      <div className="grid grid-cols-1 gap-4 @3xl:grid-cols-2">
        <CompanyProjectProgress
          departmentProjects={projects}
          allProjects={liveProjects}
          squads={squads}
          hasDepartment={!companyWide}
          isPending={projectsPending}
          now={now}
          statusLabels={labels.project}
          projectHref={projectHref}
          scopePreference={projectScope}
          onScopeChange={setProjectScope}
          statusFilter={projectStatusFilter}
          onStatusFilterChange={setProjectStatusFilter}
        />

        {companyWide ? (
          <Card title={t(($) => $.insights_cost_daily)} icon={<BarChart3 />} className="@3xl:col-span-2">
            {dailyCost.length === 0 ? (
              <Empty icon={<Coins />}>{t(($) => $.insights_cost_empty)}</Empty>
            ) : (
              <DailyCostChart data={dailyCost} />
            )}
          </Card>
        ) : null}

        <Card
          title={companyWide ? t(($) => $.insights_cost_departments) : t(($) => $.insights_cost_squads)}
          icon={<Coins />}
        >
          {rollup.total === 0 ? (
            <Empty icon={<Coins />}>{t(($) => $.insights_cost_empty)}</Empty>
          ) : (
            <CostBars
              lines={(companyWide ? rollup.byDepartment : rollup.bySquad.filter((s) => inScope(scope, s.id))).filter(
                (line) => line.cost > 0,
              )}
            />
          )}
          {unattributed > 0.005 ? (
            <p className="mt-3 text-caption text-muted-foreground">
              {t(($) => $.insights_cost_unattributed, { amount: formatUsd(unattributed) })}
            </p>
          ) : null}
        </Card>

        <Card title={t(($) => $.insights_cost_projects)} icon={<FolderKanban />}>
          {projectCostLines.length === 0 ? (
            <Empty icon={<FolderKanban />}>{t(($) => $.insights_cost_empty)}</Empty>
          ) : (
            <CostBars lines={projectCostLines} />
          )}
        </Card>

        {companyWide ? (
          <Card title={t(($) => $.insights_cost_squads)} icon={<Users />}>
            {rollup.total === 0 ? (
              <Empty icon={<Users />}>{t(($) => $.insights_cost_empty)}</Empty>
            ) : (
              <CostTable
                lines={rollup.bySquad.filter((line) => line.cost > 0).slice(0, TOP_ROWS)}
                total={rollup.total}
                detail={(line) => line.departmentName}
              />
            )}
          </Card>
        ) : null}

        <Card title={t(($) => $.insights_cost_agents)} icon={<Bot />}>
          {rollup.byAgent.length === 0 ? (
            <Empty icon={<Bot />}>{t(($) => $.insights_cost_empty)}</Empty>
          ) : (
            <CostTable lines={rollup.byAgent.slice(0, TOP_ROWS)} total={rollup.total} />
          )}
        </Card>

        <Card
          title={t(($) => $.insights_work_health, { days: digestDays })}
          icon={<Activity />}
          count={health.rows.length > 0 ? health.rows.length : undefined}
          className="@3xl:col-span-2"
          bodyClassName={health.rows.length > 0 ? "p-0" : undefined}
        >
          {health.rows.length === 0 ? (
            <Empty icon={<Activity />}>{t(($) => $.insights_work_empty)}</Empty>
          ) : (
            <div className="flex flex-col">
              <div className="overflow-x-auto">
                <table className="w-full border-collapse text-label">
                  <thead>
                    <tr className="border-b border-border/60 bg-muted/35 text-left text-caption font-medium text-muted-foreground">
                      <th className="py-2.5 pl-4 pr-3 font-medium">{t(($) => $.squads)}</th>
                      <th className="px-2.5 py-2.5 text-right font-medium whitespace-nowrap">
                        {t(($) => $.insights_col_done)}
                      </th>
                      <th className="px-2.5 py-2.5 text-right font-medium whitespace-nowrap">
                        {t(($) => $.insights_col_in_progress)}
                      </th>
                      <th className="px-2.5 py-2.5 text-right font-medium whitespace-nowrap">
                        {t(($) => $.insights_col_blocked)}
                      </th>
                      <th className="px-2.5 py-2.5 text-right font-medium whitespace-nowrap">
                        {t(($) => $.insights_col_stale)}
                      </th>
                      <th className="px-2.5 py-2.5 text-right font-medium whitespace-nowrap">
                        {t(($) => $.insights_col_failed_runs)}
                      </th>
                      <th className="py-2.5 pl-2.5 pr-4 text-right font-medium whitespace-nowrap">
                        {t(($) => $.insights_col_decisions)}
                      </th>
                    </tr>
                  </thead>
                  <tbody className="divide-y divide-border/50 tabular-nums">
                    {health.rows.slice(0, 12).map((row) => {
                      const squad = squadById.get(row.id);
                      const clickable = !!squad && !!onSelectSquad;
                      return (
                        <tr
                          key={row.id}
                          className="transition-colors hover:bg-surface-hover/60 motion-reduce:transition-none"
                        >
                          <td className="max-w-52 py-2.5 pl-4 pr-3">
                            <TruncatedTooltip content={row.name}>
                              {clickable ? (
                                <button
                                  type="button"
                                  onClick={() => onSelectSquad(squad)}
                                  className="block max-w-full truncate rounded-sm text-left font-medium text-foreground underline-offset-2 hover:text-brand hover:underline outline-none focus-visible:outline-2 focus-visible:outline-solid focus-visible:outline-ring"
                                >
                                  {row.name}
                                </button>
                              ) : (
                                <span className="block truncate font-medium text-foreground">{row.name}</span>
                              )}
                            </TruncatedTooltip>
                          </td>
                          <td className={cn("px-2.5 py-2.5 text-right", row.done === 0 && "text-faint-foreground")}>
                            {row.done}
                          </td>
                          <td
                            className={cn(
                              "px-2.5 py-2.5 text-right",
                              row.inProgress === 0 ? "text-faint-foreground" : "font-medium text-foreground",
                            )}
                          >
                            {row.inProgress}
                          </td>
                          <td className="px-2.5 py-2.5 text-right">
                            {row.blocked > 0 ? (
                              <span className="inline-flex rounded-md bg-warning/15 px-1.5 py-0.5 text-caption font-medium text-warning">
                                {row.blocked}
                              </span>
                            ) : (
                              <span className="text-faint-foreground">{row.blocked}</span>
                            )}
                          </td>
                          <td className="px-2.5 py-2.5 text-right">
                            {row.stale > 0 ? (
                              <span className="inline-flex rounded-md bg-warning/15 px-1.5 py-0.5 text-caption font-medium text-warning">
                                {row.stale}
                              </span>
                            ) : (
                              <span className="text-faint-foreground">{row.stale}</span>
                            )}
                          </td>
                          <td className="px-2.5 py-2.5 text-right">
                            {row.failedRuns > 0 ? (
                              <span className="inline-flex rounded-md bg-destructive/12 px-1.5 py-0.5 text-caption font-medium text-destructive">
                                {row.failedRuns}
                              </span>
                            ) : (
                              <span className="text-faint-foreground">{row.failedRuns}</span>
                            )}
                          </td>
                          <td
                            className={cn(
                              "py-2.5 pl-2.5 pr-4 text-right",
                              row.pendingProposals === 0 ? "text-faint-foreground" : "font-medium text-info",
                            )}
                          >
                            {row.pendingProposals}
                          </td>
                        </tr>
                      );
                    })}
                  </tbody>
                </table>
              </div>
              {health.quiet > 0 ? (
                <div className="border-t border-border/60 bg-muted/20 px-4 py-2.5">
                  <p className="text-caption text-muted-foreground">
                    {t(($) => $.insights_quiet, { quiet: health.quiet })}
                  </p>
                </div>
              ) : null}
            </div>
          )}
        </Card>

        <Card
          title={t(($) => $.insights_reliability)}
          icon={<Gauge />}
          count={squadRuns.length > 0 ? squadRuns.length : undefined}
          className="@3xl:col-span-2"
          bodyClassName={squadRuns.length > 0 ? "p-0" : undefined}
        >
          {squadRuns.length === 0 ? (
            <Empty icon={<Activity />}>{t(($) => $.insights_runs_empty)}</Empty>
          ) : (
            <div className="overflow-x-auto">
              <table className="w-full border-collapse text-label">
                <thead>
                  <tr className="border-b border-border/60 bg-muted/35 text-left text-caption font-medium text-muted-foreground">
                    <th className="py-2.5 pl-4 pr-3 font-medium">{t(($) => $.squads)}</th>
                    <th className="px-2.5 py-2.5 text-right font-medium whitespace-nowrap">
                      {t(($) => $.insights_col_runs)}
                    </th>
                    <th className="px-2.5 py-2.5 text-right font-medium whitespace-nowrap">
                      {t(($) => $.insights_col_success)}
                    </th>
                    <th className="px-2.5 py-2.5 text-right font-medium whitespace-nowrap">
                      {t(($) => $.insights_col_run_time)}
                    </th>
                    <th className="py-2.5 pl-2.5 pr-4 text-right font-medium whitespace-nowrap">
                      {t(($) => $.insights_col_cost_per_run)}
                    </th>
                  </tr>
                </thead>
                <tbody className="divide-y divide-border/50 tabular-nums">
                  {squadRuns.slice(0, 12).map((row) => {
                    const cost = squadCostById.get(row.id) ?? 0;
                    const squad = squadById.get(row.id);
                    const clickable = !!squad && !!onSelectSquad;
                    const lowSuccess = row.successRate !== null && row.successRate < 0.8;
                    return (
                      <tr
                        key={row.id}
                        className="transition-colors hover:bg-surface-hover/60 motion-reduce:transition-none"
                      >
                        <td className="max-w-52 py-2.5 pl-4 pr-3">
                          <TruncatedTooltip content={row.name}>
                            {clickable ? (
                              <button
                                type="button"
                                onClick={() => onSelectSquad(squad)}
                                className="block max-w-full truncate rounded-sm text-left font-medium text-foreground underline-offset-2 hover:text-brand hover:underline outline-none focus-visible:outline-2 focus-visible:outline-solid focus-visible:outline-ring"
                              >
                                {row.name}
                              </button>
                            ) : (
                              <span className="block truncate font-medium text-foreground">{row.name}</span>
                            )}
                          </TruncatedTooltip>
                        </td>
                        <td className="px-2.5 py-2.5 text-right font-medium">{row.runs}</td>
                        <td className="px-2.5 py-2.5 text-right">
                          {lowSuccess ? (
                            <span className="inline-flex rounded-md bg-destructive/12 px-1.5 py-0.5 text-caption font-medium text-destructive">
                              {successShare(row.successRate)}
                            </span>
                          ) : (
                            <span>{successShare(row.successRate)}</span>
                          )}
                        </td>
                        <td className="px-2.5 py-2.5 text-right text-muted-foreground">{duration(row.seconds)}</td>
                        <td className="py-2.5 pl-2.5 pr-4 text-right font-medium">
                          {cost > 0 ? formatUsd(cost / row.runs) : "—"}
                        </td>
                      </tr>
                    );
                  })}
                </tbody>
              </table>
            </div>
          )}
        </Card>

        {companyWide ? (
          <>
            <Card title={t(($) => $.insights_runs_daily)} icon={<Activity />}>
              {dailyTasks.length === 0 ? (
                <Empty icon={<Activity />}>{t(($) => $.insights_runs_empty)}</Empty>
              ) : (
                <DailyTasksChart data={dailyTasks} />
              )}
            </Card>
            <Card title={t(($) => $.insights_failures_daily)} icon={<AlertCircle />}>
              {dailyErrors.length === 0 ? (
                <Empty icon={<CheckCircle2 />}>{t(($) => $.insights_failures_empty)}</Empty>
              ) : (
                <DailyErrorsChart data={dailyErrors} />
              )}
            </Card>
          </>
        ) : null}

        <Card title={t(($) => $.insights_agents)} icon={<Bot />} count={scopedAgents.length}>
          {scopedAgents.length === 0 ? (
            <Empty icon={<Bot />}>{t(($) => $.insights_agents_empty)}</Empty>
          ) : (
            <StackedBar
              segments={agentStatusCounts.map(({ status, count }) => ({
                key: status,
                label: labels.agent[status],
                count,
                className: AGENT_STATUS_BAR[status],
              }))}
            />
          )}
        </Card>

        <Card
          title={t(($) => $.insights_pipeline)}
          icon={<Workflow />}
          count={pipeline.total > 0 ? pipeline.total : undefined}
        >
          {pipeline.total === 0 ? (
            <Empty icon={<Workflow />}>{t(($) => $.insights_pipeline_empty)}</Empty>
          ) : (
            <ul className="flex flex-col gap-2 text-label">
              {pipeline.byStage.map((stage) => (
                <li
                  key={stage.key}
                  className="flex items-center justify-between gap-3 rounded-lg border border-border/50 bg-page-canvas/50 px-3 py-2"
                >
                  <TruncatedTooltip content={stage.name}>
                    <span className="min-w-0 truncate font-medium text-foreground">{stage.name}</span>
                  </TruncatedTooltip>
                  <div className="flex shrink-0 items-center gap-2 tabular-nums">
                    {stage.stalled > 0 ? (
                      <StatusPill tone="warning">
                        {t(($) => $.insights_pipeline_stalled, { stalled: stage.stalled })}
                      </StatusPill>
                    ) : null}
                    <span className="min-w-6 text-right font-semibold text-foreground">{stage.count}</span>
                  </div>
                </li>
              ))}
            </ul>
          )}
        </Card>

        <Card title={t(($) => $.insights_goals)} icon={<Target />} count={goals.length > 0 ? goals.length : undefined}>
          {goals.length === 0 ? (
            <Empty icon={<Target />}>{t(($) => $.insights_goals_empty)}</Empty>
          ) : (
            <ul className="flex flex-col gap-3">
              {goals.slice(0, TOP_ROWS).map((goal) => {
                const progressValue = Math.max(0, Math.min(100, (goal.progress ?? 0) * 100));
                const tone = CONFIDENCE_TONE[goal.confidence] ?? "neutral";
                return (
                  <li key={goal.id} className="flex flex-col gap-1.5">
                    <div className="flex items-center justify-between gap-2">
                      <TruncatedTooltip content={goal.title}>
                        <span className="min-w-0 truncate text-label font-medium text-foreground">{goal.title}</span>
                      </TruncatedTooltip>
                      <StatusPill tone={tone}>{labels.confidence[goal.confidence] ?? goal.confidence}</StatusPill>
                    </div>
                    <div className="h-1.5 w-full overflow-hidden rounded-full bg-muted">
                      <div
                        className={cn(
                          "h-full rounded-full transition-[width] duration-200 ease-[cubic-bezier(0.23,1,0.32,1)] motion-reduce:transition-none",
                          tone === "danger"
                            ? "bg-destructive"
                            : tone === "warning"
                              ? "bg-warning"
                              : "bg-success",
                        )}
                        style={{ width: `${progressValue}%` }}
                      />
                    </div>
                  </li>
                );
              })}
            </ul>
          )}
        </Card>

        <Card
          title={t(($) => $.insights_overdue)}
          icon={<AlertTriangle />}
          count={overdue.length > 0 ? overdue.length : undefined}
        >
          {overdue.length === 0 ? (
            <Empty icon={<CheckCircle2 />}>{t(($) => $.insights_overdue_empty)}</Empty>
          ) : (
            <ul className="flex flex-col gap-2 text-label">
              {overdue.slice(0, TOP_ROWS).map((request) => (
                <li
                  key={request.issue_id}
                  className="flex items-center justify-between gap-3 rounded-lg border border-border/50 bg-page-canvas/50 px-3 py-2"
                >
                  <div className="flex min-w-0 items-center gap-2">
                    <span className="shrink-0 rounded-sm bg-muted px-1.5 py-0.5 font-mono text-micro text-muted-foreground">
                      {request.identifier}
                    </span>
                    <TruncatedTooltip content={request.title}>
                      <span className="min-w-0 truncate text-label text-foreground">{request.title}</span>
                    </TruncatedTooltip>
                  </div>
                  <StatusPill tone="warning" className="tabular-nums">
                    {t(($) => $.insights_overdue_hours, { hours: Math.round(request.hours_overdue) })}
                  </StatusPill>
                </li>
              ))}
            </ul>
          )}
        </Card>

        {attention?.enabled ? (
          <Card title={t(($) => $.insights_attention)} icon={<Clock />}>
            <div className="flex flex-col gap-3">
              <div className="flex flex-col gap-1.5">
                <p className="text-label font-medium tabular-nums text-foreground">
                  {t(($) => $.insights_attention_spent, {
                    spent: Math.round(attention.spent_minutes),
                    budget: attention.minutes_per_week,
                  })}
                </p>
                {attention.minutes_per_week > 0 ? (
                  <div className="h-1.5 w-full overflow-hidden rounded-full bg-muted">
                    <div
                      className={cn(
                        "h-full rounded-full transition-[width] duration-200 ease-[cubic-bezier(0.23,1,0.32,1)] motion-reduce:transition-none",
                        attention.spent_minutes >= attention.minutes_per_week ? "bg-warning" : "bg-chart-1",
                      )}
                      style={{
                        width: `${Math.min(100, (attention.spent_minutes / attention.minutes_per_week) * 100)}%`,
                      }}
                    />
                  </div>
                ) : null}
                <p className="text-caption text-muted-foreground">
                  {digest?.attention_minutes_per_done == null
                    ? t(($) => $.insights_attention_no_done)
                    : t(($) => $.insights_attention_per_done, { minutes: digest.attention_minutes_per_done.toFixed(1) })}
                </p>
              </div>
              {queuedAsks.length === 0 ? (
                <p className="text-caption text-muted-foreground">{t(($) => $.insights_attention_held_empty)}</p>
              ) : (
                <div className="flex flex-col gap-1.5 border-t border-border/60 pt-2.5">
                  <p className="text-caption font-medium text-muted-foreground">
                    {t(($) => $.insights_attention_held, { count: queuedAsks.length })}
                  </p>
                  <ul className="flex flex-col gap-1.5">
                    {queuedAsks.slice(0, TOP_ROWS).map((ask) => (
                      <li key={ask.subject_id} className="text-caption text-muted-foreground">
                        {t(($) => $.insights_attention_row, {
                          minutes: ask.estimated_minutes,
                          date: new Date(ask.created_at).toLocaleDateString(undefined, { month: "short", day: "numeric" }),
                        })}
                      </li>
                    ))}
                  </ul>
                </div>
              )}
            </div>
          </Card>
        ) : null}

        <Card
          title={t(($) => $.insights_budgets)}
          icon={<Gauge />}
          count={budgets.length > 0 ? budgets.length : undefined}
          className="@3xl:col-span-2"
        >
          {budgets.length === 0 ? (
            <Empty icon={<Gauge />}>{t(($) => $.insights_budgets_empty)}</Empty>
          ) : (
            <ul className="grid grid-cols-1 gap-3 @2xl:grid-cols-2">
              {budgets.map((budget) => (
                <BudgetRow
                  key={budget.id}
                  budget={budget}
                  name={
                    budget.scope_type === "company"
                      ? labels.scope.company
                      : (scopeName.get(budget.scope_id ?? "") ?? labels.scope[budget.scope_type])
                  }
                  now={now}
                  labels={labels}
                />
              ))}
            </ul>
          )}
        </Card>
      </div>
    </div>
  );
}

function BudgetRow({
  budget,
  name,
  now,
  labels,
}: {
  budget: Budget;
  name: string;
  now: Date;
  labels: ReturnType<typeof useLabels>;
}) {
  const { t } = useT("company");
  const used = budgetUsed(budget);
  const usedPct = Number.isFinite(used) ? Math.min(100, used * 100) : 100;
  const pace = budgetPace(budget, now);
  const tone: StatusTone = budget.status === "paused" ? "neutral" : BUDGET_STATE_TONE[budget.state];

  return (
    <li className="flex flex-col gap-2 rounded-lg border border-border/60 bg-page-canvas/60 p-3.5">
      <div className="flex items-center justify-between gap-2">
        <div className="flex min-w-0 items-center gap-2">
          <TruncatedTooltip content={name}>
            <span className="min-w-0 truncate text-label font-medium text-foreground">{name}</span>
          </TruncatedTooltip>
          <span className="shrink-0 rounded-md bg-muted px-1.5 py-0.5 text-micro text-muted-foreground">
            {labels.period[budget.period]}
          </span>
        </div>
        <StatusPill tone={tone}>
          {budget.status === "paused" ? t(($) => $.insights_budget_paused) : labels.state[budget.state]}
        </StatusPill>
      </div>
      <div className="h-1.5 w-full overflow-hidden rounded-full bg-muted">
        <div
          className={cn(
            "h-full rounded-full transition-[width] duration-200 ease-[cubic-bezier(0.23,1,0.32,1)] motion-reduce:transition-none",
            budget.status === "paused"
              ? "bg-muted-foreground/40"
              : budget.state === "hard"
                ? "bg-destructive"
                : budget.state === "soft"
                  ? "bg-warning"
                  : "bg-chart-1",
          )}
          style={{ width: `${usedPct}%` }}
        />
      </div>
      <div className="flex flex-wrap items-baseline justify-between gap-2 text-caption text-muted-foreground">
        <span className="tabular-nums">
          {t(($) => $.insights_budget_spent_of, {
            spent: formatUsd(microsToUsd(budget.spent_micros)),
            limit: formatUsd(microsToUsd(budget.limit_micros)),
          })}
        </span>
        {pace.overrunAt && budget.status === "active" ? (
          <span className="font-medium text-warning">
            {t(($) => $.insights_budget_overrun, { date: pace.overrunAt.toLocaleDateString() })}
          </span>
        ) : null}
      </div>
    </li>
  );
}
