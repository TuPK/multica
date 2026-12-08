// Profession packs (docs/specs/profession-packs/spec.md §12): the templates and job cards a pack adds are listed by
// id here and stay out of the lists while the profession_packs flag is off. Every other template is always visible.

/** Squad templates that a profession pack adds. */
export const PROFESSION_PACK_SQUAD_IDS: ReadonlySet<string> = new Set(["kv_household_tax", "pack_maintenance"]);

/** Job cards (the simple interface's forms) that a profession pack adds. */
export const PROFESSION_PACK_JOB_IDS: ReadonlySet<string> = new Set(["hkd_period_return"]);

/** The templates to list: all of them when the flag is on, otherwise without the profession pack's squads. */
export function visibleSquadTemplates<T extends { id: string }>(templates: readonly T[], packsEnabled: boolean): T[] {
  return packsEnabled ? [...templates] : templates.filter((template) => !PROFESSION_PACK_SQUAD_IDS.has(template.id));
}

/** The job cards to list: all of them when the flag is on, otherwise without the profession pack's cards. */
export function visibleJobCards<T extends { id: string }>(jobs: readonly T[], packsEnabled: boolean): T[] {
  return packsEnabled ? [...jobs] : jobs.filter((job) => !PROFESSION_PACK_JOB_IDS.has(job.id));
}
