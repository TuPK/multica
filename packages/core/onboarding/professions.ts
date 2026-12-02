import { SQUAD_TEMPLATES, type SquadTemplateId } from "../squads/templates";
import type { Role } from "./types";

/** Squads worth offering first to a questionnaire `role`. Roles not listed here get no suggestion. */
const SQUADS_BY_ROLE: ReadonlyMap<Role, readonly SquadTemplateId[]> = new Map([
  ["teacher", ["kv_education", "kv_teaching"]],
  ["real_estate", ["kv_realestate"]],
  ["healthcare", ["kv_health"]],
  ["shop_owner", ["kv_ecom", "kv_fnb"]],
  ["accountant", ["kv_accounting"]],
]);

/**
 * The squad templates to put first for a questionnaire `role`. Takes `unknown` because the role comes
 * from stored answers that may hold a value this client does not know. Ids missing from the catalog
 * are dropped.
 */
export function recommendedSquadTemplates(role: unknown): SquadTemplateId[] {
  const ids = SQUADS_BY_ROLE.get(role as Role);
  if (!ids) return [];
  const known = new Set<string>(SQUAD_TEMPLATES.map((template) => template.id));
  return ids.filter((id) => known.has(id));
}
