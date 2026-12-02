// @vitest-environment jsdom
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { act, fireEvent, screen, waitFor } from "@testing-library/react";
import { renderWithI18n as render } from "../test/i18n";

const authState = vi.hoisted(() => ({
  user: { id: "user-1", trial_expired: false } as { id: string; trial_expired: boolean },
  slug: "acme" as string | null,
  workspace: { id: "ws-1", slug: "acme" } as { id: string; slug: string } | null,
}));
const mockRefreshMe = vi.hoisted(() => vi.fn(() => Promise.resolve()));
const mockLogout = vi.hoisted(() => vi.fn());
const mockPush = vi.hoisted(() => vi.fn());
const mockCompleteOnboarding = vi.hoisted(() => vi.fn(() => Promise.resolve()));

vi.mock("@delegora/core/auth", () => ({
  useAuthStore: Object.assign(
    (selector?: (s: unknown) => unknown) => {
      const state = { user: authState.user, refreshMe: mockRefreshMe };
      return selector ? selector(state) : state;
    },
    {
      getState: () => ({ user: authState.user, refreshMe: mockRefreshMe }),
    },
  ),
}));
vi.mock("@delegora/core/paths", async (importOriginal) => ({
  ...(await importOriginal<typeof import("@delegora/core/paths")>()),
  useCurrentWorkspace: () => authState.workspace,
  useWorkspaceSlug: () => authState.slug,
}));
vi.mock("@delegora/core/onboarding", () => ({
  completeOnboardingAfterTrialExpiry: mockCompleteOnboarding,
}));
vi.mock("../auth/use-logout", () => ({
  useLogout: () => mockLogout,
}));
vi.mock("../navigation", () => ({
  useNavigation: () => ({ push: mockPush }),
}));
// The billing tab has its own API surface; the gate only has to mount it.
vi.mock("../settings/components/billing-tab", () => ({
  BillingTab: () => <div>Billing plans marker</div>,
}));
// The existing create step; the stub reports a created workspace the way the real one does.
vi.mock("../onboarding/steps/step-workspace", () => ({
  StepWorkspace: ({ onCreated }: { onCreated: (ws: { id: string; slug: string }) => void }) => (
    <button type="button" onClick={() => onCreated({ id: "ws-new", slug: "new-ws" })}>
      Create workspace step
    </button>
  ),
}));

import { TRIAL_RECHECK_MS, TrialExpiredGate } from "./trial-expired-gate";

describe("TrialExpiredGate", () => {
  beforeEach(() => {
    authState.user = { id: "user-1", trial_expired: false };
    authState.slug = "acme";
    authState.workspace = { id: "ws-1", slug: "acme" };
    mockRefreshMe.mockClear();
    mockLogout.mockClear();
    mockPush.mockClear();
    mockCompleteOnboarding.mockClear();
  });

  afterEach(() => {
    vi.useRealTimers();
  });

  it("shows nothing while the trial is running", () => {
    render(<TrialExpiredGate />);
    expect(screen.queryByRole("dialog")).toBeNull();
    expect(screen.queryByText("Billing plans marker")).toBeNull();
  });

  it("blocks the app with the upgrade popup once the trial has ended", () => {
    authState.user = { id: "user-1", trial_expired: true };
    render(<TrialExpiredGate />);

    expect(screen.getByRole("dialog")).toBeInTheDocument();
    expect(screen.getByRole("heading", { name: "Your free trial has ended" })).toBeInTheDocument();
    expect(screen.getByText("Billing plans marker")).toBeInTheDocument();
  });

  it("offers no close control and ignores Escape", () => {
    authState.user = { id: "user-1", trial_expired: true };
    render(<TrialExpiredGate />);

    expect(screen.queryByRole("button", { name: "Close" })).toBeNull();
    fireEvent.keyDown(screen.getByRole("dialog"), { key: "Escape" });
    expect(screen.getByRole("dialog")).toBeInTheDocument();
  });

  it("signs out from the popup", () => {
    authState.user = { id: "user-1", trial_expired: true };
    render(<TrialExpiredGate />);

    fireEvent.click(screen.getByRole("button", { name: "Sign out" }));
    expect(mockLogout).toHaveBeenCalledTimes(1);
  });

  it("with no workspace open, offers the create step instead of the plan tab", () => {
    authState.user = { id: "user-1", trial_expired: true };
    authState.slug = null;
    authState.workspace = null;
    render(<TrialExpiredGate />);

    expect(screen.getByRole("heading", { name: "Create a workspace to choose a plan" })).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Create workspace step" })).toBeInTheDocument();
    expect(screen.queryByText("Billing plans marker")).toBeNull();
  });

  it("after the workspace is created, completes onboarding for it and opens its billing tab", async () => {
    authState.user = { id: "user-1", trial_expired: true };
    authState.slug = null;
    authState.workspace = null;
    render(<TrialExpiredGate />);

    fireEvent.click(screen.getByRole("button", { name: "Create workspace step" }));
    await waitFor(() => expect(mockPush).toHaveBeenCalledWith("/new-ws/settings?tab=billing"));
    expect(mockCompleteOnboarding).toHaveBeenCalledWith("ws-new");
  });

  it("stays out of the way while a shell overlay is creating the workspace", () => {
    authState.user = { id: "user-1", trial_expired: true };
    authState.slug = null;
    authState.workspace = null;
    render(<TrialExpiredGate overlayOpen />);

    expect(screen.queryByRole("dialog")).toBeNull();
  });

  it("re-reads the profile while expired so the popup closes once a plan is paid", () => {
    vi.useFakeTimers();
    authState.user = { id: "user-1", trial_expired: true };
    render(<TrialExpiredGate />);

    act(() => {
      vi.advanceTimersByTime(TRIAL_RECHECK_MS);
    });
    expect(mockRefreshMe).toHaveBeenCalledTimes(1);
  });

  it("does not re-read the profile while the trial is running", () => {
    vi.useFakeTimers();
    render(<TrialExpiredGate />);

    act(() => {
      vi.advanceTimersByTime(TRIAL_RECHECK_MS * 3);
    });
    expect(mockRefreshMe).not.toHaveBeenCalled();
  });
});
