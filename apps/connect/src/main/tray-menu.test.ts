import { describe, expect, it } from "vitest";
import { STRINGS } from "../shared/strings";
import { trayMenuItems } from "./tray-menu";

describe("trayMenuItems", () => {
  it("opens the status screen from the tray and offers Quit", () => {
    const items = trayMenuItems(STRINGS.en);
    expect(items).toEqual([
      { label: "Delegora Connect", action: "open" },
      { label: "Open Delegora", action: "open" },
      { label: "Quit", action: "quit" },
    ]);
  });
});
