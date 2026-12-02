// @vitest-environment jsdom
// Every id, name, model and number in this file is a test value. None of them is a real workspace,
// runtime, or price.
import { describe, it, expect, vi, beforeEach } from "vitest";
import { fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { ManagedAgents } from "./ManagedAgents";
import { PlatformApiError } from "../api/client";
import type { ManagedAgent } from "../api/schemas";
import { findAlert } from "../test/alert";

const mockUseManagedAgents = vi.fn();
const mockRefetch = vi.fn();
const mockCreateMutateAsync = vi.fn();
const mockUpdateMutateAsync = vi.fn();
const mockPauseMutateAsync = vi.fn();
const mockResumeMutateAsync = vi.fn();
const mockScheduleMutateAsync = vi.fn();

vi.mock("../api/hooks", () => ({
  useManagedAgents: () => mockUseManagedAgents(),
  useCreateManagedAgent: () => ({ mutateAsync: mockCreateMutateAsync, isPending: false }),
  useUpdateManagedAgent: () => ({ mutateAsync: mockUpdateMutateAsync, isPending: false }),
  usePauseManagedAgent: () => ({ mutateAsync: mockPauseMutateAsync, isPending: false }),
  useResumeManagedAgent: () => ({ mutateAsync: mockResumeMutateAsync, isPending: false }),
  useScheduleManagedAgentMetering: () => ({ mutateAsync: mockScheduleMutateAsync, isPending: false }),
}));

const WORKSPACE_ID = "00000000-0000-4000-8000-000000000001";
const RUNTIME_ID = "00000000-0000-4000-8000-000000000002";
const AGENT_ID = "00000000-0000-4000-8000-0000000000a1";
const PAUSED_AGENT_ID = "00000000-0000-4000-8000-0000000000a2";

const activeAgent: ManagedAgent = {
  agent_id: AGENT_ID,
  workspace_id: WORKSPACE_ID,
  workspace_name: "Test workspace 1",
  runtime_id: RUNTIME_ID,
  billing_mode: "free",
  status: "active",
  free_task_cap: 1,
  metered_from: null,
  created_at: "2026-01-01T00:00:00Z",
};

const pausedAgent: ManagedAgent = {
  ...activeAgent,
  agent_id: PAUSED_AGENT_ID,
  workspace_id: "00000000-0000-4000-8000-000000000003",
  workspace_name: "Test workspace 2",
  billing_mode: "metered",
  status: "paused",
  free_task_cap: 2,
  metered_from: "2026-02-01T00:00:00Z",
};

function listResult(data: ManagedAgent[]) {
  return { data, isLoading: false, isError: false, error: null, refetch: mockRefetch };
}

function rowOf(workspaceName: string): HTMLElement {
  return screen.getByText(workspaceName).closest("tr") as HTMLElement;
}

// The number field commits what was typed on blur, so a test types and then leaves the field.
function setNumber(input: HTMLElement, value: string) {
  fireEvent.change(input, { target: { value } });
  fireEvent.blur(input);
}

async function fillCreateForm(user: ReturnType<typeof userEvent.setup>, dialog: HTMLElement) {
  await user.type(within(dialog).getByLabelText(/Workspace ID/i), WORKSPACE_ID);
  await user.type(within(dialog).getByLabelText(/Runtime ID/i), RUNTIME_ID);
  await user.type(within(dialog).getByLabelText(/^Name/i), "test-agent-1");
  await user.type(within(dialog).getByLabelText(/^Model/i), "test-model-1");
}

describe("ManagedAgents screen", () => {
  beforeEach(() => {
    vi.clearAllMocks();
    mockUseManagedAgents.mockReturnValue(listResult([activeAgent, pausedAgent]));
    mockCreateMutateAsync.mockResolvedValue(activeAgent);
    mockUpdateMutateAsync.mockResolvedValue({ ...activeAgent, free_task_cap: 2 });
    mockPauseMutateAsync.mockResolvedValue({ ...activeAgent, status: "paused" });
    mockResumeMutateAsync.mockResolvedValue({ ...pausedAgent, status: "active" });
    mockScheduleMutateAsync.mockResolvedValue({
      ...activeAgent,
      billing_mode: "metered",
      metered_from: "2026-03-01T00:00:00Z",
    });
  });

  it("lists agents with workspace, ids, billing, status, cap and metered date, and never the model", () => {
    // The list response carries no model. The row is given one anyway, to show the screen does not render it.
    const withModel = { ...activeAgent, model: "test-model-1" } as ManagedAgent;
    mockUseManagedAgents.mockReturnValue(listResult([withModel]));

    render(<ManagedAgents />);

    expect(screen.getByRole("heading", { name: "Managed agents" })).toBeInTheDocument();
    const headers = screen.getAllByRole("columnheader").map((h) => h.textContent?.trim() ?? "");
    expect(headers).toEqual([
      "Workspace",
      "Agent ID",
      "Runtime ID",
      "Billing mode",
      "Status",
      "Free task cap",
      "Metered from",
      "Action",
    ]);

    const row = rowOf("Test workspace 1");
    expect(row).toHaveTextContent(WORKSPACE_ID);
    expect(row).toHaveTextContent(AGENT_ID);
    expect(row).toHaveTextContent(RUNTIME_ID);
    expect(row).toHaveTextContent("Free");
    expect(row).toHaveTextContent("Active");
    expect(row).toHaveTextContent("1");
    expect(row).toHaveTextContent("-");
    expect(screen.queryByText("test-model-1")).not.toBeInTheDocument();
    expect(document.body).not.toHaveTextContent("test-model-1");
  });

  it("shows the metered date and the paused status of a metered agent", () => {
    render(<ManagedAgents />);

    const row = rowOf("Test workspace 2");
    expect(row).toHaveTextContent("Metered");
    expect(row).toHaveTextContent("Paused");
    expect(row).toHaveTextContent(new Date("2026-02-01T00:00:00Z").toLocaleString());
  });

  it("shows a loading state while the list loads", () => {
    mockUseManagedAgents.mockReturnValue({ ...listResult([]), isLoading: true, data: undefined });
    render(<ManagedAgents />);
    expect(screen.getByText("Loading managed agents...")).toBeInTheDocument();
  });

  it("shows an error state with retry when the list fails", () => {
    mockUseManagedAgents.mockReturnValue({
      ...listResult([]),
      isError: true,
      error: new Error("test server error"),
    });
    render(<ManagedAgents />);

    expect(findAlert()).toHaveTextContent("Failed to load managed agents");
    expect(screen.getByText("test server error")).toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: "Try again" }));
    expect(mockRefetch).toHaveBeenCalledTimes(1);
  });

  it("shows an empty state when no agent exists", () => {
    mockUseManagedAgents.mockReturnValue(listResult([]));
    render(<ManagedAgents />);

    expect(screen.getByText("No managed agents")).toBeInTheDocument();
    expect(
      screen.getByText("Create one to run an agent in a customer workspace on one of its runtimes."),
    ).toBeInTheDocument();
  });

  it("creates an agent with the entered values and closes the dialog on success", async () => {
    const user = userEvent.setup();
    render(<ManagedAgents />);

    await user.click(screen.getByRole("button", { name: "Create managed agent" }));
    const dialog = await screen.findByRole("dialog");
    await fillCreateForm(user, dialog);
    setNumber(within(dialog).getByRole("spinbutton"), "1");
    fireEvent.click(within(dialog).getByRole("button", { name: "Create" }));

    await waitFor(() => {
      expect(mockCreateMutateAsync).toHaveBeenCalledWith({
        workspace_id: WORKSPACE_ID,
        runtime_id: RUNTIME_ID,
        name: "test-agent-1",
        model: "test-model-1",
        free_task_cap: 1,
      });
    });
    await waitFor(() => expect(screen.queryByRole("dialog")).not.toBeInTheDocument());
  });

  it("sends the description only when one was entered", async () => {
    const user = userEvent.setup();
    render(<ManagedAgents />);

    await user.click(screen.getByRole("button", { name: "Create managed agent" }));
    const dialog = await screen.findByRole("dialog");
    await fillCreateForm(user, dialog);
    await user.type(within(dialog).getByLabelText(/Description/i), "test description 1");
    setNumber(within(dialog).getByRole("spinbutton"), "2");
    fireEvent.click(within(dialog).getByRole("button", { name: "Create" }));

    await waitFor(() => {
      expect(mockCreateMutateAsync).toHaveBeenCalledWith(
        expect.objectContaining({ free_task_cap: 2, description: "test description 1" }),
      );
    });
  });

  it("maps the runtime_offline code to its message and keeps the dialog open", async () => {
    mockCreateMutateAsync.mockRejectedValue(
      new PlatformApiError(409, "runtime_offline", "runtime is not online"),
    );
    const user = userEvent.setup();
    render(<ManagedAgents />);

    await user.click(screen.getByRole("button", { name: "Create managed agent" }));
    const dialog = await screen.findByRole("dialog");
    await fillCreateForm(user, dialog);
    setNumber(within(dialog).getByRole("spinbutton"), "1");
    fireEvent.click(within(dialog).getByRole("button", { name: "Create" }));

    expect(await screen.findByText("The runtime is offline. Bring it online, then try again.")).toBeInTheDocument();
    expect(screen.queryByText("runtime is not online")).not.toBeInTheDocument();
    expect(screen.getByRole("dialog")).toBeInTheDocument();
  });

  it("shows the server text for an error code the console does not map", async () => {
    mockCreateMutateAsync.mockRejectedValue(new PlatformApiError(409, "name_taken", "test name is taken"));
    const user = userEvent.setup();
    render(<ManagedAgents />);

    await user.click(screen.getByRole("button", { name: "Create managed agent" }));
    const dialog = await screen.findByRole("dialog");
    await fillCreateForm(user, dialog);
    setNumber(within(dialog).getByRole("spinbutton"), "1");
    fireEvent.click(within(dialog).getByRole("button", { name: "Create" }));

    expect(await screen.findByText("test name is taken")).toBeInTheDocument();
  });

  it("blocks the create request and names each invalid field", async () => {
    const user = userEvent.setup();
    render(<ManagedAgents />);

    await user.click(screen.getByRole("button", { name: "Create managed agent" }));
    const dialog = await screen.findByRole("dialog");
    fireEvent.click(within(dialog).getByRole("button", { name: "Create" }));

    expect(await within(dialog).findByText("Enter the workspace ID as a UUID.")).toBeInTheDocument();
    expect(within(dialog).getByText("Enter the runtime ID as a UUID.")).toBeInTheDocument();
    expect(within(dialog).getByText("Name is required.")).toBeInTheDocument();
    expect(within(dialog).getByText("Model is required.")).toBeInTheDocument();
    expect(within(dialog).getByText("Free task cap must be a whole number of 0 or more.")).toBeInTheDocument();
    expect(mockCreateMutateAsync).not.toHaveBeenCalled();
  });

  it("pauses an active agent from its row", async () => {
    render(<ManagedAgents />);

    fireEvent.click(within(rowOf("Test workspace 1")).getByRole("button", { name: "Pause" }));

    await waitFor(() => expect(mockPauseMutateAsync).toHaveBeenCalledWith({ agentId: AGENT_ID }));
    expect(mockResumeMutateAsync).not.toHaveBeenCalled();
  });

  it("resumes a paused agent and offers no pause action on it", async () => {
    render(<ManagedAgents />);

    const pausedRow = rowOf("Test workspace 2");
    expect(within(pausedRow).queryByRole("button", { name: "Pause" })).not.toBeInTheDocument();
    fireEvent.click(within(pausedRow).getByRole("button", { name: "Resume" }));

    await waitFor(() => expect(mockResumeMutateAsync).toHaveBeenCalledWith({ agentId: PAUSED_AGENT_ID }));
    expect(mockPauseMutateAsync).not.toHaveBeenCalled();
  });

  it("shows a failed pause in an alert", async () => {
    mockPauseMutateAsync.mockRejectedValue(new PlatformApiError(403, "forbidden", "test refusal"));
    render(<ManagedAgents />);

    fireEvent.click(within(rowOf("Test workspace 1")).getByRole("button", { name: "Pause" }));

    expect(await screen.findByText("Your staff role cannot change managed agents.")).toBeInTheDocument();
    expect(findAlert()).toHaveTextContent("Your staff role cannot change managed agents.");
  });

  it("rejects a negative free task cap in the cap dialog and sends nothing", async () => {
    render(<ManagedAgents />);

    fireEvent.click(within(rowOf("Test workspace 1")).getByRole("button", { name: "Edit free task cap" }));
    const dialog = await screen.findByRole("dialog");
    const cap = within(dialog).getByRole("spinbutton") as HTMLInputElement;
    expect(cap.value).toBe("1");

    setNumber(cap, "-1");
    fireEvent.click(within(dialog).getByRole("button", { name: "Save" }));

    expect(
      await within(dialog).findByText("Free task cap must be a whole number of 0 or more."),
    ).toBeInTheDocument();
    expect(mockUpdateMutateAsync).not.toHaveBeenCalled();
  });

  it("saves a new free task cap for the agent it was opened on", async () => {
    render(<ManagedAgents />);

    fireEvent.click(within(rowOf("Test workspace 2")).getByRole("button", { name: "Edit free task cap" }));
    const dialog = await screen.findByRole("dialog");
    const cap = within(dialog).getByRole("spinbutton") as HTMLInputElement;
    expect(cap.value).toBe("2");

    setNumber(cap, "1");
    fireEvent.click(within(dialog).getByRole("button", { name: "Save" }));

    await waitFor(() => {
      expect(mockUpdateMutateAsync).toHaveBeenCalledWith({ agentId: PAUSED_AGENT_ID, free_task_cap: 1 });
    });
    await waitFor(() => expect(screen.queryByRole("dialog")).not.toBeInTheDocument());
  });

  it("offers Switch to metering only on a free agent", () => {
    render(<ManagedAgents />);

    expect(
      within(rowOf("Test workspace 1")).getByRole("button", { name: "Switch to metering" }),
    ).toBeInTheDocument();
    expect(
      within(rowOf("Test workspace 2")).queryByRole("button", { name: "Switch to metering" }),
    ).not.toBeInTheDocument();
  });

  it("switches a free agent to metering after the confirm and shows the date metering starts", async () => {
    render(<ManagedAgents />);

    fireEvent.click(within(rowOf("Test workspace 1")).getByRole("button", { name: "Switch to metering" }));
    const dialog = await screen.findByRole("dialog");
    expect(
      within(dialog).getByText("The switch takes effect after the notice period. The customer is emailed once."),
    ).toBeInTheDocument();
    expect(mockScheduleMutateAsync).not.toHaveBeenCalled();

    fireEvent.click(within(dialog).getByRole("button", { name: "Switch to metering" }));

    await waitFor(() => expect(mockScheduleMutateAsync).toHaveBeenCalledWith({ agentId: AGENT_ID }));
    const meteredFrom = new Date("2026-03-01T00:00:00Z").toLocaleString();
    expect(await screen.findByText(`Metering starts ${meteredFrom} for Test workspace 1.`)).toBeInTheDocument();
    await waitFor(() => expect(screen.queryByRole("dialog")).not.toBeInTheDocument());
  });

  it.each([
    [
      "pricing_not_configured",
      "The pricing row is missing a value. Add a pricing row with every value set, then try again.",
    ],
    ["already_metered", "This agent already bills by metering."],
    [
      "notice_not_sent",
      "The notice to the customer could not be sent, so metering was not switched on. Try again.",
    ],
  ])("maps %s to its message and keeps the dialog open", async (code, message) => {
    mockScheduleMutateAsync.mockRejectedValueOnce(new PlatformApiError(409, code, "test refusal"));
    render(<ManagedAgents />);

    fireEvent.click(within(rowOf("Test workspace 1")).getByRole("button", { name: "Switch to metering" }));
    const dialog = await screen.findByRole("dialog");
    fireEvent.click(within(dialog).getByRole("button", { name: "Switch to metering" }));

    expect(await within(dialog).findByText(message)).toBeInTheDocument();
    expect(findAlert()).toHaveTextContent(message);
    expect(screen.getByRole("dialog")).toBeInTheDocument();
  });
});
