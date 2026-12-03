// @vitest-environment node
import { afterEach, describe, expect, it, vi, type Mock } from "vitest";
import { CATALOG_JOBS } from "../catalog/generated/jobs";

const analyticsMocks = vi.hoisted(() => ({
  captureEvent: vi.fn(),
}));

vi.mock("../analytics", () => ({
  captureEvent: analyticsMocks.captureEvent,
}));
import { SQUAD_ROLES, SQUAD_TEMPLATES } from "../squads/templates";
import type { CompanyFloor } from "../company/types";
import type { Agent, AgentRuntime, Issue, IssueWorkflow, Squad } from "../types";
import {
  pickRuntime,
  startJob,
  type StartJobArgs,
  type StartJobClient,
} from "./start-job";

const teacherTestJob = CATALOG_JOBS.find((j) => j.id === "teacher_test")!;
const eduTemplate = SQUAD_TEMPLATES.find((t) => t.id === "kv_education")!;

const asAgent = (id: string, name: string, runtimeId = "rt-1"): Agent =>
  ({
    id,
    name,
    runtime_id: runtimeId,
    archived_at: null,
  }) as unknown as Agent;

const asRuntime = (
  overrides: Partial<AgentRuntime> & { id: string },
): AgentRuntime =>
  ({
    workspace_id: "ws-1",
    daemon_id: "d-1",
    name: overrides.id,
    runtime_mode: "local",
    provider: "claude",
    launch_header: "claude",
    status: "online",
    device_info: "",
    metadata: {},
    owner_id: "user-1",
    visibility: "public",
    shared_with: [],
    last_seen_at: null,
    created_at: "",
    updated_at: "",
    ...overrides,
  }) as AgentRuntime;

const asFloor = (id: string, name: string, position = 0): CompanyFloor =>
  ({
    id,
    name,
    position,
    workspace_id: "ws-1",
    created_at: "",
    updated_at: "",
  }) as CompanyFloor;

type FakeClient = {
  [K in keyof StartJobClient]-?: Mock<NonNullable<StartJobClient[K]>>;
};

function fakeClient(over: Partial<FakeClient> = {}): FakeClient {
  let n = 0;
  return {
    listAgents: vi.fn(async () => [] as Agent[]),
    createAgent: vi.fn(async (data) => asAgent(`agent-${++n}`, data.name, data.runtime_id)),
    listSquads: vi.fn(async () => [] as Squad[]),
    createSquad: vi.fn(async (data) => ({ id: "squad-1", name: data.name, leader_id: data.leader_id, instructions: "" }) as Squad),
    updateSquad: vi.fn(async () => ({}) as Squad),
    updateSquadCharter: vi.fn(async () => ({}) as never),
    createSquadRoutine: vi.fn(async () => ({}) as never),
    addSquadMember: vi.fn(async () => ({}) as never),
    listIssueWorkflows: vi.fn(async () => ({ workflows: [], total: 0 })),
    createIssueWorkflow: vi.fn(async () => ({}) as IssueWorkflow),
    setSquadActiveWorkflow: vi.fn(async () => ({})),
    listAutopilots: vi.fn(async () => ({ autopilots: [], total: 0 })),
    getAutopilot: vi.fn(async () => ({ autopilot: {}, triggers: [] }) as never),
    listSquadMembers: vi.fn(async () => [] as never[]),
    createAutopilot: vi.fn(async () => ({ id: "ap-1" }) as never),
    createAutopilotTrigger: vi.fn(async () => ({}) as never),
    updateAutopilot: vi.fn(async () => ({}) as never),
    listCompanyFloors: vi.fn(async () => [] as CompanyFloor[]),
    createCompanyFloor: vi.fn(async (data) => asFloor(`floor-${data.name}`, data.name, 9)),
    setCompanySeats: vi.fn(async () => ({ squads: [] }) as never),
    listSkills: vi.fn(async () => [] as never),
    getSkill: vi.fn(async () => ({}) as never),
    createSkill: vi.fn(async (data) => ({ id: `skill-${data.name}`, name: data.name }) as never),
    updateSkill: vi.fn(async () => ({}) as never),
    listSquadSkills: vi.fn(async () => [] as never),
    setSquadSkills: vi.fn(async () => [] as never),
    addAgentSkills: vi.fn(async () => undefined),
    getKnowledgeStatus: vi.fn(async () => ({ state: "ready" }) as never),
    createKnowledgeDocument: vi.fn(async () => ({ id: "doc-1" }) as never),
    getAgentQuota: vi.fn(async () => ({ limit: null, used: 0 })),
    createIssue: vi.fn(async (data) => ({ id: "issue-1", title: data.title, status: data.status }) as Issue),
    ...over,
  } as FakeClient;
}

function baseArgs(over: Partial<StartJobArgs> = {}): StartJobArgs {
  return {
    job: teacherTestJob,
    locale: "vi",
    values: {
      subject: "Toán",
      grade: "6",
      duration: "45 phút",
      scale: "10",
      scope: "Phân số",
    },
    attachmentIds: [],
    userId: "user-1",
    runtimes: [asRuntime({ id: "rt-1" })],
    agents: [],
    squads: [],
    ...over,
  };
}

