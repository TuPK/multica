import { z } from "zod";
import { count, listOfItems, nullableStr, str } from "../schema-helpers";
import { parseWithFallback } from "../../api/schema";

// An agent's evolution (GET /api/agents/{id}/evolution): its settled work by week and by project.
// pass_rate counts a pass as 1, a partial as one half and a fail as 0; it is null while nothing
// has been checked, so an empty agent never reads as a zero.
const passRate = z.coerce.number().nullable().catch(null);

const EvolutionCounts = {
  settled: count,
  pass: count,
  partial: count,
  fail: count,
  unverified: count,
  pass_rate: passRate,
};

export const EvolutionTotalsSchema = z.object(EvolutionCounts).loose();

export const EvolutionWeekSchema = z
  .object({
    ...EvolutionCounts,
    week_start: str,
    avg_cost_micros: z.coerce.number().catch(0),
  })
  .loose();

export const EvolutionProjectSchema = z
  .object({
    ...EvolutionCounts,
    project_id: nullableStr,
    title: str,
    first_settled_at: str,
    last_settled_at: str,
  })
  .loose();

// A kind of failure the agent has, with how many times it happened (lessons are counted per kind).
export const EvolutionRecurringSchema = z
  .object({
    title: str,
    work_class: str,
    verdict: str,
    fail_cause: str,
    failed_checks: listOfItems(z.string()),
    occurrences: count,
    first_seen_at: str,
    last_seen_at: str,
  })
  .loose();

// A settled work of the agent, one row: its issue, verdict and cost (micro-dollars).
export const EvolutionWorkSchema = z
  .object({
    outcome_id: str,
    issue_id: str,
    issue_title: str,
    verdict: str,
    cost_micros: count,
    settled_at: str,
  })
  .loose();

export const AgentEvolutionSchema = z
  .object({
    agent_id: z.string().min(1),
    since: str,
    weeks: count,
    totals: EvolutionTotalsSchema.catch({
      settled: 0, pass: 0, partial: 0, fail: 0, unverified: 0, pass_rate: null,
    }),
    series: listOfItems(EvolutionWeekSchema),
    projects: listOfItems(EvolutionProjectSchema),
    recurring: listOfItems(EvolutionRecurringSchema),
    works: listOfItems(EvolutionWorkSchema),
  })
  .loose();

export type AgentEvolution = z.infer<typeof AgentEvolutionSchema>;
export type EvolutionWeek = z.infer<typeof EvolutionWeekSchema>;
export type EvolutionProject = z.infer<typeof EvolutionProjectSchema>;
export type EvolutionRecurring = z.infer<typeof EvolutionRecurringSchema>;
export type EvolutionWork = z.infer<typeof EvolutionWorkSchema>;

export function parseAgentEvolution(raw: unknown, endpoint: string): AgentEvolution {
  return parseWithFallback<AgentEvolution>(
    raw,
    AgentEvolutionSchema,
    { agent_id: "", since: "", weeks: 0, totals: { settled: 0, pass: 0, partial: 0, fail: 0, unverified: 0, pass_rate: null }, series: [], projects: [], recurring: [], works: [] },
    { endpoint },
  );
}
