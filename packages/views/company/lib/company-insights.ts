import type { Agent, DashboardUsageByAgent, Project, ProjectStatus, Squad } from "@delegora/core/types";
import type { Budget } from "@delegora/core/governance";
import type { ProjectProgressScopePreference } from "@delegora/core/company";
import { PROJECT_STATUS_ORDER } from "@delegora/core/projects/config";
import { isProjectArchived } from "@delegora/core/projects";
import { aggregateAgentTokens } from "../../dashboard/utils";
import { getProjectProgress } from "../../projects/components/project-issue-metrics";
import { UNSEATED_DEPARTMENT } from "./company-selection";

export interface CostLine {
  id: string;
  name: string;
  cost: number;
}

export interface CostRollup {
  total: number;
  byDepartment: CostLine[];
  bySquad: (CostLine & { departmentId: string; departmentName: string })[];
  byAgent: CostLine[];
}

interface DepartmentRef {
  id: string;
  name: string;
}

/** Spend by agent folded up to its home squad and that squad's department. Cost with no home squad stays in the total and the agent list only. */
export function rollUpCost(input: {
  usage: DashboardUsageByAgent[];
  agents: Pick<Agent, "id" | "name" | "home_squad_id">[];
  squads: Pick<Squad, "id" | "name" | "floor_id">[];
  departments: DepartmentRef[];
  unseatedName: string;
}): CostRollup {
  const { usage, agents, squads, departments, unseatedName } = input;
  const agentById = new Map(agents.map((agent) => [agent.id, agent]));
  const squadById = new Map(squads.map((squad) => [squad.id, squad]));
  const departmentName = new Map(departments.map((d) => [d.id, d.name]));

  const squadCost = new Map<string, number>();
  const departmentCost = new Map<string, number>();
  const byAgent: CostLine[] = [];
  let total = 0;

  for (const row of aggregateAgentTokens(usage)) {
    total += row.cost;
    const agent = agentById.get(row.agentId);
    if (!agent) continue;
    byAgent.push({ id: agent.id, name: agent.name, cost: row.cost });
    const squad = agent.home_squad_id ? squadById.get(agent.home_squad_id) : undefined;
    if (!squad) continue;
    squadCost.set(squad.id, (squadCost.get(squad.id) ?? 0) + row.cost);
    const departmentId = squad.floor_id ?? UNSEATED_DEPARTMENT;
    departmentCost.set(departmentId, (departmentCost.get(departmentId) ?? 0) + row.cost);
  }

  const nameOf = (id: string) => (id === UNSEATED_DEPARTMENT ? unseatedName : (departmentName.get(id) ?? unseatedName));
  const desc = (a: CostLine, b: CostLine) => b.cost - a.cost;

  return {
    total,
    byDepartment: departments
      .map((d) => ({ id: d.id, name: d.name, cost: departmentCost.get(d.id) ?? 0 }))
      .toSorted(desc),
    bySquad: squads
      .map((squad) => {
        const departmentId = squad.floor_id ?? UNSEATED_DEPARTMENT;
        return {
          id: squad.id,
          name: squad.name,
          cost: squadCost.get(squad.id) ?? 0,
          departmentId,
          departmentName: nameOf(departmentId),
        };
      })
      .toSorted(desc),
    byAgent: byAgent.toSorted(desc),
  };
}

export interface ProjectStats {
  total: number;
  byStatus: { status: ProjectStatus; count: number }[];
  issues: number;
  done: number;
  /** 0 to 1; 0 when no project has issues. */
  completion: number;
  overdue: number;
}

