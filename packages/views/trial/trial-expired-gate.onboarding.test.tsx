// @vitest-environment jsdom
import { useMemo, useState } from "react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { fireEvent, screen, waitFor } from "@testing-library/react";
import { create } from "zustand";
import { ApiError } from "@delegora/core/api";
import { configStore } from "@delegora/core/config";
import { BILLING_WORKSPACE_SUBSCRIPTIONS_FLAG } from "@delegora/core/feature-flags";
import { WorkspaceSlugProvider } from "@delegora/core/paths";
import type { User, Workspace } from "@delegora/core/types";
import { renderWithI18n as render } from "../test/i18n";
import { NavigationProvider, type NavigationAdapter } from "../navigation";

const WS: Workspace = {
  id: "11111111-1111-1111-1111-111111111111",
  slug: "acme-team",
  name: "Acme Team",
} as Workspace;

// A workspace on the free plan: checkout is open and two plans are for sale.
const FREE_SUMMARY = {
  entitlement: {
    workspaceId: WS.id,
    plan: "free",
    status: "inactive",
    seats: 1,
    limits: {
      issueCount: { mode: "limited", limit: 17 },
      autopilotRuns: { mode: "limited", limit: 7 },
    },
    currentPeriodEnd: null,
    snapshotExpiresAt: null,
    version: 0,
  },
  billingInterval: null,
  humanMembers: 1,
  seatCapacity: null,
  cancelAtPeriodEnd: false,
  graceUntil: null,
  hasStripeCustomer: false,
  availableActions: { checkout: true, portal: false, purchaseSeats: false },
};
const PLANS = [
  { key: "pro", name: "Pro", currency: "vnd", seatPriceMonth: 149000, seatPriceYear: 1490000 },
  { key: "business", name: "Business", currency: "vnd", seatPriceMonth: 349000, seatPriceYear: 3490000 },
];

const expiredUser = (onboarded: boolean): User =>
  ({
    id: "user-1",
    trial_expired: true,
    onboarded_at: onboarded ? "2026-03-10T12:00:00Z" : null,
  }) as User;

// Every API method answers null unless the test gives it an answer, so the
// billing tab's many reads settle without a network.
const api = vi.hoisted(() => {
  const fns: Record<string, ReturnType<typeof vi.fn>> = {};
  return new Proxy(fns, {
    get(target, key: string) {
      return (target[key] ??= vi.fn(() => Promise.resolve(null)));
    },
  }) as unknown as Record<string, ReturnType<typeof vi.fn>>;
});
const authStore = vi.hoisted(() => ({ current: null as unknown }));
const mockLogout = vi.hoisted(() => vi.fn());
const mockToastError = vi.hoisted(() => vi.fn());

vi.mock("sonner", () => ({ toast: { error: mockToastError, success: vi.fn() } }));

vi.mock("@delegora/core/api", async (importOriginal) => ({
  ...(await importOriginal<typeof import("@delegora/core/api")>()),
  api,
}));
vi.mock("@delegora/core/auth", () => ({
  useAuthStore: Object.assign(
    (selector?: (s: unknown) => unknown) => {
      const state = (authStore.current as { use: () => unknown }).use();
      return selector ? selector(state) : state;
    },
    { getState: () => (authStore.current as { getState: () => unknown }).getState() },
  ),
}));
vi.mock("../auth/use-logout", () => ({ useLogout: () => mockLogout }));

import { TrialExpiredGate } from "./trial-expired-gate";

type AuthState = { user: User; refreshMe: () => Promise<void> };

function makeAuthStore(user: User) {
  const store = create<AuthState>((set) => ({
    user,
    refreshMe: async () => set({ user: (await (api.getMe as () => Promise<unknown>)()) as User }),
  }));
  return { use: () => store(), getState: store.getState };
}

/**
 * A stand-in for the app router: a navigation adapter that records pushes and
 * mounts the gate under the workspace slug the path names, the way a workspace
 * route layout does.
 */
function App({ pushed }: { pushed: string[] }) {
  const [path, setPath] = useState("/onboarding");
  const adapter = useMemo<NavigationAdapter>(
    () => ({
      push: (to) => {
        pushed.push(to);
        setPath(to);
      },
      replace: (to) => setPath(to),
      back: () => {},
      pathname: path.split("?")[0]!,
      searchParams: new URLSearchParams(path.split("?")[1] ?? ""),
      hash: "",
      getShareableUrl: (p) => p,
    }),
    [path, pushed],
  );
  const slug = path.startsWith(`/${WS.slug}/`) ? WS.slug : null;
  const gate = <TrialExpiredGate />;
  return (
    <NavigationProvider value={adapter}>
      {slug ? <WorkspaceSlugProvider slug={slug}>{gate}</WorkspaceSlugProvider> : gate}
    </NavigationProvider>
  );
}

