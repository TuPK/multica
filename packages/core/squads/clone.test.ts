// @vitest-environment node
import { describe, expect, it, vi } from "vitest";
import type { Agent, IssueWorkflow, Squad, SquadMember } from "../types";
import { cloneSquad, type SquadCloneClient } from "./clone";

const OLD_LEAD = "11111111-0000-0000-0000-000000000001";
const OLD_WORKER = "11111111-0000-0000-0000-000000000002";
const HUMAN = "22222222-0000-0000-0000-000000000001";
const SOURCE_SQUAD = "33333333-0000-0000-0000-000000000001";
const ACTIVE_WORKFLOW = "44444444-0000-0000-0000-000000000001";

function agent(id: string, overrides: Partial<Agent> = {}): Agent {
  return {
    id,
    workspace_id: "ws",
    runtime_id: "runtime-1",
    name: `agent ${id.slice(-2)}`,
    description: "desc",
    instructions: "do the work",
    avatar_url: null,
    runtime_mode: "local",
    runtime_config: {},
    custom_args: [],
    has_custom_env: false,
    custom_args_redacted: false,
    max_concurrent_tasks: 2,
    model: "model-a",
    thinking_level: "",
    service_tier: "",
    conversation_starters: [],
    archived_at: null,
    owner_id: "me",
    ...overrides,
  } as unknown as Agent;
}

const source = {
  id: SOURCE_SQUAD,
  name: "Source",
  description: "the source squad",
  instructions: "charter text",
  avatar_url: null,
  leader_id: OLD_LEAD,
  handoff_mode: "direct",
} as unknown as Squad;

const members: SquadMember[] = [
  { id: "m1", squad_id: SOURCE_SQUAD, member_type: "agent", member_id: OLD_LEAD, role: "leader", created_at: "" },
  { id: "m2", squad_id: SOURCE_SQUAD, member_type: "agent", member_id: OLD_WORKER, role: "member", created_at: "" },
  { id: "m3", squad_id: SOURCE_SQUAD, member_type: "member", member_id: HUMAN, role: "member", created_at: "" },
] as SquadMember[];

const handoffStep = (agentId: string) => ({
  status_key: "todo",
  handler: { type: "agent", id: agentId },
  instructions: "",
  transitions: [],
});

const workflow: IssueWorkflow = {
  id: ACTIVE_WORKFLOW,
  workspace_id: "ws",
  name: "A very long workflow name that goes on and on past the sixty four character limit",
  description: "wf desc",
  is_default: false,
  owner_id: "me",
  steps: [handoffStep(OLD_LEAD), handoffStep(OLD_WORKER)],
  created_at: "",
  updated_at: "",
  flow_config: {
    version: 2,
    switches: [],
    roles: [{ key: "worker", kind: "agent", bind: { agent_ids: [OLD_WORKER] } }],
  } as unknown as IssueWorkflow["flow_config"],
  template_ref: "flow_source@abc",
} as unknown as IssueWorkflow;

function makeClient(overrides: Partial<SquadCloneClient> = {}) {
  let nextAgent = 0;
  let nextWorkflow = 0;
  const client: SquadCloneClient = {
    listAgents: vi.fn(async () => [agent(OLD_LEAD), agent(OLD_WORKER)]),
    listAgentSkills: vi.fn(async () => [{ id: "skill-1" }] as never),
    createAgent: vi.fn(async (data) => {
      nextAgent += 1;
      return agent(`new-agent-${nextAgent}`, { name: data.name });
    }),
    createSquad: vi.fn(async (data) => ({ ...source, id: "new-squad", name: data.name, leader_id: data.leader_id }) as Squad),
    updateSquad: vi.fn(async () => source),
    listSquadMembers: vi.fn(async () => members),
    addSquadMember: vi.fn(async () => ({}) as SquadMember),
    listSquadSkills: vi.fn(async () => []),
    setSquadSkills: vi.fn(async () => []),
    listSquadPlugins: vi.fn(async () => []),
    setSquadPlugins: vi.fn(async () => []),
    getSquadCharter: vi.fn(async () => ({
      squad_id: SOURCE_SQUAD,
      mission: "mission",
      responsibilities: [],
      outputs: [{ key: "o", kind: "issue", kb_key: "", cadence_hint: "" }],
      boundaries: "",
      escalation: "",
      intake: "",
      response_hours: 48,
      operating_review_enabled: false,
      revision: 3,
    }) as never),
    updateSquadCharter: vi.fn(async () => ({}) as never),
    getSquadAutonomy: vi.fn(async () => ({ squad_id: SOURCE_SQUAD, level: 1 }) as never),
    setSquadAutonomy: vi.fn(async () => ({}) as never),
    listSquadWorkflows: vi.fn(async () => ({ active_workflow_id: ACTIVE_WORKFLOW, workflows: [workflow], total: 1 })),
    createIssueWorkflow: vi.fn(async () => {
      nextWorkflow += 1;
      return { id: `new-workflow-${nextWorkflow}` } as IssueWorkflow;
    }),
    setSquadActiveWorkflow: vi.fn(async () => ({})),
    ...overrides,
  };
  return client;
}

const canReadAll = () => true;

