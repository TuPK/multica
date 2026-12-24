// @vitest-environment node
import { describe, expect, it, vi } from "vitest";
import { ApiClient, ApiError } from "../api/client";
import type { CatalogFlow } from "../catalog/types";
import type { IssueWorkflow } from "../types";
import { installFlowTemplate } from "./flow-template.fork";
import { ensureSquadFlow, type FlowWorkflowClient } from "./flow-workflow";

const flow = (rev = "abcd1234"): CatalogFlow => ({
  id: "flow_demo",
  version: "1.0.0",
  rev,
  squad: "demo",
  config: { version: 2 },
  steps: [],
  doc: { version: 2, roles: [{ key: "analyst", kind: "agent" }, { key: "developer", kind: "agent" }], steps: [] },
});
const agentIds = { analyst: "a-1", developer: "a-2" };

/** A server that has the from-template route and keeps the rows it made. */
function fakeClient(over: Partial<Record<keyof FlowWorkflowClient, unknown>> = {}) {
  const rows: Partial<IssueWorkflow>[] = [];
  return {
    rows,
    listIssueWorkflows: vi.fn(async () => ({ workflows: [...rows], total: rows.length })),
    createIssueWorkflow: vi.fn(async (data: { template_ref?: string }) => ({ id: "old-path", template_ref: data.template_ref })),
    installSquadFlowTemplate: vi.fn(async (_squad: string, data: { template_ref: string }) => {
      const found = rows.find((r) => r.template_ref === data.template_ref);
      if (found) return found;
      const row = { id: `wf-${rows.length + 1}`, template_ref: data.template_ref };
      rows.push(row);
      return row;
    }),
    setSquadActiveWorkflow: vi.fn(async () => ({})),
    ...over,
  };
}
const as = (c: ReturnType<typeof fakeClient>) => c as unknown as FlowWorkflowClient;
const ensure = (c: ReturnType<typeof fakeClient>, f: CatalogFlow, activeWorkflowId: string | null = null) =>
  ensureSquadFlow(as(c), { flow: f, squadId: "s-1", squadName: "Demo", activeWorkflowId, agentIds });

describe("installing a schema 2 flow", () => {
  it("names the flow and who has which role, and makes the row the squad's workflow", async () => {
    const client = fakeClient();
    expect(await ensure(client, flow())).toEqual({ status: "created", workflowId: "wf-1" });
    expect(client.installSquadFlowTemplate).toHaveBeenCalledWith("s-1", { template_ref: "flow_demo@abcd1234", agents: agentIds });
    expect(client.setSquadActiveWorkflow).toHaveBeenCalledWith("s-1", { workflow_id: "wf-1" });
    expect(client.createIssueWorkflow).not.toHaveBeenCalled();

    expect(await ensure(client, flow(), "wf-1")).toEqual({ status: "existing", workflowId: "wf-1" });
    expect(client.setSquadActiveWorkflow).toHaveBeenCalledTimes(1);
  });

  it("moves a squad to a new revision without touching the old row", async () => {
    const client = fakeClient();
    await ensure(client, flow());
    const before = structuredClone(client.rows[0]);
    expect(await ensure(client, flow("ffff0000"), "wf-1")).toEqual({ status: "created", workflowId: "wf-2" });
    expect(client.rows[0]).toEqual(before);
  });

  it("keeps schema 1 flows on the old path", async () => {
    const client = fakeClient();
    await ensure(client, { ...flow(), config: { version: 1 }, doc: undefined });
    expect(client.createIssueWorkflow).toHaveBeenCalledTimes(1);
    expect(client.installSquadFlowTemplate).not.toHaveBeenCalled();
  });

  it("does not ask the server when a role has no agent", async () => {
    const client = fakeClient();
    await expect(installFlowTemplate(as(client), { flow: flow(), squadId: "s-1", agentIds: { analyst: "a-1" }, workflows: [] })).rejects.toThrow(/no agent/);
    expect(client.installSquadFlowTemplate).not.toHaveBeenCalled();
  });

  it("reports a clear failure when the server has no from-template route", async () => {
    const failing = (err: unknown) => ensure(fakeClient({ installSquadFlowTemplate: vi.fn(async () => { throw err; }) }), flow());
    await expect(failing(new ApiError("404 page not found", 404, "Not Found"))).rejects.toThrow(/update the server/);
    // The server's own 404 says which side is old, so its text is kept.
    await expect(failing(new ApiError("no such flow", 404, "Not Found", { code: "flow_template_unknown" }))).rejects.toThrow(/no such flow/);
    await expect(failing(new ApiError("forbidden", 403, "Forbidden", { code: "flow_workflow_forbidden" }))).rejects.toThrow(/workspace admin/);
  });

  it("fails on an answer without a workflow", async () => {
    vi.stubGlobal("fetch", vi.fn(async () => new Response(JSON.stringify({ unexpected: true }), { status: 201 })));
    try {
      const client = new ApiClient("https://api.example.test");
      const args = { flow: flow(), squadId: "s-1", agentIds, workflows: [] };
      await expect(installFlowTemplate(client, args)).rejects.toThrow(/did not return/);
    } finally {
      vi.unstubAllGlobals();
    }
  });
});
