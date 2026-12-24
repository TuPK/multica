import { catalogRoleInstructions } from "../catalog/role-instructions";
import { skillsetMembers } from "../catalog/skillsets";

/**
 * The SDLC-Audit squad (docs/specs/sdlc-audit/spec.md): it audits a finished project and never changes it.
 * `delegora audit` counts, measures, scores and fills the forms; the agents read and judge.
 */

export type SaRoleKey =
  | "audit_lead"
  | "audit_code"
  | "audit_docs"
  | "audit_trace"
  | "audit_test"
  | "audit_perf"
  | "audit_ops"
  | "audit_runner"
  | "audit_gate"
  | "audit_reporter";

/** The roles in roster order. */
export const SA_ROLE_KEYS: readonly SaRoleKey[] = [
  "audit_lead",
  "audit_code",
  "audit_docs",
  "audit_trace",
  "audit_test",
  "audit_perf",
  "audit_ops",
  "audit_runner",
  "audit_gate",
  "audit_reporter",
];

/** The built-in skills of the squad: the catalog skills whose `sets` include `sdlc_audit`. */
export const SDLC_AUDIT_SKILL_NAMES: readonly string[] = skillsetMembers("sdlc_audit");

/** The instructions each role's agent follows (catalog/squads/sdlc_audit/roles). */
export const SDLC_AUDIT_ROLE_AGENT_INSTRUCTIONS: Record<SaRoleKey, string> = catalogRoleInstructions(["sdlc_audit"], SA_ROLE_KEYS);