describe("cloneSquad", () => {
  it("copies the lead and the agent members as new agents and keeps the human member", async () => {
    const client = makeClient();

    const outcome = await cloneSquad(client, { source, name: "Copy", canReadAgentSecrets: canReadAll });

    expect(client.createAgent).toHaveBeenCalledTimes(2);
    expect(client.createSquad).toHaveBeenCalledWith(
      expect.objectContaining({ name: "Copy", leader_id: "new-agent-1", description: "the source squad" }),
    );
    expect(client.addSquadMember).toHaveBeenCalledTimes(2);
    expect(client.addSquadMember).toHaveBeenCalledWith("new-squad", {
      member_type: "agent",
      member_id: "new-agent-2",
      role: "member",
    });
    expect(client.addSquadMember).toHaveBeenCalledWith("new-squad", {
      member_type: "member",
      member_id: HUMAN,
      role: "member",
    });
    expect(outcome.issues).toEqual([]);
  });

  it("gives each copied agent a name that no other agent in the workspace has", async () => {
    const client = makeClient({
      listAgents: vi.fn(async () => [
        agent(OLD_LEAD, { name: "Lead" }),
        agent(OLD_WORKER, { name: "Worker" }),
        // An archived agent already holds the name the first copy would take.
        agent("55555555-0000-0000-0000-000000000001", { name: "Lead (Copy)", archived_at: "2026-01-01" }),
      ]),
    });

    await cloneSquad(client, { source, name: "Copy", canReadAgentSecrets: canReadAll });

    const names = (client.createAgent as ReturnType<typeof vi.fn>).mock.calls.map((c) => c[0].name);
    expect(names).toEqual(["Lead (Copy) (2)", "Worker (Copy)"]);
  });

  it("points the copied workflow at the new agents and leaves out the catalog reference", async () => {
    const client = makeClient();

    await cloneSquad(client, { source, name: "Copy", canReadAgentSecrets: canReadAll });

    const request = (client.createIssueWorkflow as ReturnType<typeof vi.fn>).mock.calls[0]?.[0];
    expect(request.squad_id).toBe("new-squad");
    expect(request.template_ref).toBeUndefined();
    expect(request.name.length).toBeLessThanOrEqual(64);
    expect(request.steps[0].handler).toEqual({ type: "agent", id: "new-agent-1" });
    expect(request.steps[1].handler).toEqual({ type: "agent", id: "new-agent-2" });
    expect(request.flow_config.roles[0].bind.agent_ids).toEqual(["new-agent-2"]);
    expect(client.setSquadActiveWorkflow).toHaveBeenCalledWith("new-squad", { workflow_id: "new-workflow-1" });
  });

  it("copies the charter with revision 0 and sets autonomy only when it is not the default", async () => {
    const client = makeClient({
      getSquadAutonomy: vi.fn(async () => ({ squad_id: SOURCE_SQUAD, level: 2 }) as never),
    });

    await cloneSquad(client, { source, name: "Copy", canReadAgentSecrets: canReadAll });

    expect(client.updateSquadCharter).toHaveBeenCalledWith(
      "new-squad",
      expect.objectContaining({ revision: 0, mission: "mission", outputs: [expect.objectContaining({ kind: "issue" })] }),
    );
    expect(client.setSquadAutonomy).toHaveBeenCalledWith("new-squad", {
      level: 2,
      reason: "Cloned from Source",
    });
  });

  it("stops before creating a squad when an agent cannot be copied", async () => {
    const client = makeClient({
      createAgent: vi.fn(async () => {
        throw new Error("agent limit reached");
      }),
    });

    await expect(
      cloneSquad(client, { source, name: "Copy", canReadAgentSecrets: canReadAll }),
    ).rejects.toThrow("agent limit reached");
    expect(client.createSquad).not.toHaveBeenCalled();
  });

  it("reports a failed step as an issue and still returns the squad", async () => {
    const client = makeClient({
      setSquadSkills: vi.fn(async () => {
        throw new Error("skill is gone");
      }),
      listSquadSkills: vi.fn(async () => [{ id: "skill-9", name: "x", description: "" }]),
    });

    const outcome = await cloneSquad(client, { source, name: "Copy", canReadAgentSecrets: canReadAll });

    expect(outcome.squad.id).toBe("new-squad");
    expect(outcome.issues).toEqual([{ kind: "skills", name: undefined, message: "skill is gone" }]);
  });

  it("does not send secrets the caller cannot read and reports them", async () => {
    const client = makeClient({
      listAgents: vi.fn(async () => [agent(OLD_LEAD, { has_custom_env: true, custom_args: ["****"], custom_args_redacted: true }), agent(OLD_WORKER)]),
    });

    const outcome = await cloneSquad(client, {
      source,
      name: "Copy",
      canReadAgentSecrets: (a) => a.id !== OLD_LEAD,
    });

    const leadRequest = (client.createAgent as ReturnType<typeof vi.fn>).mock.calls[0]?.[0];
    expect(leadRequest.copy_secrets_from_agent_id).toBeUndefined();
    expect(leadRequest.custom_args).toBeUndefined();
    expect(outcome.issues).toEqual([
      expect.objectContaining({ kind: "agent_secrets" }),
    ]);
  });

  it("skips autonomy and workflow steps when the squad has none to copy", async () => {
    const client = makeClient({
      listSquadWorkflows: vi.fn(async () => ({ active_workflow_id: null, workflows: [], total: 0 })),
    });

    await cloneSquad(client, { source, name: "Copy", canReadAgentSecrets: canReadAll });

    expect(client.createIssueWorkflow).not.toHaveBeenCalled();
    expect(client.setSquadActiveWorkflow).not.toHaveBeenCalled();
    expect(client.setSquadAutonomy).not.toHaveBeenCalled();
  });
});