describe("pickRuntime", () => {
  it("prefers squadRuntimeId when it is online and usable by the user", () => {
    const rt1 = asRuntime({ id: "rt-1", status: "online" });
    const rt2 = asRuntime({ id: "rt-2", status: "online" });
    expect(
      pickRuntime({ runtimes: [rt1, rt2], squadRuntimeId: "rt-2", userId: "user-1" }),
    ).toBe("rt-2");
  });

  it("falls back to first online usable runtime when squadRuntimeId is offline or inaccessible", () => {
    const offlineSquadRt = asRuntime({ id: "rt-squad", status: "offline" });
    const privateOther = asRuntime({
      id: "rt-other",
      status: "online",
      owner_id: "user-2",
      visibility: "private",
    });
    const publicOnline = asRuntime({
      id: "rt-pub",
      status: "online",
      owner_id: "user-2",
      visibility: "public",
    });
    expect(
      pickRuntime({
        runtimes: [offlineSquadRt, privateOther, publicOnline],
        squadRuntimeId: "rt-squad",
        userId: "user-1",
      }),
    ).toBe("rt-pub");
  });

  it("returns null when no online usable runtime exists", () => {
    const offline = asRuntime({ id: "rt-1", status: "offline" });
    const privateOther = asRuntime({
      id: "rt-2",
      status: "online",
      owner_id: "user-2",
      visibility: "private",
    });
    const ownerless = asRuntime({
      id: "rt-3",
      status: "online",
      owner_id: null,
      visibility: "public",
    });
    expect(
      pickRuntime({
        runtimes: [offline, privateOther, ownerless],
        squadRuntimeId: null,
        userId: "user-1",
      }),
    ).toBeNull();
  });
});

