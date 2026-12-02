"use client";

import { useAuthStore } from "../auth";
import { useFeatureEnabled } from "../config";
import { SIMPLE_MODE_FLAG, useFlag } from "../feature-flags";
import type { UiMode } from "../types";

export { SIMPLE_MODE_FLAG };
export type { UiMode };
export type PilotProfession = "teacher" | "real_estate";

const PILOT_PROFESSIONS: ReadonlySet<string> = new Set<PilotProfession>([
  "teacher",
  "real_estate",
]);

/** Returns true when `role` is one of the pilot non-technical professions. */
export function isPilotProfession(role: unknown): role is PilotProfession {
  return typeof role === "string" && PILOT_PROFESSIONS.has(role);
}

/**
 * Resolves the effective UI mode: "simple" only when both the deployment
 * feature flag and the user preference enable it. Unknown or missing values
 * default to "full".
 */
export function resolveUiMode(flagOn: boolean, stored: unknown): UiMode {
  return flagOn && stored === "simple" ? "simple" : "full";
}

/** Resolves the active UI mode from the `simple_mode` flag and current user. */
export function useUiMode(): UiMode {
  const flagOn = useFlag(
    SIMPLE_MODE_FLAG,
    useFeatureEnabled(SIMPLE_MODE_FLAG, false),
  );
  const stored = useAuthStore((s) => s.user?.ui_mode);
  return resolveUiMode(flagOn, stored);
}
