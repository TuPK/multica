import { z } from "zod";
import { parseWithFallback } from "../api/schema";

const ProjectWatchFindingSchema = z.object({
  id: z.string(),
  issue_id: z.string(),
  identifier: z.string(),
  title: z.string().default(""),
  /** Why the issue stands still. Servers may add kinds. */
  kind: z.string(),
  group: z.enum(["stalled", "person", "warning"]).catch("stalled"),
  since: z.string(),
  /** How many issues wait for this one. */
  behind: z.number().catch(0),
  heal_count: z.number().catch(0),
  lead_wakes: z.number().catch(0),
  next_step: z.enum(["platform", "lead", "person"]).catch("person"),
});

export const ProjectWatchSchema = z.object({
  enabled: z.boolean(),
  acting: z.boolean().default(false),
  state: z.enum(["healthy", "waiting_person", "stalled", "held", "finished"]).catch("healthy"),
  evaluated_at: z.string().nullable().default(null),
  monitoring_stopped: z.boolean().default(false),
  findings: z.array(ProjectWatchFindingSchema).default([]),
});

export type ProjectWatch = z.infer<typeof ProjectWatchSchema>;
export type ProjectWatchFinding = z.infer<typeof ProjectWatchFindingSchema>;

const PROJECT_WATCH_OFF: ProjectWatch = {
  enabled: false, acting: false, state: "healthy", evaluated_at: null, monitoring_stopped: false, findings: [],
};

export function parseProjectWatch(raw: unknown): ProjectWatch {
  return parseWithFallback<ProjectWatch>(raw, ProjectWatchSchema, PROJECT_WATCH_OFF, { endpoint: "GET /api/projects/{id}/watch" });
}