export function projectStats(projects: Project[], now: Date): ProjectStats {
  const counts = new Map<ProjectStatus, number>();
  let issues = 0;
  let done = 0;
  let overdue = 0;
  const today = now.toISOString().slice(0, 10);
  for (const project of projects) {
    if (isProjectArchived(project)) continue;
    counts.set(project.status, (counts.get(project.status) ?? 0) + 1);
    const progress = getProjectProgress(project);
    issues += progress.scope;
    done += progress.completed;
    const open = project.status === "planned" || project.status === "in_progress";
    if (open && project.due_date && project.due_date < today) overdue += 1;
  }
  const total = Array.from(counts.values()).reduce((sum, count) => sum + count, 0);
  return {
    total,
    byStatus: PROJECT_STATUS_ORDER.map((status) => ({ status, count: counts.get(status) ?? 0 })),
    issues,
    done,
    completion: issues > 0 ? done / issues : 0,
    overdue,
  };
}

export interface ProjectProgressRow {
  id: string;
  title: string;
  icon: string | null;
  status: ProjectStatus;
  dueDate: string | null;
  overdue: boolean;
  completed: number;
  started: number;
  unstarted: number;
  total: number;
  cancelled: number;
  /** 0 to 100, floored when partial so 99/100 never rounds up to 100%. */
  percent: number;
  squadNames: string[];
  updatedAt: string;
}

const PROJECT_PROGRESS_RANK: Record<ProjectStatus, number> = {
  in_progress: 0,
  planned: 1,
  paused: 2,
  completed: 3,
  cancelled: 4,
};

function readProjectSquadIds(project: Pick<Project, "squad_id" | "squad_ids">): string[] {
  if (project.squad_ids) return project.squad_ids;
  return project.squad_id ? [project.squad_id] : [];
}

/**
 * Per-project progress rows for the company org chart. Leaves out archived
 * projects, uses `project.progress` when the server sends it (falling back to
 * `done_count` / `issue_count`), and orders active and overdue projects first.
 */
export function projectProgressRows(
  projects: readonly Project[],
  squads: readonly Pick<Squad, "id" | "name">[],
  now: Date,
): ProjectProgressRow[] {
  const today = now.toISOString().slice(0, 10);
  const squadNameById = new Map(squads.map((squad) => [squad.id, squad.name]));

  return projects
    .filter((project) => !isProjectArchived(project))
    .map((project): ProjectProgressRow => {
      const progress = getProjectProgress(project);
      const open = project.status === "planned" || project.status === "in_progress";
      const overdue = open && !!project.due_date && project.due_date < today;
      const squadNames = readProjectSquadIds(project)
        .map((id) => squadNameById.get(id))
        .filter((name): name is string => !!name);

      return {
        id: project.id,
        title: project.title,
        icon: project.icon ?? null,
        status: project.status,
        dueDate: project.due_date ?? null,
        overdue,
        completed: progress.completed,
        started: progress.started,
        unstarted: progress.unstarted,
        total: progress.scope,
        cancelled: progress.cancelled,
        percent: progress.percent,
        squadNames,
        updatedAt: project.last_activity_at ?? project.updated_at ?? "",
      };
    })
    .toSorted((a, b) => {
      const statusDiff = (PROJECT_PROGRESS_RANK[a.status] ?? 99) - (PROJECT_PROGRESS_RANK[b.status] ?? 99);
      if (statusDiff !== 0) return statusDiff;
      if (a.overdue !== b.overdue) return a.overdue ? -1 : 1;
      const aHasWork = a.total > 0 ? 1 : 0;
      const bHasWork = b.total > 0 ? 1 : 0;
      if (aHasWork !== bHasWork) return bHasWork - aHasWork;
      const timeDiff = b.updatedAt.localeCompare(a.updatedAt);
      if (timeDiff !== 0) return timeDiff;
      return a.title.localeCompare(b.title);
    });
}

/**
 * Resolves whether the Project progress section displays department-scoped or
 * workspace-wide projects when viewing a department.
 */
export function resolveProjectProgressScope(
  hasDepartment: boolean,
  departmentProjectCount: number,
  allProjectCount: number,
  preference: ProjectProgressScopePreference,
): "department" | "company" {
  if (!hasDepartment) return "company";
  if (preference === "department" || preference === "company") return preference;
  return departmentProjectCount > 0 || allProjectCount === 0 ? "department" : "company";
}

