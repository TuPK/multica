/**
 * @vitest-environment jsdom
 */
import { useState } from "react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { cleanup, fireEvent, screen, waitFor } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { ApiError } from "@delegora/core/api";
import { renderWithI18n } from "../test/i18n";
import { GovernancePage } from "./governance-page";
import { RUNNING } from "./governance-test-mocks";

const api = vi.hoisted(() => ({
  getCompanyState: vi.fn(),
  setCompanyState: vi.fn(),
  setQuietHours: vi.fn(),
  listGovernanceEvents: vi.fn(),
  exportGovernanceEventsCsv: vi.fn(),
  listBudgets: vi.fn(),
  listBudgetHolds: vi.fn(),
  listGoals: vi.fn(),
  listCompanyFloors: vi.fn(),
  listSquads: vi.fn(),
  listInitiatives: vi.fn(),
  listAgents: vi.fn(),
  listApprovalPolicies: vi.fn(),
  listReviews: vi.fn(),
  getGovernanceHealth: vi.fn(),
  getDigestMode: vi.fn(),
  getAttentionBudget: vi.fn(),
  getQueuedAttention: vi.fn(),
  request: vi.fn(),
}));
const flags = vi.hoisted(() => ({
  principal: false,
  effects: false,
  outcomes: false,
  open: false,
}));
const role = vi.hoisted(() => ({ value: "admin" as "owner" | "admin" | "member" }));
const nav = vi.hoisted(() => ({
  pathname: "/acme/governance",
  searchParams: new URLSearchParams(),
  replace: vi.fn(),
  push: vi.fn(),
}));

vi.mock("@delegora/core/api", async (importOriginal) => ({
  ...(await importOriginal<typeof import("@delegora/core/api")>()),
  api,
}));
vi.mock("@delegora/core/config", async (importOriginal) => ({
  ...(await importOriginal<typeof import("@delegora/core/config")>()),
  useFeatureEnabled: (key: string, fallback: boolean) => {
    if (key === "durable_principal") return flags.principal;
    if (key === "durable_effects") return flags.effects;
    if (key === "durable_outcomes") return flags.outcomes;
    if (key === "durable_open") return flags.open;
    return fallback;
  },
}));
vi.mock("@delegora/core/hooks", () => ({ useWorkspaceId: () => "ws-1" }));
vi.mock("@delegora/core/permissions", async (importOriginal) => ({
  ...(await importOriginal<typeof import("@delegora/core/permissions")>()),
  useCurrentMember: () => ({ userId: "u-1", role: role.value, member: null, isLoading: false }),
}));
vi.mock("@delegora/core/workspace/hooks", async (importOriginal) => ({
  ...(await importOriginal<typeof import("@delegora/core/workspace/hooks")>()),
  useActorName: () => ({ getActorName: (type: string, id: string) => `${type} ${id}` }),
}));
vi.mock("../navigation", () => ({
  AppLink: ({ children, ...props }: React.ComponentProps<"a">) => <a {...props}>{children}</a>,
  useNavigation: () => nav,
}));

function renderPage() {
  const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  renderWithI18n(
    <QueryClientProvider client={queryClient}>
      <GovernancePage />
    </QueryClientProvider>,
  );
}