function renderApp(pushed: string[]) {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  return render(
    <QueryClientProvider client={qc}>
      <App pushed={pushed} />
    </QueryClientProvider>,
  );
}

describe("TrialExpiredGate create-workspace flow", () => {
  let pushed: string[];

  beforeEach(() => {
    for (const key of Object.keys(api)) api[key]!.mockReset().mockResolvedValue(null);
    authStore.current = makeAuthStore(expiredUser(false));
    api.createWorkspace!.mockResolvedValue(WS);
    api.listWorkspaces!.mockResolvedValue([WS]);
    api.markOnboardingCompleteAfterTrialExpiry!.mockResolvedValue(expiredUser(true));
    api.getMe!.mockResolvedValue(expiredUser(true));
    api.getWorkspaceSubscriptionSummary!.mockResolvedValue(FREE_SUMMARY);
    api.listWorkspacePlans!.mockResolvedValue(PLANS);
    // The server refuses these for an expired account (trial.Exempt); the tab has to cope.
    const refused = () =>
      Promise.reject(new ApiError("the trial has ended", 403, "Forbidden", { code: "trial_expired" }));
    for (const method of [
      "listMembers",
      "getAutopilotQuotaUsage",
      "getAppCallUsage",
      "getIssueLimitUsage",
      "getWorkspaceSubscriptionUsage",
      "listQuotaRequests",
    ]) {
      api[method]!.mockImplementation(refused);
    }
    api.getMyPermissions!.mockResolvedValue({ role: "owner", permissions: ["billing.view", "billing.manage"] });
    mockToastError.mockClear();
    configStore.getState().setFeatureFlags({ [BILLING_WORKSPACE_SUBSCRIPTIONS_FLAG]: true });
    pushed = [];
  });

  afterEach(() => {
    configStore.getState().setFeatureFlags({});
  });

  it("has no close button and ignores Escape on the create step", () => {
    renderApp(pushed);

    expect(screen.getByRole("heading", { name: "Create a workspace to choose a plan" })).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Close" })).toBeNull();
    fireEvent.keyDown(screen.getByRole("dialog"), { key: "Escape" });
    expect(screen.getByRole("dialog")).toBeInTheDocument();
  });

  it("creating a workspace marks onboarding done, then opens its billing tab", async () => {
    renderApp(pushed);

    fireEvent.change(screen.getByRole("textbox", { name: /name/i }), { target: { value: "Acme Team" } });
    fireEvent.click(await screen.findByRole("button", { name: /create acme team/i }));

    await waitFor(() => expect(pushed).toEqual(["/acme-team/settings?tab=billing"]));
    expect(api.createWorkspace).toHaveBeenCalledTimes(1);
    expect(api.markOnboardingCompleteAfterTrialExpiry).toHaveBeenCalledWith(WS.id);
    // The profile is read again so the workspace layout gate sees onboarded_at.
    expect(api.getMe).toHaveBeenCalledTimes(1);
    expect(api.createWorkspace!.mock.invocationCallOrder[0]).toBeLessThan(
      api.markOnboardingCompleteAfterTrialExpiry!.mock.invocationCallOrder[0]!,
    );

    // The popup now shows the workspace's billing tab (its plan picker) and is
    // still not dismissible.
    expect(await screen.findByRole("button", { name: "Pro" })).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Business" })).toBeInTheDocument();
    expect(screen.getByRole("heading", { name: "Billing" })).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Close" })).toBeNull();
    fireEvent.keyDown(screen.getByRole("dialog"), { key: "Escape" });
    expect(screen.getByRole("dialog")).toBeInTheDocument();
  });

  it("when onboarding cannot be completed, stays on the create step and offers the new workspace again", async () => {
    api.markOnboardingCompleteAfterTrialExpiry!.mockRejectedValueOnce(new Error("network down"));
    renderApp(pushed);

    fireEvent.change(screen.getByRole("textbox", { name: /name/i }), { target: { value: "Acme Team" } });
    fireEvent.click(await screen.findByRole("button", { name: /create acme team/i }));

    await waitFor(() => expect(mockToastError).toHaveBeenCalledTimes(1));
    expect(pushed).toEqual([]);
    expect(screen.queryByRole("button", { name: "Pro" })).toBeNull();

    // The created workspace is offered, and opening it retries the completion.
    fireEvent.click(await screen.findByText("Acme Team"));
    fireEvent.click(await screen.findByRole("button", { name: /open acme team/i }));
    await waitFor(() => expect(pushed).toEqual(["/acme-team/settings?tab=billing"]));
    expect(api.createWorkspace).toHaveBeenCalledTimes(1);
    expect(api.markOnboardingCompleteAfterTrialExpiry).toHaveBeenCalledTimes(2);
    expect(await screen.findByRole("button", { name: "Pro" })).toBeInTheDocument();
  });
});
