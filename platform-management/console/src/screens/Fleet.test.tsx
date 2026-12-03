// @vitest-environment jsdom
// Every id, name, and amount in this file is a test value. None of them is a real machine,
// workspace, or price.
import { describe, it, expect, vi, beforeEach } from "vitest";
import { fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { Fleet } from "./Fleet";
import { PlatformApiError } from "../api/client";
import type { FleetNode, ModelCap } from "../api/schemas";
import { findAlert } from "../test/alert";

const mockUseFleetNodes = vi.fn();
const mockUseModelCaps = vi.fn();
const mockRefetchNodes = vi.fn();
const mockRefetchCaps = vi.fn();
const mockStopMutateAsync = vi.fn();
const mockRemoveMutateAsync = vi.fn();
const mockSetCapMutateAsync = vi.fn();

vi.mock("../api/hooks", () => ({
  useFleetNodes: () => mockUseFleetNodes(),
  useModelCaps: () => mockUseModelCaps(),
  useStopFleetNode: () => ({ mutateAsync: mockStopMutateAsync, isPending: false }),
  useRemoveFleetNode: () => ({ mutateAsync: mockRemoveMutateAsync, isPending: false }),
  useSetModelCap: () => ({ mutateAsync: mockSetCapMutateAsync, isPending: false }),
}));

const WORKSPACE_ID = "00000000-0000-4000-8000-000000000001";
const NODE_ID = "00000000-0000-4000-8000-0000000000b1";
const STOPPED_NODE_ID = "00000000-0000-4000-8000-0000000000b2";

const runningNode: FleetNode = {
  id: NODE_ID,
  workspace_id: WORKSPACE_ID,
  name: "test-machine-1",
  status: "running",
  last_active_at: "2026-03-01T10:00:00Z",
  created_at: "2026-02-01T00:00:00Z",
  month_cost_micro_usd: 1_500_000,
};

const stoppedNode: FleetNode = {
  id: STOPPED_NODE_ID,
  workspace_id: "00000000-0000-4000-8000-000000000002",
  name: "test-machine-2",
  status: "stopped",
  last_active_at: null,
  created_at: "2026-02-01T00:00:00Z",
  month_cost_micro_usd: 250,
};

const globalCap: ModelCap = {
  kind: "global_daily",
  workspace_id: null,
  cap_micro_usd: 25_000_000,
  updated_at: "2026-03-01T00:00:00Z",
};

const workspaceCap: ModelCap = {
  kind: "workspace_monthly",
  workspace_id: WORKSPACE_ID,
  cap_micro_usd: 5_500_000,
  updated_at: "2026-03-01T01:00:00Z",
};

function nodesResult(data: FleetNode[]) {
  return { data, isLoading: false, isError: false, error: null, refetch: mockRefetchNodes };
}

function capsResult(data: ModelCap[]) {
  return { data, isLoading: false, isError: false, error: null, refetch: mockRefetchCaps };
}

function rowOf(name: string): HTMLElement {
  return screen.getByText(name).closest("tr") as HTMLElement;
}

describe("Fleet screen", () => {
  beforeEach(() => {
    vi.clearAllMocks();
    mockUseFleetNodes.mockReturnValue(nodesResult([runningNode, stoppedNode]));
    mockUseModelCaps.mockReturnValue(capsResult([globalCap, workspaceCap]));
    mockStopMutateAsync.mockResolvedValue({ ...runningNode, status: "stopped" });
    mockRemoveMutateAsync.mockResolvedValue({ removed: true, node_id: NODE_ID });
    mockSetCapMutateAsync.mockResolvedValue(globalCap);
  });

  it("lists machines with name, workspace, status, last active, and monthly spend in USD without extra fields", () => {
    const withSecrets = {
      ...runningNode,
      token: "secret-token-value",
      hash: "secret-hash-value",
      owner: "secret-owner@example.com",
      machine_name: "internal-host.example.invalid",
    } as FleetNode;
    mockUseFleetNodes.mockReturnValue(nodesResult([withSecrets, stoppedNode]));

    render(<Fleet userRole="system_admin" />);

    expect(screen.getByRole("heading", { name: "Managed machines" })).toBeInTheDocument();

    const row = rowOf("test-machine-1");
    expect(row).toHaveTextContent("test-machine-1");
    expect(row).toHaveTextContent(WORKSPACE_ID);
    expect(row).toHaveTextContent("Running");
    expect(row).toHaveTextContent("$1.50");

    const row2 = rowOf("test-machine-2");
    expect(row2).toHaveTextContent("$0.00025");

    const bodyText = document.body.textContent ?? "";
    expect(bodyText).not.toContain("secret-token-value");
    expect(bodyText).not.toContain("secret-hash-value");
    expect(bodyText).not.toContain("secret-owner@example.com");
    expect(bodyText).not.toContain("internal-host.example.invalid");
  });

  it("stops a machine only after confirmation", async () => {
    const user = userEvent.setup();
    render(<Fleet userRole="system_admin" />);

    await user.click(within(rowOf("test-machine-1")).getByRole("button", { name: "Stop" }));
    expect(mockStopMutateAsync).not.toHaveBeenCalled();

    const dialog = await screen.findByRole("dialog");
    await user.click(within(dialog).getByRole("button", { name: "Stop machine" }));

    await waitFor(() => expect(mockStopMutateAsync).toHaveBeenCalledWith({ nodeId: NODE_ID }));
  });

  it("removes a machine after confirmation and states that data is kept", async () => {
    const user = userEvent.setup();
    render(<Fleet userRole="system_admin" />);

    await user.click(within(rowOf("test-machine-1")).getByRole("button", { name: "Remove" }));
    expect(mockRemoveMutateAsync).not.toHaveBeenCalled();

    const dialog = await screen.findByRole("dialog");
    expect(dialog).toHaveTextContent(/data is kept/i);
    await user.click(within(dialog).getByRole("button", { name: "Remove machine" }));

    await waitFor(() => expect(mockRemoveMutateAsync).toHaveBeenCalledWith({ nodeId: NODE_ID }));
  });

  it("shows short i18n messages for 403 and 409 errors instead of raw server text", async () => {
    const user = userEvent.setup();
    mockStopMutateAsync.mockRejectedValueOnce(new PlatformApiError(403, "forbidden", "raw 403 text"));

    render(<Fleet userRole="system_admin" />);

    await user.click(within(rowOf("test-machine-1")).getByRole("button", { name: "Stop" }));
    let dialog = await screen.findByRole("dialog");
    await user.click(within(dialog).getByRole("button", { name: "Stop machine" }));

    const alert403 = await waitFor(() => findAlert(dialog));
    expect(alert403).toHaveTextContent(/cannot change managed machines/i);
    expect(alert403.textContent).not.toContain("raw 403 text");

    await user.click(within(dialog).getByRole("button", { name: "Cancel" }));

    mockStopMutateAsync.mockRejectedValueOnce(new PlatformApiError(409, "node_state", "raw 409 text"));
    await user.click(within(rowOf("test-machine-1")).getByRole("button", { name: "Stop" }));
    dialog = await screen.findByRole("dialog");
    await user.click(within(dialog).getByRole("button", { name: "Stop machine" }));

    const alert409 = await waitFor(() => findAlert(dialog));
    expect(alert409).toHaveTextContent(/not in a state that allows this/i);
    expect(alert409.textContent).not.toContain("raw 409 text");
  });

  it("renders current model caps and sends rounded micro-USD from the USD form", async () => {
    const user = userEvent.setup();
    render(<Fleet userRole="system_admin" />);

    expect(screen.getByText("$25.00")).toBeInTheDocument();
    expect(screen.getByText("$5.50")).toBeInTheDocument();

    const capInput = screen.getByLabelText(/Cap \(USD\)/i);
    fireEvent.change(capInput, { target: { value: "-5" } });
    fireEvent.blur(capInput);
    await user.click(screen.getByRole("button", { name: "Save cap" }));
    expect(mockSetCapMutateAsync).not.toHaveBeenCalled();

    fireEvent.change(capInput, { target: { value: "12.3456789" } });
    fireEvent.blur(capInput);
    await user.click(screen.getByRole("button", { name: "Save cap" }));

    await waitFor(() =>
      expect(mockSetCapMutateAsync).toHaveBeenCalledWith({
        kind: "global_daily",
        cap_micro_usd: 12_345_679,
      }),
    );
  });

  it("hides stop, remove, and cap form when the user is not system_admin", () => {
    render(<Fleet userRole="support" />);

    expect(screen.queryByRole("button", { name: "Stop" })).not.toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Remove" })).not.toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Save cap" })).not.toBeInTheDocument();
  });
});
