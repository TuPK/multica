// Schema 2 flows: `flow.doc` is the workflow document the server stores (issueworkflow.FlowDoc), with
// role keys instead of agents. The Go tests run the server's own validation on it
// (TestCatalogSchema2FlowsPassValidateFlowDoc); this is what the catalog tool can tell on its own.
import { isNonEmptyString, isObject } from "./validate-shared.mjs";

const DOC_LIMITS = { steps: 40, tasks: 12, nameRunes: 40 };
const KEY = /^[a-z][a-z0-9_]{0,31}$/;

/** What flows.json holds for a schema 2 flow on top of the fields every flow has. */
export function flowDocFields(flow) {
  if (flow.doc === undefined) return {};
  return {
    config: { version: 2 },
    steps: [],
    ...(flow.name === undefined ? {} : { name: flow.name }),
    ...(flow.auto === undefined ? {} : { auto: flow.auto }),
    doc: flow.doc,
  };
}

export function validateFlowDoc(flow, squad, err) {
  if (flow.steps !== undefined || flow.config !== undefined) return err("a flow has either steps and config, or a doc, not both");
  if (flow.name !== undefined && (!isNonEmptyString(flow.name) || [...flow.name].length > DOC_LIMITS.nameRunes)) err(`flow.name must be 1-${DOC_LIMITS.nameRunes} characters`);
  if (flow.auto !== undefined && typeof flow.auto !== "boolean") err("flow.auto must be true or false");
  const { doc } = flow;
  if (!isObject(doc) || doc.version !== 2) return err("flow.doc must be a workflow document of version 2");
  if (!Array.isArray(doc.steps) || doc.steps.length === 0 || doc.steps.length > DOC_LIMITS.steps) return err(`flow.doc.steps must list 1-${DOC_LIMITS.steps} steps`);

  const squadRoles = new Set((squad?.roles ?? []).map((r) => r.key));
  const declared = new Set();
  for (const role of doc.roles ?? []) {
    if (declared.has(role.key)) err(`doc role ${role.key} is listed twice`);
    declared.add(role.key);
    if (squad && !squadRoles.has(role.key)) err(`doc role "${role.key}" is not a role of squad ${flow.squad}`);
    if (squad && role.key === squad.leader) err(`doc role "${role.key}" is the squad leader; the leader plans and does not take tasks`);
    if (role.bind !== undefined) err(`doc role ${role.key} is bound to agents; the server binds it when a squad installs the flow`);
  }

  const used = new Set();
  const stepKeys = new Set();
  const taskKeys = new Set();
  for (const step of doc.steps) {
    if (!isObject(step) || !KEY.test(step.key ?? "")) { err(`doc step key ${JSON.stringify(step?.key)} must match ${KEY}`); continue; }
    if (stepKeys.has(step.key)) err(`doc step ${step.key} is listed twice`);
    stepKeys.add(step.key);
    const tasks = step.tasks ?? [];
    if (!Array.isArray(tasks) || tasks.length > DOC_LIMITS.tasks) { err(`doc step ${step.key}: tasks must be a list of at most ${DOC_LIMITS.tasks}`); continue; }
    for (const task of tasks) {
      if (!isObject(task) || !KEY.test(task.key ?? "")) { err(`doc step ${step.key}: task key ${JSON.stringify(task?.key)} must match ${KEY}`); continue; }
      if (taskKeys.has(task.key)) err(`doc task ${task.key} is listed twice`);
      taskKeys.add(task.key);
      if (!declared.has(task.role)) err(`doc task ${task.key}: role "${task.role}" is not a role of the doc`);
      used.add(task.role);
    }
  }
  for (const role of squadRoles) if (role !== squad.leader && !used.has(role)) err(`role ${role} is never used by a task; give it work or drop it from the squad`);
}
