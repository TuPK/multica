// @vitest-environment node
import type { ReactElement, ReactNode } from "react";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { HeaderActions } from "./app-header-actions";

const state = vi.hoisted(() => ({ canWrite: true, guest: false }));
vi.mock("expo-router", () => ({ router: { push: vi.fn() } }));
vi.mock("@/data/workspace-store", () => ({
  useWorkspaceStore: (selector: (value: unknown) => unknown) =>
    selector({ currentWorkspaceId: "workspace-1", currentWorkspaceSlug: "acme" }),
}));
vi.mock("@/lib/use-workspace-access", () => ({ useCanWrite: () => state.canWrite }));
vi.mock("@/lib/use-is-guest", () => ({ useIsGuest: () => state.guest }));
vi.mock("@/lib/i18n", () => ({ useT: () => ({ t: (key: string) => key }) }));
vi.mock("@/components/ui/icon-button", () => ({ IconButton: "IconButton" }));

function buttons(): string[] {
  const fragment = HeaderActions() as ReactElement<{ children: ReactNode }>;
  return ([fragment.props.children].flat().filter(Boolean) as ReactElement<{ name: string }>[])
    .map((button) => button.props.name);
}

describe("HeaderActions write gating", () => {
  beforeEach(() => {
    state.canWrite = true;
    state.guest = false;
  });

  it("offers create to a member who can write", () => {
    expect(buttons()).toEqual(["search", "add"]);
  });

  it("hides create from a viewer or in a blocked workspace", () => {
    state.canWrite = false;
    expect(buttons()).toEqual(["search"]);
  });

  it("hides create from a guest", () => {
    state.guest = true;
    expect(buttons()).toEqual(["search"]);
  });
});
