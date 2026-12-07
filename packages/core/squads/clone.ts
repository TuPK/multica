import type { SquadCharter, UpdateSquadCharterRequest } from "../company/charter-schema";
import {
  DEFAULT_AUTONOMY_LEVEL,
  type SetSquadAutonomyRequest,
  type SquadAutonomy,
} from "../governance/autonomy";
import type {
  Agent,
  CreateAgentRequest,
  IssueWorkflow,
  IssueWorkflowStep,
  IssueWorkflowStepInput,
  IssueWorkflowWriteRequest,
  SetSquadActiveWorkflowRequest,
  SkillSummary,
  Squad,
  SquadHandoffMode,
  SquadMember,
  SquadPlugin,
  SquadSkill,
  SquadWorkflowsResponse,
} from "../types";

/** The API calls a clone makes; the web client satisfies it as is. */
export interface SquadCloneClient {
  listAgents(params?: { include_archived?: boolean }): Promise<Agent[]>;
  listAgentSkills(agentId: string): Promise<SkillSummary[]>;
  createAgent(data: CreateAgentRequest): Promise<Agent>;
  createSquad(data: {
    name: string;
    description?: string;
    leader_id: string;
    avatar_url?: string;
  }): Promise<Squad>;
  updateSquad(id: string, data: { instructions?: string; handoff_mode?: SquadHandoffMode }): Promise<Squad>;
  listSquadMembers(squadId: string): Promise<SquadMember[]>;
  addSquadMember(
    squadId: string,
    data: { member_type: string; member_id: string; role?: string },
  ): Promise<SquadMember>;
  listSquadSkills(squadId: string): Promise<SquadSkill[]>;
  setSquadSkills(squadId: string, skillIds: string[]): Promise<SquadSkill[]>;
  listSquadPlugins(squadId: string): Promise<SquadPlugin[]>;
  setSquadPlugins(squadId: string, plugins: SquadPlugin[]): Promise<SquadPlugin[]>;
  getSquadCharter(squadId: string): Promise<SquadCharter>;
  updateSquadCharter(squadId: string, data: UpdateSquadCharterRequest): Promise<SquadCharter>;
  getSquadAutonomy(squadId: string): Promise<SquadAutonomy>;
  setSquadAutonomy(squadId: string, data: SetSquadAutonomyRequest): Promise<SquadAutonomy>;
  listSquadWorkflows(squadId: string): Promise<SquadWorkflowsResponse>;
  createIssueWorkflow(data: IssueWorkflowWriteRequest): Promise<IssueWorkflow>;
  setSquadActiveWorkflow(squadId: string, data: SetSquadActiveWorkflowRequest): Promise<unknown>;
}

/**
 * What a clone could not copy. The squad exists by the time these are known, so each one
 * is a warning for the person who made the copy, not a failure of the whole clone.
 */
export type SquadCloneIssueKind =
  | "agent_secrets"
  | "settings"
  | "member"
  | "skills"
  | "plugins"
  | "charter"
  | "autonomy"
  | "workflow"
  | "active_workflow";

export interface SquadCloneIssue {
  kind: SquadCloneIssueKind;
  /** The agent, member, or workflow the issue is about, when there is one. */
  name?: string;
  message: string;
}

export interface SquadCloneOutcome {
  squad: Squad;
  issues: SquadCloneIssue[];
}

export interface CloneSquadArgs {
  source: Squad;
  /** The name of the new squad, chosen by the person who clones it. */
  name: string;
  /** Whether the caller may read an agent's secrets (its owner, or a workspace admin). */
  canReadAgentSecrets: (agent: Agent) => boolean;
}

const WORKFLOW_NAME_MAX = 64;

/**
 * Copies a squad into a new one with the same name-free configuration: every agent (the lead
 * included, since an agent leads one squad at a time) becomes a new agent with the same
 * instructions, runtime, skills and secrets; the members, skills, plugins, charter, autonomy,
 * and workflow library follow, with every agent reference pointed at the new agents.
 *
 * Agents are copied first and the clone stops there on failure, so no squad is made with a
 * partial roster. Everything after the squad exists is best effort and reported as issues.
 */
