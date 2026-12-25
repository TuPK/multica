#!/usr/bin/env node
// Runs the SDLC-Audit squad with real agents on the demo project. It spends the tokens of the agents.
//
//   node e2e/sdlc-audit/rehearse.mjs --workspace <slug> --out <dir>
//     [--no-environment]      no test address in the profile
//     [--static-only]         ask for the documents and the code only
//     [--forms <dir>]         attach the organisation's forms in that folder (see forms.mjs)
//     [--pack-only]           only ask for the forms to be read
//     [--previous <issue>]    audit again after that request; needs the --out of a new folder
//     [--provider claude] [--model <id>] [--gate-model <id>] [--cli <path of delegora>]
//   node e2e/sdlc-audit/rehearse.mjs --resume <dir>     go on watching after an interruption
//
// Server and token come from DELEGORA_SERVER_URL and DELEGORA_TOKEN. The daemon must run on this machine.
// <dir>/rehearsal.json holds every object that was made and the times of every task; <dir>/.audit is the
// restored audit. Then: node e2e/sdlc-audit/grade.mjs <dir>
import { execFileSync, spawn } from "node:child_process";
import { existsSync, mkdirSync, openSync, readFileSync, readdirSync, writeFileSync } from "node:fs";
import { createServer } from "node:net";
import { basename, dirname, join, resolve } from "node:path";
import { fileURLToPath, pathToFileURL } from "node:url";
import { parseArgs } from "node:util";
import { build } from "./build-fixture.mjs";

const here = dirname(fileURLToPath(import.meta.url));
const root = resolve(here, "../..");
const { values: opt } = parseArgs({
  options: {
    workspace: { type: "string" }, out: { type: "string" }, resume: { type: "string" }, forms: { type: "string" }, previous: { type: "string" },
    "no-environment": { type: "boolean" }, "static-only": { type: "boolean" }, "pack-only": { type: "boolean" },
    provider: { type: "string", default: "claude" }, model: { type: "string" }, "gate-model": { type: "string" }, cli: { type: "string", default: "delegora" },
  },
});
const { DELEGORA_SERVER_URL: server, DELEGORA_TOKEN: token } = process.env;
if (!server || !token || !(opt.resume || (opt.workspace && opt.out))) {
  console.error("needs DELEGORA_SERVER_URL, DELEGORA_TOKEN, --workspace and --out (or --resume); see the head of this file");
  process.exit(1);
}
const dir = resolve(opt.resume ?? opt.out);
mkdirSync(dir, { recursive: true });
const logFile = join(dir, "rehearsal.json");
const log = existsSync(logFile) ? JSON.parse(readFileSync(logFile, "utf8")) : { options: opt, created: [], tasks: [] };
if (!opt.resume && log.request) throw new Error(`${dir} already holds a rehearsal; use --resume or another folder`);
const save = () => writeFileSync(logFile, `${JSON.stringify(log, null, 2)}\n`);
const made = (kind, id, name) => { log.created.push({ kind, id, name, at: new Date().toISOString() }); save(); };

/** The web client and the quickstart of this checkout, so the rehearsal installs what a person gets. */
async function app() {
  const entry = join(dir, "entry.ts");
  const core = (file) => JSON.stringify(join(root, "packages/core", file));
  writeFileSync(entry, `export { ApiClient } from ${core("api/client.ts")};
export { setCurrentWorkspace } from ${core("platform/workspace-storage.ts")};
export { runSquadQuickstart } from ${core("squads/quickstart.ts")};
export { SQUAD_TEMPLATES } from ${core("squads/templates.ts")};`);
  const out = join(dir, "bundle.mjs");
  execFileSync(join(root, "node_modules/.bin/esbuild"), [entry, "--bundle", "--platform=node", "--format=esm", "--loader:.md=text", `--outfile=${out}`, "--log-level=error",
    "--banner:js=import{createRequire}from'node:module';const require=createRequire(import.meta.url);"], { stdio: "inherit" });
  return import(pathToFileURL(out).href);
}

const freePort = () => new Promise((done) => {
  const s = createServer().listen(0, "127.0.0.1", () => { const { port } = s.address(); s.close(() => done(port)); });
});

function startDemo(port) {
  const demo = spawn(process.execPath, [join(here, "fixture/v2/server.mjs")], {
    env: { PATH: process.env.PATH, PORT: String(port) }, detached: true, stdio: ["ignore", openSync(join(dir, "demo.log"), "a"), "inherit"],
  });
  demo.unref();
  log.demo = { pid: demo.pid, port };
  save();
}

