// @vitest-environment node
import { describe, expect, it } from "vitest";
import { unreadBadgeLabel } from "./NotificationBell";

describe("unreadBadgeLabel", () => {
  it("shows nothing when no notice is unread", () => {
    expect(unreadBadgeLabel(0)).toBe("");
    expect(unreadBadgeLabel(-1)).toBe("");
  });

  it("shows the exact count up to 99", () => {
    expect(unreadBadgeLabel(1)).toBe("1");
    expect(unreadBadgeLabel(99)).toBe("99");
  });

  it("caps the count at 99+", () => {
    expect(unreadBadgeLabel(100)).toBe("99+");
  });
});