export async function cloneSquad(client: SquadCloneClient, args: CloneSquadArgs): Promise<SquadCloneOutcome> {
  const { source, name, canReadAgentSecrets } = args;
  const issues: SquadCloneIssue[] = [];

  const [members, agents] = await Promise.all([
    client.listSquadMembers(source.id),
    client.listAgents({ include_archived: true }),
  ]);
  const agentsById = new Map(agents.map((a) => [a.id, a]));

  // The lead first, then the other agent members in the order the source lists them.
  const sourceAgentIds = [
    source.leader_id,
    ...members
      .filter((m) => m.member_type === "agent" && m.member_id !== source.leader_id)
      .map((m) => m.member_id),
  ];
  // Agent names are unique in a workspace, archived agents included.
  const takenNames = new Set(agents.map((a) => a.name));
  const agentCopies = new Map<string, string>();
  for (const [index, oldId] of sourceAgentIds.entries()) {
    const sourceAgent = agentsById.get(oldId);
    if (!sourceAgent) {
      throw new Error(index === 0 ? "the squad's lead agent was not found" : `agent ${oldId} was not found`);
    }
    const copy = await copyAgent(
      client,
      sourceAgent,
      freeAgentName(sourceAgent.name, name, takenNames),
      canReadAgentSecrets(sourceAgent),
      issues,
    );
    agentCopies.set(oldId, copy.id);
  }

  const squad = await client.createSquad({
    name,
    description: source.description || undefined,
    leader_id: agentCopies.get(source.leader_id) ?? "",
    avatar_url: source.avatar_url ?? undefined,
  });

  await attempt(issues, "settings", undefined, () =>
    client.updateSquad(squad.id, {
      instructions: source.instructions || undefined,
      handoff_mode: source.handoff_mode,
    }),
  );

  for (const member of members) {
    // The lead is already in the new squad: createSquad adds it.
    if (member.member_type === "agent" && member.member_id === source.leader_id) continue;
    const memberId = member.member_type === "agent" ? agentCopies.get(member.member_id) : member.member_id;
    if (!memberId) continue;
    await attempt(issues, "member", agentsById.get(member.member_id)?.name ?? member.member_id, () =>
      client.addSquadMember(squad.id, { member_type: member.member_type, member_id: memberId, role: member.role }),
    );
  }

  await attempt(issues, "skills", undefined, async () => {
    const skills = await client.listSquadSkills(source.id);
    if (skills.length > 0) await client.setSquadSkills(squad.id, skills.map((s) => s.id));
  });

  await attempt(issues, "plugins", undefined, async () => {
    const plugins = await client.listSquadPlugins(source.id);
    if (plugins.length > 0) await client.setSquadPlugins(squad.id, plugins);
  });

  await attempt(issues, "charter", undefined, async () => {
    const charter = await client.getSquadCharter(source.id);
    await client.updateSquadCharter(squad.id, charterRequest(charter));
  });

  await attempt(issues, "autonomy", undefined, async () => {
    const autonomy = await client.getSquadAutonomy(source.id);
    if (autonomy.level === DEFAULT_AUTONOMY_LEVEL) return;
    await client.setSquadAutonomy(squad.id, {
      level: autonomy.level as SetSquadAutonomyRequest["level"],
      reason: `Cloned from ${source.name}`,
    });
  });

  const library = await client.listSquadWorkflows(source.id);
  const workflowCopies = new Map<string, string>();
  for (const workflow of library.workflows) {
    await attempt(issues, "workflow", workflow.name, async () => {
      const copy = await client.createIssueWorkflow(
        workflowRequest(workflow, squad.id, name, agentCopies),
      );
      workflowCopies.set(workflow.id, copy.id);
    });
  }

  const activeCopy = library.active_workflow_id ? workflowCopies.get(library.active_workflow_id) : undefined;
  if (activeCopy) {
    await attempt(issues, "active_workflow", undefined, () =>
      client.setSquadActiveWorkflow(squad.id, { workflow_id: activeCopy }),
    );
  }

  return { squad, issues };
}

/**
 * The name of an agent's copy: the source name with the new squad's name after it, numbered when
 * that is taken too. The name is reserved in `taken`, so copies in one clone never collide.
 */