describe("GovernancePage", () => {
  beforeEach(() => {
    // Advanced tabs are opt-in per viewer; these tests open them. The default is tested below.
    window.localStorage.clear();
    window.localStorage.setItem("delegora.governance.advanced", "1");
    flags.principal = false;
    flags.effects = false;
    flags.outcomes = false;
    flags.open = false;
    role.value = "admin";
    nav.searchParams = new URLSearchParams();
    nav.replace.mockReset();
    api.request.mockReset();
    api.getCompanyState.mockResolvedValue(RUNNING);
    api.listGovernanceEvents.mockResolvedValue({ events: [], next_cursor: null });
    api.listBudgets.mockResolvedValue({ budgets: [] });
    api.listBudgetHolds.mockResolvedValue([]);
    api.listGoals.mockResolvedValue([]);
    api.listCompanyFloors.mockResolvedValue([]);
    api.listSquads.mockResolvedValue([]);
    api.listInitiatives.mockResolvedValue([]);
    api.listAgents.mockResolvedValue([]);
    api.listApprovalPolicies.mockResolvedValue([]);
    api.listReviews.mockResolvedValue({ reviews: [] });
    api.getGovernanceHealth.mockResolvedValue({
      checked_at: "2026-11-03T10:00:00Z",
      jobs: [],
      delivery_failures: 0,
      knowledge: { offered: false, state: "disabled", reason: "" },
      budget_gate: { reported: false, cache_age_seconds: null },
      risks: [],
    });
    api.getDigestMode.mockResolvedValue({ setting: "auto", active_squads: 0, resolved: "squads", auto_floor_threshold: 30 });
    api.getAttentionBudget.mockResolvedValue({ enabled: false, minutes_per_week: 60, split: "equal", week_start: "2026-11-23", spent_minutes: 0 });
    api.getQueuedAttention.mockResolvedValue({ asks: [] });
  });
  afterEach(cleanup);

  it("renders all six tabs and opens on Goals by default", async () => {
    renderPage();

    for (const name of ["Goals", "Budgets", "Autonomy", "Reviews", "Log", "Controls"]) {
      expect(screen.getByRole("tab", { name })).toBeTruthy();
    }
    expect(screen.getByRole("tab", { name: "Goals" }).getAttribute("aria-selected")).toBe("true");
    // The Budgets tab reads the budget list; with none it shows the empty state.
    await waitFor(() => expect(screen.getAllByText("Nothing to show yet").length).toBeGreaterThan(0));
  });

  it("hides the advanced tabs until the viewer opens them", async () => {
    window.localStorage.setItem("delegora.governance.advanced", "0");
    renderPage();

    expect(screen.getByRole("tab", { name: "Goals" })).toBeTruthy();
    expect(screen.getByRole("tab", { name: "Log" })).toBeTruthy();
    expect(screen.queryByRole("tab", { name: "Budgets" })).toBeNull();
    expect(screen.queryByRole("tab", { name: "Controls" })).toBeNull();

    fireEvent.click(screen.getByRole("button", { name: "Show advanced tabs" }));
    expect(screen.getByRole("tab", { name: "Budgets" })).toBeTruthy();
    expect(screen.getByRole("button", { name: "Hide advanced tabs" })).toBeTruthy();
  });

  it("keeps an advanced tab visible when the URL opens it", () => {
    window.localStorage.setItem("delegora.governance.advanced", "0");
    nav.searchParams = new URLSearchParams("tab=controls");
    renderPage();

    expect(screen.getByRole("tab", { name: "Controls" }).getAttribute("aria-selected")).toBe("true");
  });

  it("selects the tab named by the URL", async () => {
    nav.searchParams = new URLSearchParams("tab=log");
    renderPage();

    expect(screen.getByRole("tab", { name: "Log" }).getAttribute("aria-selected")).toBe("true");
    expect(await screen.findByText("No governance events match these filters.")).toBeTruthy();
  });

  it("opens the Controls tab from a deep link", async () => {
    nav.searchParams = new URLSearchParams("tab=controls");
    renderPage();

    expect(await screen.findByRole("heading", { name: "Company state" })).toBeTruthy();
  });

  it("writes the chosen tab to the URL and keeps the other parameters", async () => {
    nav.searchParams = new URLSearchParams("kind=budget_hold");
    renderPage();

    fireEvent.click(screen.getByRole("tab", { name: "Budgets" }));
    await waitFor(() => expect(nav.replace).toHaveBeenCalled());
    const target = String(nav.replace.mock.calls[0]?.[0]);
    expect(target.startsWith("/acme/governance?")).toBe(true);
    expect(new URLSearchParams(target.split("?")[1]).get("tab")).toBe("budgets");
    expect(new URLSearchParams(target.split("?")[1]).get("kind")).toBe("budget_hold");
  });

  it("hides the Principal tab when durable_principal is off", () => {
    renderPage();
    expect(screen.queryByRole("tab", { name: "My decisions" })).toBeNull();
  });

  it("opens the Principal profile screen when clicking the Principal tab", async () => {
    flags.principal = true;
    api.request.mockRejectedValueOnce(new ApiError("the person has no principal profile", 404, "Not Found"));

    function StatefulGovernance() {
      const [, setTick] = useState(0);
      nav.replace.mockImplementation((url: string) => {
        const query = url.split("?")[1] ?? "";
        nav.searchParams = new URLSearchParams(query);
        setTick((n) => n + 1);
      });
      return <GovernancePage />;
    }

    const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    renderWithI18n(
      <QueryClientProvider client={queryClient}>
        <StatefulGovernance />
      </QueryClientProvider>,
    );

    fireEvent.click(screen.getByRole("tab", { name: "My decisions" }));
    await waitFor(() => expect(nav.replace).toHaveBeenCalledWith("/acme/governance?tab=principal"));
    expect(
      await screen.findByText(
        "Let the Secretary learn how you decide from your choices and notes, predict your calls, and delegate eligible kinds when you turn them on.",
      ),
    ).toBeTruthy();
    expect(screen.getByRole("button", { name: "Enable profile" })).toBeTruthy();
  });

  it("opens the Controls tab and shows the Queued attention section when durable_principal is on", async () => {
    flags.principal = true;
    api.getQueuedAttention.mockResolvedValue({ asks: [] });

    function StatefulGovernance() {
      const [, setTick] = useState(0);
      nav.replace.mockImplementation((url: string) => {
        const query = url.split("?")[1] ?? "";
        nav.searchParams = new URLSearchParams(query);
        setTick((n) => n + 1);
      });
      return <GovernancePage />;
    }

    const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    renderWithI18n(
      <QueryClientProvider client={queryClient}>
        <StatefulGovernance />
      </QueryClientProvider>,
    );

    fireEvent.click(screen.getByRole("tab", { name: "Controls" }));
    await waitFor(() => expect(nav.replace).toHaveBeenCalledWith("/acme/governance?tab=controls"));
    expect(await screen.findByRole("heading", { name: "Queued" })).toBeTruthy();
    expect(await screen.findByText("No questions are queued.")).toBeTruthy();
  });

  it("opens every governance tab when clicked and renders its distinctive content", async () => {
    flags.principal = true;
    flags.effects = true;
    flags.outcomes = true;
    flags.open = true;

    api.request.mockImplementation(async (path: string) => {
      if (path.startsWith("/api/effects/policy")) return { cells: [] };
      if (path.startsWith("/api/effects")) return { effects: [] };
      if (path.startsWith("/api/outcomes/summary")) return { group_by: "work_class", groups: [] };
      if (path.startsWith("/api/outcomes")) return { outcomes: [], next_cursor: "" };
      if (path.startsWith("/api/principal/profile")) {
        throw new ApiError("the person has no principal profile", 404, "Not Found");
      }
      if (path.startsWith("/api/reach/map")) return { snapshot_date: null, agent_share_30d: 0, surfaces: [] };
      return {};
    });

    function StatefulGovernance() {
      const [, setTick] = useState(0);
      nav.replace.mockImplementation((url: string) => {
        const query = url.split("?")[1] ?? "";
        nav.searchParams = new URLSearchParams(query);
        setTick((n) => n + 1);
      });
      return <GovernancePage />;
    }

    const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    renderWithI18n(
      <QueryClientProvider client={queryClient}>
        <StatefulGovernance />
      </QueryClientProvider>,
    );

    expect(await screen.findByRole("button", { name: "New goal" })).toBeTruthy();

    fireEvent.click(screen.getByRole("tab", { name: "Budgets" }));
    expect(await screen.findByRole("button", { name: "New budget" })).toBeTruthy();

    fireEvent.click(screen.getByRole("tab", { name: "Autonomy" }));
    expect(await screen.findByRole("heading", { name: "What each level allows" })).toBeTruthy();

    fireEvent.click(screen.getByRole("tab", { name: "Reviews" }));
    expect(await screen.findByText(/No reviews are visible to you yet/)).toBeTruthy();

    fireEvent.click(screen.getByRole("tab", { name: "Log" }));
    expect(await screen.findByRole("button", { name: "Export CSV" })).toBeTruthy();

    fireEvent.click(screen.getByRole("tab", { name: "Controls" }));
    expect(await screen.findByRole("heading", { name: "Company state" })).toBeTruthy();

    fireEvent.click(screen.getByRole("tab", { name: "Outside actions" }));
    expect(await screen.findByRole("combobox", { name: "Effect class" })).toBeTruthy();

    fireEvent.click(screen.getByRole("tab", { name: "Checked work" }));
    expect(await screen.findByRole("heading", { name: "Pass rate by week" })).toBeTruthy();

    fireEvent.click(screen.getByRole("tab", { name: "My decisions" }));
    expect(await screen.findByRole("button", { name: "Enable profile" })).toBeTruthy();

    fireEvent.click(screen.getByRole("tab", { name: "Work map" }));
    expect(await screen.findByText("No reach snapshot yet.")).toBeTruthy();
  });
});
