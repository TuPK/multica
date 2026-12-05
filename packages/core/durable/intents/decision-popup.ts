"use client";

import { create } from "zustand";

interface DecisionPopupState {
  /** The waiting decisions the person closed the popup on, by intent id. */
  dismissedIds: string[];
  /** Closes the popup for the decisions waiting now. A decision that arrives later opens it again. */
  dismissAll: (pendingIds: string[]) => void;
}

/** Client state only: it is not persisted, so a reload shows the popup again for what still waits. */
export const useDecisionPopupStore = create<DecisionPopupState>()((set) => ({
  dismissedIds: [],
  dismissAll: (pendingIds) => set({ dismissedIds: pendingIds }),
}));

/** Whether the popup shows: a waiting decision that the person has not closed the popup on. */
export function decisionPopupWanted(pendingIds: string[], dismissedIds: string[]): boolean {
  return pendingIds.some((id) => !dismissedIds.includes(id));
}
