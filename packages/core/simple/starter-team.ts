import { SQUAD_TEMPLATES, type SquadTemplate } from "../squads/templates";

/**
 * The small team a person in a given profession starts with. Each is a
 * catalog squad of a lead and at most two members (catalog/squads/starter_*).
 */
const STARTER_TEAM_BY_ROLE: Readonly<Record<string, string>> = {
  teacher: "starter_teacher",
  real_estate: "starter_realestate",
};

/** The catalog id of the starter team for a profession, or null when there is none. */
export function starterTeamFor(role: string | null | undefined): string | null {
  if (typeof role !== "string") return null;
  return Object.hasOwn(STARTER_TEAM_BY_ROLE, role) ? STARTER_TEAM_BY_ROLE[role]! : null;
}

/** The squad template of the starter team for a profession, or null. */
export function starterTeamTemplate(role: string | null | undefined): SquadTemplate | null {
  const id = starterTeamFor(role);
  if (!id) return null;
  return SQUAD_TEMPLATES.find((t) => t.id === id) ?? null;
}
