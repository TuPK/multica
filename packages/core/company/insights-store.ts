import { create } from "zustand";
import type { ProjectStatus } from "../types";

export const COMPANY_INSIGHTS_RANGES = [7, 30, 90] as const;
export type CompanyInsightsRange = (typeof COMPANY_INSIGHTS_RANGES)[number];

/**
 * Which projects the org chart's "Project progress" section shows when a
 * department is open. "auto" follows the department if it holds at least one
 * project, otherwise falls back to the workspace's projects so progress is
 * still visible when projects have not been assigned to a squad yet.
 */
export type ProjectProgressScopePreference = "auto" | "department" | "company";

export type ProjectProgressStatusFilter = ProjectStatus | "all";

interface CompanyInsightsState {
  days: CompanyInsightsRange;
  projectScope: ProjectProgressScopePreference;
  projectStatusFilter: ProjectProgressStatusFilter;
  setDays: (days: CompanyInsightsRange) => void;
  setProjectScope: (scope: ProjectProgressScopePreference) => void;
  setProjectStatusFilter: (status: ProjectProgressStatusFilter) => void;
}

/**
 * Client-side filter state for the company org chart's insights panel. Kept in
 * a store so switching departments preserves the selected period and filters
 * instead of resetting them on every click.
 */
export const useCompanyInsightsStore = create<CompanyInsightsState>()((set) => ({
  days: 30,
  projectScope: "auto",
  projectStatusFilter: "all",
  setDays: (days) => set({ days }),
  setProjectScope: (projectScope) => set({ projectScope }),
  setProjectStatusFilter: (projectStatusFilter) => set({ projectStatusFilter }),
}));