const { ApiClient, setCurrentWorkspace, runSquadQuickstart, SQUAD_TEMPLATES } = await app();
const api = new ApiClient(server);
api.setToken(token);
const slug = opt.workspace ?? log.options.workspace;
const workspace = (await api.listWorkspaces()).find((w) => w.slug === slug);
if (!workspace) throw new Error(`no workspace ${slug}`);
setCurrentWorkspace(slug, workspace.id);

async function start() {
  const template = SQUAD_TEMPLATES.find((t) => t.id === "sdlc_audit");
  const runtime = (await api.listRuntimes({ workspace_id: workspace.id })).find((r) => r.provider === opt.provider && r.status === "online" && r.daemon_id);
  if (!runtime) throw new Error(`no online ${opt.provider} runtime in ${slug}`);
  const setup = await runSquadQuickstart(api, template, { runtimeId: runtime.id, createWorkflow: true });
  log.quickstart = setup;
  const failed = [setup.squad, setup.skills, setup.workflow, ...setup.agents].filter((s) => s?.status === "failed" || s?.status === "partial");
  save();
  if (failed.length) throw new Error(`the quickstart did not finish: ${JSON.stringify(failed)}`);
  const agents = (await api.listAgents()).filter((a) => setup.agents.some((s) => s.name === a.name));
  for (const a of setup.agents) if (a.status === "created") made("agent", agents.find((x) => x.name === a.name)?.id, a.name);
  const squad = (await api.listSquads()).find((s) => s.name === template.name);
  if (setup.squad.status === "created") made("squad", squad.id, squad.name);
  for (const a of agents) {
    const model = a.name === "Audit Evidence Gate" ? (opt["gate-model"] ?? opt.model) : opt.model;
    if (model && a.model !== model) await api.updateAgent(a.id, { model });
  }
  const runner = agents.find((a) => a.name === "Audit Test Runner");
  await api.updateAgentEnv(runner.id, { custom_env: { DEMO_USER: "tester", DEMO_PASSWORD: "demo-pass" } });

  const files = [];
  if (!opt["pack-only"]) {
    const shop = join(dir, "shop");
    build(shop);
    const profile = ["version: 1", "product: { name: Demo Shop, code: DS, system: shop-main, site: test }", "source: { baseline_ref: v1.0.0, target_ref: v1.1.0 }",
      "documents: { path: ., evidence_path: ./evidence }"];
    if (!opt["no-environment"]) {
      startDemo(await freePort());
      profile.push(`environment: { base_url: "http://127.0.0.1:${log.demo.port}", allowed_hosts: ["127.0.0.1"], login: { user_env: DEMO_USER, password_env: DEMO_PASSWORD } }`);
    }
    if (opt.previous) profile.push(`history: { previous_run: ${opt.previous} }`);
    writeFileSync(join(dir, "audit-profile.yaml"), `${profile.join("\n")}\n`);
    files.push(join(dir, "audit-profile.yaml"));
    const project = await api.createProject({ title: `E2E-AUDIT ${basename(dir)}` });
    made("project", project.id, project.title);
    await api.createProjectResource(project.id, {
      resource_type: "local_directory", resource_ref: { local_path: shop, daemon_id: runtime.daemon_id, label: "shop", execution_mode: "snapshot" },
    });
    log.project = project.id;
  }
  if (opt.forms) files.push(...readdirSync(opt.forms, { recursive: true, withFileTypes: true }).filter((f) => f.isFile()).map((f) => join(f.parentPath, f.name)));
  const attachments = [];
  for (const f of files) attachments.push((await api.uploadFile(new File([readFileSync(f)], basename(f)))).id);
  const ask = opt["pack-only"] ? "Cập nhật bộ biểu mẫu" : opt["static-only"] ? "Audit dự án cho tôi, chỉ kiểm hồ sơ và mã nguồn, không chạy test" : opt.previous ? `Audit lại dự án sau khắc phục, lần trước là ${opt.previous}` : "Audit toàn bộ dự án cho tôi";
  // It waits in the backlog until the permission for the load test is there.
  const request = await api.createIssue({ title: ask, status: "backlog", assignee_type: "squad", assignee_id: squad.id, attachment_ids: attachments, ...(log.project ? { project_id: log.project } : {}) });
  made("issue", request.id, `${request.identifier} ${ask}`);
  if (log.demo) {
    const expires = new Date(Date.now() + 2 * 86400e3).toISOString().slice(0, 10);
    await api.createComment(request.id, `AUDIT LOAD AUTHORIZATION\nhosts: 127.0.0.1\nmax_users: 5\nmax_minutes: 15\nwindow: 00:00-23:59 Asia/Ho_Chi_Minh\nexpires: ${expires}`);
  }
  await api.updateIssue(request.id, { status: "todo" });
  log.request = { id: request.id, identifier: request.identifier, started: new Date().toISOString() };
  save();
}

