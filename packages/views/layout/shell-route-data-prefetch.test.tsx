// @vitest-environment jsdom
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { render } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";

const state = vi.hoisted(() => ({
  user: { id: "user-1", trial_expired: false } as { id: string; trial_expired: boolean },
}));
const mockUseIsGuest = vi.hoisted(() => vi.fn((_wsId?: string | null) => false));

vi.mock("@delegora/core/auth", () => ({
  useAuthStore: (selector: (s: unknown) => unknown) => selector({ user: state.user }),
}));
vi.mock("@delegora/core/paths", async (importOriginal) => ({
  ...(await importOriginal<typeof import("@delegora/core/paths")>()),
  useCurrentWorkspace: () => ({ id: "ws-1", slug: "acme" }),
  useWorkspaceSlug: () => "acme",
}));
vi.mock("@delegora/core/permissions", () => ({ useIsGuest: mockUseIsGuest }));

import { ShellRouteDataPrefetch } from "./route-data-prefetch";

let qc: QueryClient;
let prefetched: unknown[][];

function renderShell() {
  return render(
    <QueryClientProvider client={qc}>
      <ShellRouteDataPrefetch>
        <div />
      </ShellRouteDataPrefetch>
    </QueryClientProvider>,
  );
}

beforeEach(() => {
  vi.useFakeTimers();
  qc = new QueryClient();
  prefetched = [];
  vi.spyOn(qc, "prefetchQuery").mockImplementation(async (options) => {
    prefetched.push([...(options.queryKey as readonly unknown[])]);
  });
  mockUseIsGuest.mockClear();
  state.user = { id: "user-1", trial_expired: false };
});

afterEach(() => {
  vi.useRealTimers();
});

describe("ShellRouteDataPrefetch", () => {
  it("checks guest status and warms the workspace lists while the trial runs", () => {
    renderShell();
    vi.advanceTimersByTime(5_000);

    expect(mockUseIsGuest).toHaveBeenCalledWith("ws-1");
    expect(prefetched.length).toBeGreaterThan(0);
  });

  it("reads no member list and warms nothing once the trial has ended", () => {
    state.user = { id: "user-1", trial_expired: true };
    renderShell();
    vi.advanceTimersByTime(5_000);

    expect(mockUseIsGuest).not.toHaveBeenCalledWith("ws-1");
    expect(mockUseIsGuest).toHaveBeenCalledWith(undefined);
    expect(prefetched).toEqual([]);
  });
});
