import type { CatalogJob } from "../catalog/generated/jobs";
import { isRuntimeUsableForUser } from "../runtimes/access";
import {
  errorMessage,
  planQuickstartAgents,
  quickstartHasProblems,
  runSquadQuickstart,
  type QuickstartOutcome,
  type SquadQuickstartClient,
} from "../squads/quickstart";
import { SQUAD_TEMPLATES } from "../squads/templates";
import type {
  Agent,
  AgentRuntime,
  CreateIssueRequest,
  Issue,
  Squad,
} from "../types";
import { buildJobIssue } from "./jobs";
import { trackSimpleTeamInstallFinished } from "./analytics";

/**
 * Selects an online runtime the user may bind new agents to: prefers the
 * existing squad leader's runtime when it is online and accessible, otherwise
 * the first online accessible runtime.
 */
export function pickRuntime(a: {
  runtimes: AgentRuntime[];
  squadRuntimeId: string | null;
  userId: string;
}): string | null {
  const usable = (r: AgentRuntime) =>
    r.status === "online" && isRuntimeUsableForUser(r, a.userId);
  if (a.squadRuntimeId) {
    const preferred = a.runtimes.find((r) => r.id === a.squadRuntimeId);
    if (preferred && usable(preferred)) return preferred.id;
  }
  return a.runtimes.find(usable)?.id ?? null;
}

export type StartJobResult =
  | { kind: "started"; issue: Issue }
  | { kind: "no_machine" }
  | { kind: "preparing" }
  | { kind: "cap_reached" }
  | { kind: "quota"; limit: number; used: number; needed: number }
  | { kind: "install_failed"; outcome: QuickstartOutcome }
  | { kind: "create_failed"; message: string };

export type StartJobClient = SquadQuickstartClient & {
  getAgentQuota(): Promise<{ limit: number | null; used: number }>;
  createIssue(data: CreateIssueRequest): Promise<Issue>;
  ensureManagedMachine?: () => Promise<{
    status: "running" | "preparing" | "unavailable" | "failed";
    reason: string;
  }>;
};

export interface StartJobArgs {
  job: CatalogJob;
  locale: string;
  values: Record<string, string>;
  attachmentIds: string[];
  userId: string;
  runtimes: AgentRuntime[];
  agents: Agent[];
  squads: Squad[];
}

/**
 * Ensures the job's squad is installed (without asking technical questions) and
 * opens an active `todo` issue assigned to it.
 */
export async function startJob(
  client: StartJobClient,
  a: StartJobArgs,
): Promise<StartJobResult> {
  const template = SQUAD_TEMPLATES.find((t) => t.id === a.job.squad);
  if (!template) {
    return { kind: "create_failed", message: `Unknown squad template: ${a.job.squad}` };
  }

  const existingSquad = a.squads.find(
    (s) => !s.archived_at && s.name === template.name,
  );
  const leader = existingSquad
    ? a.agents.find((ag) => ag.id === existingSquad.leader_id && !ag.archived_at)
    : undefined;
  const squadRuntimeId = leader?.runtime_id ? leader.runtime_id : null;

  const plan = planQuickstartAgents(template, a.agents);
  const needed = plan.filter((p) => !p.reuse).length;

  let squadId: string;
  if (existingSquad && needed === 0) {
    squadId = existingSquad.id;
  } else {
    const runtimeId = pickRuntime({
      runtimes: a.runtimes,
      squadRuntimeId,
      userId: a.userId,
    });
    if (needed > 0) {
      if (!runtimeId) {
        if (client.ensureManagedMachine) {
          const ensured = await client.ensureManagedMachine();
          if (ensured.status === "preparing" || ensured.status === "running") {
            return { kind: "preparing" };
          }
          if (ensured.status === "unavailable" && ensured.reason === "cap_reached") {
            return { kind: "cap_reached" };
          }
          if (ensured.status === "failed") {
            return {
              kind: "create_failed",
              message: ensured.reason || "Managed machine failed",
            };
          }
        }
        return { kind: "no_machine" };
      }
      const quota = await client.getAgentQuota();
      if (quota.limit !== null && needed > quota.limit - quota.used) {
        return {
          kind: "quota",
          limit: quota.limit,
          used: quota.used,
          needed,
        };
      }
    }

    const outcome = await runSquadQuickstart(client, template, {
      runtimeId: runtimeId ?? "",
      createWorkflow: false,
    });
    if (quickstartHasProblems(outcome) || !outcome.squad.id) {
      trackSimpleTeamInstallFinished(a.job.id, false);
      return { kind: "install_failed", outcome };
    }
    trackSimpleTeamInstallFinished(a.job.id, true);
    squadId = outcome.squad.id;
  }

  const { title, description } = buildJobIssue(a.job, a.locale, a.values);
  try {
    const issue = await client.createIssue({
      title,
      description,
      status: "todo",
      assignee_type: "squad",
      assignee_id: squadId,
      attachment_ids: a.attachmentIds,
    });
    return { kind: "started", issue };
  } catch (err) {
    return { kind: "create_failed", message: errorMessage(err) };
  }
}
