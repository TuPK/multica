import { useState } from "react";
import { describe, expect, it, vi } from "vitest";
import { screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { renderWithI18n } from "../../test/i18n";
import { NavigationProvider, type NavigationAdapter } from "../../navigation";
import { CompanyPage } from "./company-page";

vi.mock("@tanstack/react-query", () => ({
  useQuery: (options: { queryKey?: readonly unknown[] }) => {
    const key = String(options.queryKey?.[0] ?? "");
    if (key === "floors") return { isPending: false, data: [{ id: "f-1", name: "Engineering", position: 0 }] };
    if (key === "squads") {
      return {
        isPending: false,
        isSuccess: true,
        data: [{ id: "s-1", name: "SDLC_0", floor_id: "f-1", leader_id: "a-1", member_count: 9 }],
      };
    }
    if (key === "projects") {
      return {
        isPending: false,
        data: [
          {
            id: "p-1",
            workspace_id: "ws-1",
            title: "Delegora Core",
            description: null,
            icon: null,
            status: "in_progress",
            priority: "high",
            lead_type: null,
            lead_id: null,
            start_date: null,
            due_date: null,
            created_at: "2026-01-01T00:00:00Z",
            updated_at: "2026-06-01T00:00:00Z",
            issue_count: 5,
            done_count: 3,
            resource_count: 0,
            squad_ids: ["s-1"],
          },
        ],
      };
    }
    if (key === "agents" || key === "by-agent" || key === "run-time" || key === "daily" || key === "run-time-daily" || key === "failures-daily") {
      return { isPending: false, data: [] };
    }
    return { isPending: false, data: undefined };
  },
  useQueries: ({ queries }: { queries: unknown[] }) => queries.map(() => ({ data: undefined })),
  useQueryClient: () => ({ invalidateQueries: vi.fn() }),
}));
vi.mock("@delegora/core/hooks", () => ({ useWorkspaceId: () => "ws-1" }));
vi.mock("@delegora/core/paths", async (importOriginal) => {
  const actual = await importOriginal<typeof import("@delegora/core/paths")>();
  return {
    ...actual,
    useCurrentWorkspace: () => ({ id: "ws-1", slug: "acme", name: "Acme" }),
    useWorkspaceSlug: () => "acme",
  };
});
vi.mock("@delegora/core/company", async (importOriginal) => {
  const actual = await importOriginal<typeof import("@delegora/core/company")>();
  return {
    ...actual,
    companyFloorsOptions: () => ({ queryKey: ["floors"] }),
    digestOptions: () => ({ queryKey: ["digest"] }),
    useUpdateCompanyFloor: () => ({ mutate: vi.fn(), isPending: false }),
    useSetCompanySeats: () => ({ mutateAsync: vi.fn(), isPending: false }),
  };
});
vi.mock("@delegora/core/workspace/queries", () => ({
  agentListOptions: () => ({ queryKey: ["agents"] }),
  squadListOptions: () => ({ queryKey: ["squads"] }),
  workspaceKeys: { squads: () => ["squads"], agents: () => ["agents"] },
}));
vi.mock("@delegora/core/projects/queries", () => ({
  projectListOptions: () => ({ queryKey: ["projects"] }),
}));
vi.mock("@delegora/core/governance", () => ({
  budgetsOptions: () => ({ queryKey: ["budgets"] }),
  attentionBudgetOptions: () => ({ queryKey: ["attention"] }),
  budgetPace: () => ({ elapsed: 0, used: 0, overrunAt: null }),
}));
vi.mock("@delegora/core/dashboard", () => ({
  dashboardUsageByAgentOptions: () => ({ queryKey: ["by-agent"] }),
  dashboardAgentRunTimeOptions: () => ({ queryKey: ["run-time"] }),
  dashboardUsageDailyOptions: () => ({ queryKey: ["daily"] }),
  dashboardRunTimeDailyOptions: () => ({ queryKey: ["run-time-daily"] }),
  dashboardFailuresDailyOptions: () => ({ queryKey: ["failures-daily"] }),
}));
vi.mock("../../common/use-viewing-timezone", () => ({ useViewingTimezone: () => "UTC" }));
vi.mock("../lib/use-company-admin", () => ({ useCompanyAdmin: () => false }));
vi.mock("../../issues/components/issue-peek", () => ({
  IssuePeekHost: ({ children }: { children: React.ReactNode }) => <>{children}</>,
}));
vi.mock("../../issues/surface/peek-context", () => ({ useIssuePeekActions: () => null }));
vi.mock("../../modals/create-squad", () => ({ CreateSquadModal: () => null }));
vi.mock("./company-plan", () => ({ CompanyFloorPlan: () => <div>floor plan canvas</div> }));
vi.mock("../../runtimes/components/charts", () => ({
  DailyCostChart: () => null,
  DailyTasksChart: () => null,
  DailyErrorsChart: () => null,
}));

function StatefulCompanyPage() {
  const [url, setUrl] = useState("/acme/company");
  const parsed = new URL(url, "https://delegora.test");
  const adapter: NavigationAdapter = {
    push: (next) => setUrl(next),
    replace: (next) => setUrl(next),
    back: vi.fn(),
    pathname: parsed.pathname,
    searchParams: parsed.searchParams,
    hash: parsed.hash,
    getShareableUrl: (path) => `https://delegora.test${path}`,
  };
  return (
    <NavigationProvider value={adapter}>
      <CompanyPage />
    </NavigationProvider>
  );
}

describe("CompanyPage view toggle", () => {
  it("switches from floor plan to org chart when clicking the Org chart tab", async () => {
    renderWithI18n(<StatefulCompanyPage />);

    expect(screen.getByText("floor plan canvas")).toBeInTheDocument();

    await userEvent.click(screen.getByRole("tab", { name: "Org chart" }));

    expect(screen.queryByText("floor plan canvas")).not.toBeInTheDocument();
    expect(screen.getByRole("complementary", { name: "Departments" })).toBeInTheDocument();
    expect(screen.getByRole("heading", { name: "Project progress" })).toBeInTheDocument();
    expect(screen.getByText("Delegora Core")).toBeInTheDocument();
  });
});