function freeAgentName(sourceName: string, squadName: string, taken: Set<string>): string {
  const preferred = `${sourceName} (${squadName})`;
  let candidate = preferred;
  for (let n = 2; taken.has(candidate); n++) candidate = `${preferred} (${n})`;
  taken.add(candidate);
  return candidate;
}

async function copyAgent(
  client: SquadCloneClient,
  source: Agent,
  name: string,
  readSecrets: boolean,
  issues: SquadCloneIssue[],
): Promise<Agent> {
  const skills = await client.listAgentSkills(source.id);
  if (!readSecrets && (source.has_custom_env || source.custom_args_redacted)) {
    issues.push({
      kind: "agent_secrets",
      name: source.name,
      message: "environment variables and arguments were not copied: you cannot read this agent's secrets",
    });
  }
  return client.createAgent({
    name,
    description: source.description,
    instructions: source.instructions,
    conversation_starters: source.conversation_starters,
    avatar_url: source.avatar_url ?? undefined,
    runtime_id: source.runtime_id,
    runtime_config: source.runtime_config,
    // The server copies env and MCP config only when the caller may read the source's secrets.
    custom_args: readSecrets ? source.custom_args : undefined,
    copy_secrets_from_agent_id: readSecrets ? source.id : undefined,
    max_concurrent_tasks: source.max_concurrent_tasks,
    model: source.model || undefined,
    thinking_level: source.thinking_level || undefined,
    service_tier: source.service_tier || undefined,
    skill_ids: skills.map((s) => s.id),
  });
}

/**
 * The request that copies a workflow into a squad. Every agent reference, in the steps and
 * in a flow's document, points at the new agent; a flow's template_ref is left out, so the
 * copy is never upgraded with the catalog.
 */
function workflowRequest(
  workflow: IssueWorkflow,
  squadId: string,
  squadName: string,
  agentCopies: ReadonlyMap<string, string>,
): IssueWorkflowWriteRequest {
  const steps: IssueWorkflowStepInput[] = workflow.steps.map(stepInput);
  return {
    name: Array.from(`${squadName} · ${workflow.name}`).slice(0, WORKFLOW_NAME_MAX).join(""),
    description: workflow.description,
    squad_id: squadId,
    ...(workflow.flow_config ? { flow_config: remapAgentIds(workflow.flow_config, agentCopies) } : {}),
    steps: remapAgentIds(steps, agentCopies),
  };
}

function stepInput(step: IssueWorkflowStep): IssueWorkflowStepInput {
  return {
    status_key: step.status_key,
    handler: step.handler,
    instructions: step.instructions,
    transitions: step.transitions,
    layout: step.layout,
    tasks: step.tasks,
    human_only: step.human_only,
  };
}

function charterRequest(charter: SquadCharter): UpdateSquadCharterRequest {
  return {
    revision: 0,
    operating_review_enabled: charter.operating_review_enabled,
    mission: charter.mission,
    responsibilities: charter.responsibilities,
    outputs: charter.outputs.flatMap((o) =>
      o.kind === "unknown"
        ? []
        : [{ key: o.key, kind: o.kind, kb_key: o.kb_key, cadence_hint: o.cadence_hint }],
    ),
    boundaries: charter.boundaries,
    escalation: charter.escalation,
    intake: charter.intake,
    response_hours: charter.response_hours,
  };
}

/** Replaces each string that is a source agent's id with the copy's id, through any depth of JSON. */
function remapAgentIds<T>(value: T, agentCopies: ReadonlyMap<string, string>): T {
  if (typeof value === "string") return (agentCopies.get(value) ?? value) as T;
  if (Array.isArray(value)) return value.map((item) => remapAgentIds(item, agentCopies)) as T;
  if (value !== null && typeof value === "object") {
    return Object.fromEntries(
      Object.entries(value).map(([key, item]) => [key, remapAgentIds(item, agentCopies)]),
    ) as T;
  }
  return value;
}

/** Runs one best-effort step; a failure is recorded as an issue and the clone goes on. */
async function attempt(
  issues: SquadCloneIssue[],
  kind: SquadCloneIssueKind,
  name: string | undefined,
  run: () => Promise<unknown>,
): Promise<void> {
  try {
    await run();
  } catch (err) {
    issues.push({ kind, name, message: err instanceof Error ? err.message : String(err) });
  }
}
