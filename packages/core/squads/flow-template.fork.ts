import { flowTemplateRef } from "../catalog/flows";
import type { CatalogFlow } from "../catalog/types";
import type { InstallFlowTemplateRequest, IssueWorkflow } from "../types";
import type { SquadRoleKey } from "./templates";

/** The call that puts a schema 2 flow of the catalog on a squad; the web client satisfies it as is. */
export interface FlowTemplateClient {
  installSquadFlowTemplate(squadId: string, data: InstallFlowTemplateRequest): Promise<IssueWorkflow>;
}

/**
 * Has the server make the workflow row of a schema 2 flow, or find the one the squad has from the same
 * revision and the same agents. The document is the server's own: the client says who has which role.
 */
export async function installFlowTemplate(
  client: FlowTemplateClient,
  args: {
    flow: CatalogFlow;
    squadId: string;
    agentIds: Partial<Record<SquadRoleKey, string>>;
    /** The workspace's workflows before the call; a row among them was not made by it. */
    workflows: readonly Pick<IssueWorkflow, "id">[];
  },
): Promise<{ status: "created" | "existing"; workflowId: string }> {
  const agents: Record<string, string> = {};
  for (const role of args.flow.doc?.roles ?? []) {
    const id = args.agentIds[role.key as SquadRoleKey];
    if (!id) throw new Error("a flow task has no agent to hand to");
    agents[role.key] = id;
  }
  let row: IssueWorkflow;
  try {
    row = await client.installSquadFlowTemplate(args.squadId, { template_ref: flowTemplateRef(args.flow), agents });
  } catch (err) {
    const { status, body } = (err ?? {}) as { status?: number; body?: { code?: unknown } | null };
    if (status === 404 && !body?.code) throw new Error("this server cannot install the squad's flow; update the server");
    if (status === 403) throw new Error("a workspace admin must install the squad's flow");
    throw err;
  }
  if (!row.id) throw new Error("the server did not return the squad's workflow");
  return { status: args.workflows.some((w) => w.id === row.id) ? "existing" : "created", workflowId: row.id };
}
