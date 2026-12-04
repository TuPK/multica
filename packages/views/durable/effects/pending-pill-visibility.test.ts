// @vitest-environment node
import { describe, expect, it } from "vitest";
import { pendingPillVisible } from "./pending-pill-visibility";

const base = {
  onInboxRoute: false,
  view: null,
  isCompact: false,
  hasOpenItem: false,
  count: 2,
};

describe("pendingPillVisible", () => {
  it("is hidden when nothing waits for the person", () => {
    expect(pendingPillVisible({ ...base, count: 0 })).toBe(false);
    expect(pendingPillVisible({ ...base, count: 0, onInboxRoute: true, isCompact: true, hasOpenItem: true })).toBe(false);
  });

  it("shows on every page outside the Inbox", () => {
    expect(pendingPillVisible(base)).toBe(true);
  });

  it("hides on the Inbox, where the decisions are shown in place", () => {
    expect(pendingPillVisible({ ...base, onInboxRoute: true })).toBe(false);
    expect(pendingPillVisible({ ...base, onInboxRoute: true, view: "inbox", hasOpenItem: true })).toBe(false);
  });

  it("stays on the Inbox's archived and snoozed tabs, which do not show the decisions", () => {
    expect(pendingPillVisible({ ...base, onInboxRoute: true, view: "archived" })).toBe(true);
    expect(pendingPillVisible({ ...base, onInboxRoute: true, view: "snoozed" })).toBe(true);
  });

  it("shows on the narrow Inbox detail, which hides the decisions", () => {
    expect(pendingPillVisible({ ...base, onInboxRoute: true, isCompact: true, hasOpenItem: true })).toBe(true);
    expect(pendingPillVisible({ ...base, onInboxRoute: true, isCompact: true, hasOpenItem: false })).toBe(false);
  });
});
