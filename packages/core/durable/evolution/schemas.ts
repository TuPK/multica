import { z } from "zod";
import { count, enumOr, listOfItems, nullableStr, str } from "../schema-helpers";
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

// How the agent's work steps have gone (see the server's evolution handler for the thresholds).
// status is "good" or "watch" once enough steps have settled, and "insufficient" before that.
export const EVOLUTION_STEP_STATUSES = ["good", "watch", "insufficient"] as const;

export const EvolutionStepProjectSchema = z
  .object({
    project_id: nullableStr,
    title: str,
    settled: count,
    pass: count,
    partial: count,
    fail: count,
    pass_rate: passRate,
    first_settled_at: str,
    last_settled_at: str,
  })
  .loose();

// A reason code a Reviewer or QA gave, with how many steps carried it.
export const EvolutionCodeSchema = z.object({ code: str, count }).loose();

const nullableNumber = z.coerce.number().nullable().catch(null);

export const EvolutionStepsSchema = z
  .object({
    status: enumOr(EVOLUTION_STEP_STATUSES, "insufficient"),
    settled: count,
    first_pass_rate: passRate,
    loops_per_story: nullableNumber,
    tokens_per_accepted_story: nullableNumber,
    projects: listOfItems(EvolutionStepProjectSchema),
    top_codes: listOfItems(EvolutionCodeSchema),
  })
  .loose();

export const EMPTY_EVOLUTION_STEPS: EvolutionSteps = {
  status: "insufficient",
  settled: 0,
  first_pass_rate: null,
  loops_per_story: null,
  tokens_per_accepted_story: null,
  projects: [],
  top_codes: [],
};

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
    steps: EvolutionStepsSchema.catch(EMPTY_EVOLUTION_STEPS),
  })
  .loose();

export type AgentEvolution = z.infer<typeof AgentEvolutionSchema>;
export type EvolutionWeek = z.infer<typeof EvolutionWeekSchema>;
export type EvolutionProject = z.infer<typeof EvolutionProjectSchema>;
export type EvolutionRecurring = z.infer<typeof EvolutionRecurringSchema>;
export type EvolutionWork = z.infer<typeof EvolutionWorkSchema>;
export type EvolutionSteps = z.infer<typeof EvolutionStepsSchema>;
export type EvolutionStepProject = z.infer<typeof EvolutionStepProjectSchema>;
export type EvolutionCode = z.infer<typeof EvolutionCodeSchema>;

export function parseAgentEvolution(raw: unknown, endpoint: string): AgentEvolution {
  return parseWithFallback<AgentEvolution>(
    raw,
    AgentEvolutionSchema,
    { agent_id: "", since: "", weeks: 0, totals: { settled: 0, pass: 0, partial: 0, fail: 0, unverified: 0, pass_rate: null }, series: [], projects: [], recurring: [], works: [], steps: EMPTY_EVOLUTION_STEPS },
    { endpoint },
  );
}
