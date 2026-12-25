import { expect } from "@playwright/test";
import type { TestApiClient } from "./fixtures";
import { apiRaw, type Session } from "./phase4-helpers";

export interface DaemonTask {
  id: string;
  agent_id: string;
  issue_id: string;
  wakeup_system_rule?: string;
}

/** How a fake run ends: an error text fails it. */
export type RunResult = void | { error: string; reason: string };

/**
 * A daemon that claims, starts and ends runs through the real routes, without any agent tool.
 * Time passes by moving the recorded times of the project back; the product has no clock to set.
 */
export class WatchedProject {
  private readonly dead = new Set<string>();
  readonly leadRuns: string[] = [];

  constructor(
    private readonly api: TestApiClient,
    private readonly session: Session,
    readonly projectId: string,
    private readonly runtimes: string[],
    private readonly run: (task: DaemonTask) => Promise<RunResult>,
  ) {}

  private async post(path: string, body: unknown) {
    const res = await apiRaw(this.session, "POST", path, body);
    const text = await res.text();
    expect(res.ok, `${path}: ${res.status} ${text}`).toBe(true);
    return text ? JSON.parse(text) : {};
  }

  /** The machine stops: it claims nothing and sends no heartbeat. */
  async stopMachine(runtime: string) {
    this.dead.add(runtime);
    await this.api.queryDb("UPDATE agent_runtime SET status = 'offline', last_seen_at = now() - interval '3 hours' WHERE id = $1", [runtime]);
  }

  startMachine(runtime: string) {
    this.dead.delete(runtime);
  }

  /** Runs everything that is queued, and what those runs start, until nothing is left. */
  async work() {
    let errors = 0;
    for (let idle = 0; idle < 2; ) {
      const alive = this.runtimes.filter((id) => !this.dead.has(id));
      await this.api.queryDb("UPDATE agent_runtime SET status = 'online', last_seen_at = now() WHERE id = ANY($1::uuid[])", [alive]);
      let claimed = 0;
      for (const runtime of alive) {
        const res = await apiRaw(this.session, "POST", "/api/daemon/tasks/claim", {
          daemon_id: "e2e-watch-daemon", runtime_ids: [runtime], max_tasks: 1, force_recheck_runtime_ids: [runtime],
        });
        if (res.status >= 500 && ++errors < 10) {
          // A daemon asks again after a server error.
          claimed++;
          continue;
        }
        expect(res.ok, `claim: ${res.status}`).toBe(true);
        const { tasks } = (await res.json()) as { tasks: DaemonTask[] };
        for (const task of tasks) {
          claimed++;
          if (task.wakeup_system_rule === "project_watch") this.leadRuns.push(task.id);
          await this.post(`/api/daemon/tasks/${task.id}/start`, {});
          const failed = await this.run(task);
          if (failed) await this.post(`/api/daemon/tasks/${task.id}/fail`, { error: failed.error, failure_reason: failed.reason });
          else await this.post(`/api/daemon/tasks/${task.id}/complete`, { output: "Done" });
        }
      }
      idle = claimed === 0 ? idle + 1 : 0;
      if (idle === 1) await new Promise((resolve) => setTimeout(resolve, 1000));
    }
  }

  /** Lets minutes pass and waits until the server has read the project after that. */
  async pass(minutes: number) {
    const by = `make_interval(mins => ${minutes})`;
    const runs = "issue_id IN (SELECT id FROM issue WHERE project_id = $1)";
    for (const sql of [
      `UPDATE agent_task_queue SET created_at = created_at - ${by}, started_at = started_at - ${by}, dispatched_at = dispatched_at - ${by}, completed_at = completed_at - ${by}, fire_at = fire_at - ${by} WHERE ${runs}`,
      `UPDATE issue_status_transition SET created_at = created_at - ${by} WHERE ${runs}`,
      `UPDATE project_watch_finding SET first_seen_at = first_seen_at - ${by}, confirmed_at = confirmed_at - ${by}, last_heal_at = last_heal_at - ${by}, last_wake_at = last_wake_at - ${by}, told_at = told_at - ${by} WHERE project_id = $1`,
      `UPDATE project_watch SET no_live_since = no_live_since - ${by}, act_since = act_since - ${by}, notified_at = notified_at - ${by} WHERE project_id = $1`,
    ]) {
      await this.api.queryDb(sql, [this.projectId]);
    }
    await this.read();
  }

  /** Waits for a reading that began after now. */
  async read() {
    const [{ now }] = await this.api.queryDb("SELECT now()::text AS now");
    await expect
      .poll(async () => (await this.api.queryDb("SELECT 1 FROM project_watch WHERE project_id = $1 AND evaluated_at > $2::timestamptz", [this.projectId, now])).length, {
        timeout: 150_000,
        intervals: [2000],
      })
      .toBe(1);
    // The actions follow the reading.
    await new Promise((resolve) => setTimeout(resolve, 1500));
  }

  async findings(): Promise<string[]> {
    const rows = await this.api.queryDb(
      "SELECT i.title || ': ' || f.kind AS text FROM project_watch_finding f JOIN issue i ON i.id = f.issue_id WHERE f.project_id = $1 AND f.resolved_at IS NULL ORDER BY i.title",
      [this.projectId],
    );
    return rows.map((r) => r.text as string);
  }

  async status(issueId: string): Promise<string> {
    const [row] = await this.api.queryDb("SELECT status FROM issue WHERE id = $1", [issueId]);
    return row.status as string;
  }
}