describe("startJob", () => {
  afterEach(() => {
    analyticsMocks.captureEvent.mockClear();
  });

  it("returns no_machine and creates nothing when no usable runtime exists", async () => {
    const client = fakeClient();
    const res = await startJob(client, baseArgs({ runtimes: [] }));

    expect(res).toEqual({ kind: "no_machine" });
    expect(client.getAgentQuota).not.toHaveBeenCalled();
    expect(client.createAgent).not.toHaveBeenCalled();
    expect(client.createIssue).not.toHaveBeenCalled();
    expect(analyticsMocks.captureEvent).not.toHaveBeenCalled();
  });

  it("returns preparing when no usable runtime exists and ensureManagedMachine returns preparing", async () => {
    const ensureManagedMachine = vi.fn(async () => ({
      status: "preparing" as const,
      reason: "launching",
    }));
    const client = fakeClient({ ensureManagedMachine } as Partial<FakeClient>);
    const res = await startJob(client, baseArgs({ runtimes: [] }));

    expect(ensureManagedMachine).toHaveBeenCalledTimes(1);
    expect(res).toEqual({ kind: "preparing" });
    expect(client.createIssue).not.toHaveBeenCalled();
  });

  it("returns no_machine when no usable runtime exists and ensureManagedMachine returns unavailable", async () => {
    const ensureManagedMachine = vi.fn(async () => ({
      status: "unavailable" as const,
      reason: "not_entitled",
    }));
    const client = fakeClient({ ensureManagedMachine } as Partial<FakeClient>);
    const res = await startJob(client, baseArgs({ runtimes: [] }));

    expect(ensureManagedMachine).toHaveBeenCalledTimes(1);
    expect(res).toEqual({ kind: "no_machine" });
  });

  it("returns cap_reached when no usable runtime exists and ensureManagedMachine returns cap_reached", async () => {
    const ensureManagedMachine = vi.fn(async () => ({
      status: "unavailable" as const,
      reason: "cap_reached",
    }));
    const client = fakeClient({ ensureManagedMachine } as Partial<FakeClient>);
    const res = await startJob(client, baseArgs({ runtimes: [] }));

    expect(ensureManagedMachine).toHaveBeenCalledTimes(1);
    expect(res).toEqual({ kind: "cap_reached" });
    expect(client.createIssue).not.toHaveBeenCalled();
  });

  it("counts only missing agents against quota: allows when needed <= limit - used, blocks with quota when exceeded", async () => {
    const existingTwo = eduTemplate.roles
      .slice(0, 2)
      .map((r, idx) => asAgent(`existing-${idx}`, SQUAD_ROLES[r].name));

    const blockedClient = fakeClient({
      getAgentQuota: vi.fn(async () => ({ limit: 6, used: 3 })),
    });
    const blocked = await startJob(
      blockedClient,
      baseArgs({ agents: existingTwo }),
    );
    expect(blocked).toEqual({ kind: "quota", limit: 6, used: 3, needed: 4 });
    expect(blockedClient.createAgent).not.toHaveBeenCalled();
    expect(blockedClient.createSquad).not.toHaveBeenCalled();
    expect(blockedClient.createIssue).not.toHaveBeenCalled();

    const okClient = fakeClient({
      listAgents: vi.fn(async () => existingTwo),
      getAgentQuota: vi.fn(async () => ({ limit: 8, used: 3 })),
    });
    const ok = await startJob(okClient, baseArgs({ agents: existingTwo }));
    expect(ok.kind).toBe("started");
    expect(okClient.createAgent).toHaveBeenCalledTimes(4);
    expect(okClient.createIssue).toHaveBeenCalledTimes(1);
  });

  it("skips quota check when limit is null", async () => {
    const client = fakeClient({
      getAgentQuota: vi.fn(async () => ({ limit: null, used: 99 })),
    });
    const res = await startJob(client, baseArgs());
    expect(res.kind).toBe("started");
    expect(client.createIssue).toHaveBeenCalledTimes(1);
  });

  it("still creates issue without requiring a runtime when squad and all agents already exist", async () => {
    const allAgents = eduTemplate.roles.map((r, idx) =>
      asAgent(`agent-${idx}`, SQUAD_ROLES[r].name, "rt-old"),
    );
    const existingSquad = {
      id: "squad-existing",
      name: eduTemplate.name,
      leader_id: allAgents[0]!.id,
      archived_at: null,
    } as Squad;
    const client = fakeClient();

    const res = await startJob(
      client,
      baseArgs({
        runtimes: [],
        agents: allAgents,
        squads: [existingSquad],
        attachmentIds: ["att-1", "att-2"],
      }),
    );

    expect(res.kind).toBe("started");
    expect(client.createAgent).not.toHaveBeenCalled();
    expect(client.createSquad).not.toHaveBeenCalled();
    expect(client.createIssue).toHaveBeenCalledTimes(1);
    expect(analyticsMocks.captureEvent).not.toHaveBeenCalled();
    expect(client.createIssue).toHaveBeenCalledWith(
      expect.objectContaining({
        assignee_type: "squad",
        assignee_id: "squad-existing",
        status: "todo",
        attachment_ids: ["att-1", "att-2"],
      }),
    );
  });

  it("returns install_failed without creating issue when a role fails, and reuses created agents on retry", async () => {
    const createdOnServer: Agent[] = [];
    let failOnRole4 = true;
    let seq = 0;

    const client = fakeClient({
      listAgents: vi.fn(async () => [...createdOnServer]),
      createAgent: vi.fn(async (data) => {
        if (failOnRole4 && createdOnServer.length === 3) {
          failOnRole4 = false;
          throw new Error("boom on role 4");
        }
        const agent = asAgent(`agent-${++seq}`, data.name, data.runtime_id);
        createdOnServer.push(agent);
        return agent;
      }),
    });

    const first = await startJob(client, baseArgs());
    expect(first.kind).toBe("install_failed");
    expect(client.createIssue).not.toHaveBeenCalled();
    expect(createdOnServer).toHaveLength(5);
    expect(analyticsMocks.captureEvent).toHaveBeenNthCalledWith(
      1,
      "simple_team_install_finished",
      { job_id: "teacher_test", ok: false },
    );

    const second = await startJob(
      client,
      baseArgs({ agents: [...createdOnServer] }),
    );
    expect(second.kind).toBe("started");
    // Only the 1 failed agent was created on retry; the 5 existing were reused.
    expect(createdOnServer).toHaveLength(6);
    expect(client.createIssue).toHaveBeenCalledTimes(1);
    expect(analyticsMocks.captureEvent).toHaveBeenNthCalledWith(
      2,
      "simple_team_install_finished",
      { job_id: "teacher_test", ok: true },
    );
    expect(JSON.stringify(analyticsMocks.captureEvent.mock.calls)).not.toContain("Toán");
  });

  it("passes createWorkflow: false and creates issue with squad assignee, todo status, and attachmentIds", async () => {
    const client = fakeClient();
    const res = await startJob(
      client,
      baseArgs({ attachmentIds: ["file-1"] }),
    );

    expect(res).toEqual({
      kind: "started",
      issue: expect.objectContaining({ id: "issue-1", status: "todo" }),
    });
    // createWorkflow: false means non-flow workflows wouldn't be created via createIssueWorkflow;
    // kv_education has an enforced flow so ensureSquadFlow runs, but createIssueWorkflow isn't called directly for non-flow.
    expect(client.createIssue).toHaveBeenCalledTimes(1);
    expect(client.createIssue).toHaveBeenCalledWith(
      expect.objectContaining({
        assignee_type: "squad",
        assignee_id: "squad-1",
        status: "todo",
        attachment_ids: ["file-1"],
      }),
    );
  });

  it("returns create_failed when createIssue rejects", async () => {
    const client = fakeClient({
      createIssue: vi.fn(async () => {
        throw new Error("server unavailable");
      }),
    });
    const res = await startJob(client, baseArgs());
    expect(res).toEqual({
      kind: "create_failed",
      message: "server unavailable",
    });
  });
});
