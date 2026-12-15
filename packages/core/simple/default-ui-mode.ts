import type { UiMode } from "../types";

/**
 * Roles whose sign-up starts on the simple interface. Everyone else, including
 * people who skip the question, starts on the full interface: it is the
 * interface that existed before, so a user who does not choose gets no change.
 */
export const SIMPLE_DEFAULT_ROLES: ReadonlySet<string> = new Set([
  "teacher",
  "real_estate",
  "healthcare",
  "shop_owner",
  "accountant",
  "writer",
]);

/** The interface preselected in onboarding for a role. */
export function defaultUiMode(role: string | null | undefined): UiMode {
  return typeof role === "string" && SIMPLE_DEFAULT_ROLES.has(role) ? "simple" : "full";
}
