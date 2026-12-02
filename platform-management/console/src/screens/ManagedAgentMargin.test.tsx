// @vitest-environment jsdom
// Every number, date and id in this file is a test value (for example revenue 2, model cost 1
// and infra cost 0). None of them is a real amount.
import { describe, it, expect, vi, beforeEach } from "vitest";
import { fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { ManagedAgentMargin } from "./ManagedAgentMargin";
import { PlatformApiError } from "../api/client";
import type { ManagedAgentMarginRow } from "../api/schemas";
import { findAlert } from "../test/alert";

const mockUseMargin = vi.fn();
const mockRefetch = vi.fn();
const mockSetInfraMutateAsync = vi.fn();
const mockCloseMutateAsync = vi.fn();

vi.mock("../api/hooks", () => ({
  useManagedAgentMargin: (period: string | null) => mockUseMargin(period),
  useSetManagedAgentInfra: () => ({ mutateAsync: mockSetInfraMutateAsync, isPending: false }),
  useCloseManagedAgentPeriod: () => ({ mutateAsync: mockCloseMutateAsync, isPending: false }),
}));

const OPEN_NO_INFRA_ID = "00000000-0000-4000-8000-0000000000b1";
const OPEN_WITH_INFRA_ID = "00000000-0000-4000-8000-0000000000b2";
const CLOSED_ID = "00000000-0000-4000-8000-0000000000b3";

// Profit is revenue minus model cost minus infra cost; margin is profit divided by revenue.
const openNoInfra: ManagedAgentMarginRow = {
  agent_id: OPEN_NO_INFRA_ID,
  workspace_id: "00000000-0000-4000-8000-000000000001",
  workspace_name: "Test workspace 1",
  status: "open",
  revenue_vnd: 2,
  model_cost_vnd: 1,
  infra_cost_vnd: null,
  profit_vnd: null,
  margin: null,
};

const openWithInfra: ManagedAgentMarginRow = {
  agent_id: OPEN_WITH_INFRA_ID,
  workspace_id: "00000000-0000-4000-8000-000000000002",
  workspace_name: "Test workspace 2",
  status: "open",
  revenue_vnd: 2,
  model_cost_vnd: 1,
  infra_cost_vnd: 0,
  profit_vnd: 1,
  margin: 0.5,
};

const closedRow: ManagedAgentMarginRow = {
  agent_id: CLOSED_ID,
  workspace_id: "00000000-0000-4000-8000-000000000003",
  workspace_name: "Test workspace 3",
  status: "closed",
  revenue_vnd: 4,
  model_cost_vnd: 1,
  infra_cost_vnd: 1,
  profit_vnd: 2,
  margin: 0.5,
};

function reportResult(agents: ManagedAgentMarginRow[]) {
  return { data: agents, isLoading: false, isError: false, error: null, refetch: mockRefetch };
}

function currentPeriod(): string {
  return new Date().toISOString().slice(0, 7);
}

function rowOf(workspaceName: string): HTMLElement {
  return screen.getByText(workspaceName).closest("tr") as HTMLElement;
}

// Column order: workspace, status, revenue, model cost, infra cost, profit, margin.
function cellsOf(row: HTMLElement): HTMLElement[] {
  return within(row).getAllByRole("cell");
}

// The number field commits what was typed on blur.
function setNumber(input: HTMLElement, value: string) {
  fireEvent.change(input, { target: { value } });
  fireEvent.blur(input);
}

describe("ManagedAgentMargin screen", () => {
  beforeEach(() => {
    vi.clearAllMocks();
    mockUseMargin.mockReturnValue(reportResult([openNoInfra, openWithInfra, closedRow]));
    mockSetInfraMutateAsync.mockResolvedValue({ ...openNoInfra, infra_cost_vnd: 3 });
    mockCloseMutateAsync.mockResolvedValue({ closed: 2 });
  });

  it("opens on the current UTC month and loads that period", () => {
    render(<ManagedAgentMargin />);

    expect(screen.getByRole("heading", { name: "Managed agent profit" })).toBeInTheDocument();
    expect(screen.getByRole("textbox", { name: /Period \(UTC, YYYY-MM\)/i })).toHaveValue(currentPeriod());
    expect(mockUseMargin).toHaveBeenLastCalledWith(currentPeriod());
  });

  it("does not load a report for a period that is not YYYY-MM and says so", () => {
    render(<ManagedAgentMargin />);

    fireEvent.change(screen.getByRole("textbox", { name: /Period \(UTC, YYYY-MM\)/i }), {
      target: { value: "2026-13" },
    });

    expect(mockUseMargin).toHaveBeenLastCalledWith(null);
    expect(screen.getByText("Enter the period as YYYY-MM.")).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Close period" })).toBeDisabledControl();
  });

  it("shows a dash for a null profit or margin and 'Not entered' for an open row without infra", () => {
    render(<ManagedAgentMargin />);

    const noInfra = rowOf("Test workspace 1");
    const noInfraCells = cellsOf(noInfra);
    expect(within(noInfra).getByText("Open")).toBeInTheDocument();
    expect(noInfraCells[4]).toHaveTextContent("Not entered");
    expect(noInfraCells[4]).toContainElement(within(noInfra).getByRole("spinbutton"));
    expect(noInfraCells[5]).toHaveTextContent(/^-$/);
    expect(noInfraCells[6]).toHaveTextContent(/^-$/);

    const withInfra = rowOf("Test workspace 2");
    const withInfraCells = cellsOf(withInfra);
    expect(withInfraCells[4]).not.toHaveTextContent("Not entered");
    expect(withInfraCells[5]).toHaveTextContent("1 VND");
    expect(withInfraCells[6]).toHaveTextContent("50.0%");
  });

  it("shows a closed row's infra cost read-only, with money in VND and a one-decimal margin", () => {
    render(<ManagedAgentMargin />);

    const closed = rowOf("Test workspace 3");
    const cells = cellsOf(closed);
    expect(within(closed).getByText("Closed")).toBeInTheDocument();
    expect(within(closed).queryByRole("spinbutton")).not.toBeInTheDocument();
    expect(within(closed).queryByRole("button", { name: "Save" })).not.toBeInTheDocument();
    expect(cells[2]).toHaveTextContent("4 VND");
    expect(cells[4]).toHaveTextContent("1 VND");
    expect(cells[6]).toHaveTextContent("50.0%");
  });

  it("saves the infra cost of an open row as a whole number", async () => {
    render(<ManagedAgentMargin />);

    const row = rowOf("Test workspace 1");
    setNumber(within(row).getByRole("spinbutton"), "3");
    fireEvent.click(within(row).getByRole("button", { name: "Save" }));

    await waitFor(() => {
      expect(mockSetInfraMutateAsync).toHaveBeenCalledWith({
        period: currentPeriod(),
        agentId: OPEN_NO_INFRA_ID,
        infra_cost_vnd: 3,
      });
    });
  });

  it("rejects a negative infra cost and sends nothing", async () => {
    render(<ManagedAgentMargin />);

    const row = rowOf("Test workspace 1");
    setNumber(within(row).getByRole("spinbutton"), "-1");
    fireEvent.click(within(row).getByRole("button", { name: "Save" }));

    expect(await within(row).findByText("Enter a whole number of 0 or more.")).toBeInTheDocument();
    expect(mockSetInfraMutateAsync).not.toHaveBeenCalled();
  });

  it("shows the period_closed message when an infra save is refused", async () => {
    mockSetInfraMutateAsync.mockRejectedValueOnce(new PlatformApiError(409, "period_closed", "test closed"));
    render(<ManagedAgentMargin />);

    const row = rowOf("Test workspace 1");
    setNumber(within(row).getByRole("spinbutton"), "3");
    fireEvent.click(within(row).getByRole("button", { name: "Save" }));

    expect(await screen.findByText("This period is closed, so its figures can no longer change.")).toBeInTheDocument();
    expect(findAlert()).toHaveTextContent("This period is closed");
  });

  it("keeps the close dialog open and shows the period_not_ended message", async () => {
    mockCloseMutateAsync.mockRejectedValueOnce(new PlatformApiError(409, "period_not_ended", "test not ended"));
    render(<ManagedAgentMargin />);

    fireEvent.click(screen.getByRole("button", { name: "Close period" }));
    const dialog = await screen.findByRole("dialog");
    fireEvent.click(within(dialog).getByRole("button", { name: "Confirm close" }));

    expect(
      await within(dialog).findByText("This period has not ended yet, so it cannot be closed."),
    ).toBeInTheDocument();
    expect(screen.getByRole("dialog")).toBeInTheDocument();
  });

  it("confirms the close, then shows the count the server returned", async () => {
    render(<ManagedAgentMargin />);

    fireEvent.click(screen.getByRole("button", { name: "Close period" }));
    const dialog = await screen.findByRole("dialog");
    expect(
      within(dialog).getByText(
        "Closing freezes the revenue and model cost of every agent in this period and adds the revenue to the workspaces' usage invoices.",
      ),
    ).toBeInTheDocument();
    expect(mockCloseMutateAsync).not.toHaveBeenCalled();

    fireEvent.click(within(dialog).getByRole("button", { name: "Confirm close" }));

    await waitFor(() => {
      expect(mockCloseMutateAsync).toHaveBeenCalledWith({ period: currentPeriod() });
    });
    expect(await screen.findByText(`Closed 2 agent periods for ${currentPeriod()}.`)).toBeInTheDocument();
    await waitFor(() => expect(screen.queryByRole("dialog")).not.toBeInTheDocument());
  });

  it("keeps the close dialog open and shows the usage_line_blocked message", async () => {
    mockCloseMutateAsync.mockRejectedValueOnce(new PlatformApiError(409, "usage_line_blocked", "test blocked"));
    render(<ManagedAgentMargin />);

    fireEvent.click(screen.getByRole("button", { name: "Close period" }));
    const dialog = await screen.findByRole("dialog");
    fireEvent.click(within(dialog).getByRole("button", { name: "Confirm close" }));

    expect(
      await within(dialog).findByText("The workspace billing currency or plan blocks this usage line."),
    ).toBeInTheDocument();
    expect(screen.getByRole("dialog")).toBeInTheDocument();
  });

  it("shows the empty state when no agent has a row in the period", () => {
    mockUseMargin.mockReturnValue(reportResult([]));
    render(<ManagedAgentMargin />);

    expect(screen.getByText("No managed agents in this period")).toBeInTheDocument();
  });

  it("shows the error state with retry when the report fails", () => {
    mockUseMargin.mockReturnValue({
      ...reportResult([]),
      isError: true,
      error: new Error("test server error"),
    });
    render(<ManagedAgentMargin />);

    expect(findAlert()).toHaveTextContent("Failed to load the profit report");
    fireEvent.click(screen.getByRole("button", { name: "Try again" }));
    expect(mockRefetch).toHaveBeenCalledTimes(1);
  });
});
