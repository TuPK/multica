import { beforeEach, describe, expect, it, vi } from "vitest";
import { screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { useCompanyInsightsStore } from "@delegora/core/company";
import { renderWithI18n } from "../../test/i18n";
import { NavigationProvider, type NavigationAdapter } from "../../navigation";
import { CompanyInsights } from "./company-insights";

const mocks = vi.hoisted(() => ({ data: {} as Record<string, unknown> }));

vi.mock("@tanstack/react-query", () => ({
  useQuery: (options: { queryKey?: readonly unknown[]; enabled?: boolean }) => ({
    isPending: false,
    data: options.enabled === false ? undefined : mocks.data[String(options.queryKey?.[0])],
  }),
  useQueries: ({ queries }: { queries: unknown[] }) => queries.map(() => ({ data: undefined })),
}));
vi.mock("@delegora/core/hooks", () => ({ useWorkspaceId: () => "ws-1" }));
vi.mock("../../common/use-viewing-timezone", () => ({ useViewingTimezone: () => "UTC" }));
vi.mock("@delegora/core/projects/queries", () => ({ projectListOptions: () => ({ queryKey: ["projects"] }) }));
vi.mock("@delegora/core/company", async (importOriginal) => {
  const actual = await importOriginal<typeof import("@delegora/core/company")>();
  return {
    ...actual,
    digestOptions: () => ({ queryKey: ["digest"] }),
  };
});
vi.mock("@delegora/core/governance", () => ({
  budgetsOptions: () => ({ queryKey: ["budgets"] }),
  attentionBudgetOptions: () => ({ queryKey: ["attention"], queryFn: () => ({ enabled: false }) }),
  budgetPace: () => ({ elapsed: 0, used: 0, overrunAt: null }),
}));
vi.mock("@delegora/core/dashboard", () => ({
  dashboardUsageByAgentOptions: () => ({ queryKey: ["by-agent"] }),
  dashboardAgentRunTimeOptions: () => ({ queryKey: ["run-time"] }),
  dashboardUsageDailyOptions: () => ({ queryKey: ["daily"] }),
  dashboardRunTimeDailyOptions: () => ({ queryKey: ["run-time-daily"] }),
  dashboardFailuresDailyOptions: () => ({ queryKey: ["failures-daily"] }),
}));
vi.mock("../../runtimes/components/charts", () => ({
  DailyCostChart: () => <div>daily cost chart</div>,
  DailyTasksChart: () => <div>daily runs chart</div>,
  DailyErrorsChart: () => <div>daily failures chart</div>,
}));

const squads = [
  { id: "s-1", name: "Planning", floor_id: "f-1" },
  { id: "s-2", name: "Discovery", floor_id: "f-2" },
] as never[];
const agents = [
  { id: "a-1", name: "Ada", status: "idle", home_squad_id: "s-1" },
  { id: "a-2", name: "Bo", status: "working", home_squad_id: "s-2" },
] as never[];
const departments = [
  { id: "f-1", name: "Executive", squads: [squads[0]] },
  { id: "f-2", name: "Product", squads: [squads[1]] },
] as never[];

function seed() {
  mocks.data = {
    "by-agent": [
      { agent_id: "a-1", provider: "x", model: "m", input_tokens: 0, output_tokens: 0, cache_read_tokens: 0, cache_write_tokens: 0, cost_usd_ticks: 300_000_000_000, task_count: 1 },
      { agent_id: "a-2", provider: "x", model: "m", input_tokens: 0, output_tokens: 0, cache_read_tokens: 0, cache_write_tokens: 0, cost_usd_ticks: 100_000_000_000, task_count: 1 },
    ],
    "run-time": [
      { agent_id: "a-1", total_seconds: 60, task_count: 4, failed_count: 0, cancelled_count: 0 },
      { agent_id: "a-2", total_seconds: 60, task_count: 6, failed_count: 0, cancelled_count: 0 },
    ],
    projects: [
      {
        id: "p-1",
        workspace_id: "ws-1",
        title: "Core Platform",
        description: null,
        icon: null,
        status: "in_progress",
        priority: "high",
        lead_type: null,
        lead_id: null,
        start_date: null,
        due_date: "2020-01-01",
        created_at: "2026-01-01T00:00:00Z",
        updated_at: "2026-06-01T00:00:00Z",
        issue_count: 10,
        done_count: 6,
        progress: { unit: "issues", scope: 10, completed: 6, started: 2, unstarted: 2, cancelled: 0, percent: 60 },
        resource_count: 0,
        squad_ids: ["s-1"],
      },
      {
        id: "p-2",
        workspace_id: "ws-1",
        title: "Mobile Refresh",
        description: null,
        icon: null,
        status: "completed",
        priority: "medium",
        lead_type: null,
        lead_id: null,
        start_date: null,
        due_date: null,
        created_at: "2026-01-01T00:00:00Z",
        updated_at: "2026-05-01T00:00:00Z",
        issue_count: 4,
        done_count: 4,
        resource_count: 0,
        squad_ids: ["s-2"],
      },
    ],
  };
}

beforeEach(() => {
  useCompanyInsightsStore.setState({
    days: 30,
    projectScope: "auto",
    projectStatusFilter: "all",
  });
  seed();
});

describe("CompanyInsights", () => {
  it("reports the whole company with the company-wide charts and per-project progress", () => {
    renderWithI18n(<CompanyInsights departments={departments} squads={squads} agents={agents} department={null} />);
    expect(screen.getByText("Company overview")).toBeInTheDocument();
    expect(screen.getAllByText("$40.00").length).toBeGreaterThan(0);
    expect(screen.getByText("Runs per day")).toBeInTheDocument();
    expect(screen.getByText("No company budget")).toBeInTheDocument();

    const progressHeading = screen.getByRole("heading", { name: "Project progress" });
    const progressCard = progressHeading.closest("section")!;
    expect(within(progressCard).getByText("Core Platform")).toBeInTheDocument();
    expect(within(progressCard).getByText("6/10 done")).toBeInTheDocument();
    expect(within(progressCard).getByText("60%")).toBeInTheDocument();
    expect(within(progressCard).getByText("Overdue")).toBeInTheDocument();
    expect(within(progressCard).getByText("Mobile Refresh")).toBeInTheDocument();
    expect(within(progressCard).getByText("4/4 done")).toBeInTheDocument();
    expect(within(progressCard).getByText("100%")).toBeInTheDocument();
  });

  it("narrows spend, runs, budget empty copy, and projects to the department and drops company-only charts", async () => {
    renderWithI18n(
      <CompanyInsights departments={departments} squads={squads} agents={agents} department={departments[1] ?? null} />,
    );
    expect(screen.getByText("Product")).toBeInTheDocument();
    expect(screen.getAllByText("$10.00").length).toBeGreaterThan(0);
    expect(screen.queryByText("$40.00")).not.toBeInTheDocument();
    expect(screen.queryByText("Runs per day")).not.toBeInTheDocument();
    expect(screen.queryByText("Daily spend")).not.toBeInTheDocument();
    expect(screen.getByText("No department budget")).toBeInTheDocument();

    // Defaults to Product's own project, with a scope toggle to view all workspace projects.
    expect(screen.getByText("Mobile Refresh")).toBeInTheDocument();
    expect(screen.queryByText("Core Platform")).not.toBeInTheDocument();

    await userEvent.click(screen.getByRole("button", { name: "All projects (2)" }));
    expect(screen.getByText("Core Platform")).toBeInTheDocument();
  });

  it("keeps the selected period in the insights store across renders and filters project progress by status", async () => {
    renderWithI18n(<CompanyInsights departments={departments} squads={squads} agents={agents} department={null} />);

    await userEvent.click(screen.getByRole("button", { name: "7d" }));
    expect(useCompanyInsightsStore.getState().days).toBe(7);

    const statusGroup = screen.getByRole("group", { name: "Filter projects by status" });
    await userEvent.click(within(statusGroup).getByRole("button", { name: /Completed/ }));
    expect(screen.getByText("Mobile Refresh")).toBeInTheDocument();
    expect(screen.queryByText("Core Platform")).not.toBeInTheDocument();
  });

  it("links project progress rows to their detail pages when navigation is present", async () => {
    const adapter: NavigationAdapter = {
      push: vi.fn(),
      replace: vi.fn(),
      back: vi.fn(),
      pathname: "/acme/company",
      searchParams: new URLSearchParams("view=overview"),
      hash: "",
      getShareableUrl: (path) => `https://delegora.test${path}`,
    };

    renderWithI18n(
      <NavigationProvider value={adapter}>
        <CompanyInsights
          departments={departments}
          squads={squads}
          agents={agents}
          department={null}
          projectHref={(id) => `/acme/projects/${id}`}
        />
      </NavigationProvider>,
    );

    const link = screen.getByRole("link", { name: /Core Platform/ });
    expect(link).toHaveAttribute("href", "/acme/projects/p-1");
    await userEvent.click(link);
    expect(adapter.push).toHaveBeenCalledWith("/acme/projects/p-1");
  });
});