export interface BudgetTotals {
  /** Active budgets' limits and spend, summed per scope type so a company cap is not double counted with its squads'. */
  companyLimit: number;
  companySpent: number;
  atRisk: number;
  overLimit: number;
}

const MICROS_PER_USD = 1_000_000;

export function microsToUsd(micros: number): number {
  return micros / MICROS_PER_USD;
}

export function budgetTotals(budgets: Budget[]): BudgetTotals {
  const active = budgets.filter((b) => b.status === "active");
  const company = active.filter((b) => b.scope_type === "company");
  return {
    companyLimit: company.reduce((sum, b) => sum + b.limit_micros, 0),
    companySpent: company.reduce((sum, b) => sum + b.spent_micros, 0),
    atRisk: active.filter((b) => b.state === "soft").length,
    overLimit: active.filter((b) => b.state === "hard").length,
  };
}

/** Share of the limit already spent; 0 for a zero limit with no spend. */
export function budgetUsed(budget: Pick<Budget, "limit_micros" | "spent_micros">): number {
  if (budget.limit_micros > 0) return budget.spent_micros / budget.limit_micros;
  return budget.spent_micros > 0 ? Number.POSITIVE_INFINITY : 0;
}

/** The part of the company a report covers: all of it, or one department's squads. */
export interface InsightScope {
  /** Null for the whole company. */
  departmentId: string | null;
  squadIds: ReadonlySet<string>;
}

export function inScope(scope: InsightScope, squadId: string | null | undefined): boolean {
  return scope.departmentId === null ? true : !!squadId && scope.squadIds.has(squadId);
}

export interface WorkHealth {
  done: number;
  inProgress: number;
  blocked: number;
  stale: number;
  failedRuns: number;
  pendingProposals: number;
  rows: {
    id: string;
    name: string;
    done: number;
    inProgress: number;
    blocked: number;
    stale: number;
    failedRuns: number;
    pendingProposals: number;
  }[];
  quiet: number;
}

interface DigestSquadLike {
  id: string;
  name: string;
  done: number;
  in_progress: number;
  blocked: number;
  stale: number;
  failed_runs: number;
  pending_proposal_count: number;
}

/**
 * Issue flow of the squads in scope. The digest splits squads into those with news
 * (full counters) and quiet ones (only an in-progress count), and drops the ones past
 * its cap, so every squad of the scope is rebuilt here and unknown ones count as zero.
 * Rows with no activity at all are left out of `rows` and counted in `quiet`.
 */
export function workHealth(
  squads: DigestSquadLike[],
  quiet: { id: string; in_progress: number }[],
  scopeSquads: { id: string; name: string }[],
  scope: InsightScope,
): WorkHealth {
  const news = new Map(squads.map((s) => [s.id, s]));
  const quietInProgress = new Map(quiet.map((q) => [q.id, q.in_progress]));
  const all = scopeSquads
    .filter((squad) => inScope(scope, squad.id))
    .map((squad) => {
      const n = news.get(squad.id);
      return {
        id: squad.id,
        name: squad.name,
        done: n?.done ?? 0,
        inProgress: n?.in_progress ?? quietInProgress.get(squad.id) ?? 0,
        blocked: n?.blocked ?? 0,
        stale: n?.stale ?? 0,
        failedRuns: n?.failed_runs ?? 0,
        pendingProposals: n?.pending_proposal_count ?? 0,
      };
    });
  const active = (r: (typeof all)[number]) =>
    r.done + r.inProgress + r.blocked + r.stale + r.failedRuns + r.pendingProposals > 0;
  const rows = all
    .filter(active)
    .toSorted(
      (a, b) =>
        b.blocked + b.stale + b.failedRuns - (a.blocked + a.stale + a.failedRuns) ||
        b.done + b.inProgress - (a.done + a.inProgress),
    );
  const sum = (pick: (r: (typeof all)[number]) => number) => all.reduce((n, r) => n + pick(r), 0);
  return {
    done: sum((r) => r.done),
    inProgress: sum((r) => r.inProgress),
    blocked: sum((r) => r.blocked),
    stale: sum((r) => r.stale),
    failedRuns: sum((r) => r.failedRuns),
    pendingProposals: sum((r) => r.pendingProposals),
    rows,
    quiet: all.length - rows.length,
  };
}

