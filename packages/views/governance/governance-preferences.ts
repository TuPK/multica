"use client";

import { useCallback, useEffect, useState } from "react";

// Per-viewer conveniences only: which optional tabs are open and whether the first-visit guide
// is dismissed. Nothing here is company state, so a failing or blocked storage just means the
// defaults apply.
const ADVANCED_KEY = "delegora.governance.advanced";
const GUIDE_DISMISSED_KEY = "delegora.governance.guide-dismissed";

/** Tabs hidden until the viewer opens advanced tabs. The rest are always shown. */
export const ADVANCED_GOVERNANCE_TABS: readonly string[] = ["budgets", "autonomy", "reviews", "controls", "principal", "reach"];

function readFlag(key: string): boolean {
  try {
    return window.localStorage.getItem(key) === "1";
  } catch {
    return false;
  }
}

function writeFlag(key: string, value: boolean): void {
  try {
    window.localStorage.setItem(key, value ? "1" : "0");
  } catch {
    // Storage is unavailable; the flag lasts for this page view only.
  }
}

/**
 * A boolean kept per viewer. It starts false and reads the stored value after mount, so server
 * and client render the same first frame.
 */
export function useStoredFlag(key: string): [boolean, (value: boolean) => void] {
  const [value, setValue] = useState(false);
  useEffect(() => {
    setValue(readFlag(key));
  }, [key]);
  const update = useCallback(
    (next: boolean) => {
      setValue(next);
      writeFlag(key, next);
    },
    [key],
  );
  return [value, update];
}

export function useShowAdvancedTabs() {
  return useStoredFlag(ADVANCED_KEY);
}

export function useGuideDismissed() {
  return useStoredFlag(GUIDE_DISMISSED_KEY);
}