/** One look at the request, its tasks and their runs; true when it needs nobody but a person. */
async function look() {
  const [request, { issues }, runs] = await Promise.all([api.getIssue(log.request.id), api.listChildIssues(log.request.id), api.listTasksByIssue(log.request.id, true)]);
  const flow = await api.getIssueFlow(log.request.id);
  log.request.status = request.status;
  log.request.step = flow.step;
  const rows = new Map(flow.tasks.map((t) => [t.issue_id, t]));
  log.tasks = issues.map((i) => {
    const row = rows.get(i.id);
    const mine = runs.filter((r) => r.issue_id === i.id);
    const first = mine.map((r) => r.started_at).filter(Boolean).sort()[0];
    const last = mine.map((r) => r.completed_at).filter(Boolean).sort().at(-1);
    return {
      key: row?.task ?? i.title, step: row?.step, round: row?.round ?? 0, outcome: row?.outcome ?? undefined, identifier: i.identifier, title: i.title, status: i.status, started: first, ended: ["done", "blocked", "cancelled"].includes(i.status) ? last : undefined,
      runs: mine.map((r) => ({ id: r.id, status: r.status, error: r.error ?? undefined, started: r.started_at, ended: r.completed_at })),
      waitedForFolder: log.tasks.find((t) => t.identifier === i.identifier)?.waitedForFolder || mine.some((r) => r.status === "waiting_local_directory"),
    };
  });
  log.leadRuns = runs.filter((r) => r.issue_id === log.request.id).map((r) => ({ id: r.id, status: r.status, error: r.error ?? undefined, started: r.started_at, ended: r.completed_at }));
  save();
  return ["in_review", "blocked", "done", "cancelled"].includes(request.status);
}

if (!log.request) await start();
console.log(`${log.request.identifier} in ${slug}; log: ${logFile}`);
let shown = "";
for (;;) {
  const over = await look().catch((err) => { console.error(String(err)); return false; });
  const line = log.tasks.map((t) => `${t.key}:${t.status}`).sort().join(" ");
  if (line !== shown) console.log(new Date().toISOString().slice(11, 19), log.request.status, (shown = line));
  if (over) break;
  await new Promise((r) => setTimeout(r, 15_000));
}
log.request.ended = new Date().toISOString();
save();
if (log.demo) try { process.kill(log.demo.pid); } catch { /* it ended by itself */ }
if (!log.options["pack-only"]) {
  // The last report set the squad attached, wherever in the request.
  const { issues } = await api.listChildIssues(log.request.id);
  const files = (await Promise.all([log.request.id, ...issues.map((i) => i.id)].map((id) => api.listAttachments(id)))).flat();
  for (const name of ["bo-bao-cao.zip", "bo-bao-cao-attt.zip"]) {
    const last = files.filter((f) => f.filename === name).sort((a, b) => a.created_at.localeCompare(b.created_at)).at(-1);
    if (!last) { console.log(`no ${name} was attached`); continue; }
    const env = { ...process.env, DELEGORA_WORKSPACE_ID: workspace.id };
    execFileSync(opt.cli, ["attachment", "download", last.id, "-o", dir], { stdio: ["ignore", "ignore", "inherit"], env });
    const into = join(dir, "report", basename(name, ".zip"));
    mkdirSync(into, { recursive: true });
    execFileSync("unzip", ["-qo", join(dir, name), "-d", into], { stdio: "inherit" });
  }
  execFileSync(opt.cli, ["audit", "restore", "--no-code", "--issue", log.request.identifier, "--dir", join(dir, ".audit")], {
    stdio: ["ignore", "ignore", "inherit"], env: { ...process.env, DELEGORA_WORKSPACE_ID: workspace.id },
  });
}
console.log(`ended as ${log.request.status}`);