export interface RunStats {
  runs: number;
  failed: number;
  cancelled: number;
  seconds: number;
  /** 0 to 1 over finished runs; null with no runs. */
  successRate: number | null;
}

interface RunTimeRowLike {
  agent_id: string;
  total_seconds: number;
  task_count: number;
  failed_count: number;
  cancelled_count: number;
}

export function runStats(rows: RunTimeRowLike[], agentIds: ReadonlySet<string> | null): RunStats {
  let runs = 0;
  let failed = 0;
  let cancelled = 0;
  let seconds = 0;
  for (const row of rows) {
    if (agentIds && !agentIds.has(row.agent_id)) continue;
    runs += row.task_count;
    failed += row.failed_count;
    cancelled += row.cancelled_count;
    seconds += row.total_seconds;
  }
  return { runs, failed, cancelled, seconds, successRate: runs > 0 ? (runs - failed - cancelled) / runs : null };
}

/** Run totals per squad, folded from agent rows through each agent's home squad. */
export function runStatsBySquad(
  rows: RunTimeRowLike[],
  agents: { id: string; home_squad_id?: string | null }[],
  squads: { id: string; name: string }[],
): (RunStats & { id: string; name: string })[] {
  const home = new Map(agents.map((a) => [a.id, a.home_squad_id ?? null]));
  const bySquad = new Map<string, RunTimeRowLike[]>();
  for (const row of rows) {
    const squadId = home.get(row.agent_id);
    if (!squadId) continue;
    bySquad.set(squadId, [...(bySquad.get(squadId) ?? []), row]);
  }
  return squads
    .map((s) => ({ id: s.id, name: s.name, ...runStats(bySquad.get(s.id) ?? [], null) }))
    .filter((s) => s.runs > 0)
    .toSorted((a, b) => b.runs - a.runs);
}

/** Budgets that belong to the scope: the company's own, or those of the department, its squads and its projects. */
export function budgetsInScope(
  budgets: Budget[],
  scope: InsightScope,
  projectIds: ReadonlySet<string>,
): Budget[] {
  if (scope.departmentId === null) return budgets;
  return budgets.filter((b) => {
    if (b.scope_type === "company") return false;
    if (b.scope_type === "floor") return b.scope_id === scope.departmentId;
    if (b.scope_type === "squad") return inScope(scope, b.scope_id);
    return !!b.scope_id && projectIds.has(b.scope_id);
  });
}

export interface PipelineSummary {
  total: number;
  stalled: number;
  byStage: { key: string; name: string; count: number; stalled: number }[];
}

export function pipelineSummary(
  items: { owner_squad_id: string | null; stage_key: string; stage_name: string; stalled: boolean }[],
  scope: InsightScope,
): PipelineSummary {
  const stages = new Map<string, { key: string; name: string; count: number; stalled: number }>();
  let total = 0;
  let stalled = 0;
  for (const item of items) {
    if (scope.departmentId !== null && !inScope(scope, item.owner_squad_id)) continue;
    total += 1;
    if (item.stalled) stalled += 1;
    const stage = stages.get(item.stage_key) ?? { key: item.stage_key, name: item.stage_name, count: 0, stalled: 0 };
    stage.count += 1;
    if (item.stalled) stage.stalled += 1;
    stages.set(item.stage_key, stage);
  }
  return { total, stalled, byStage: [...stages.values()] };
}
