// @vitest-environment jsdom

import { cleanup, fireEvent, screen, waitFor, within } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import type { IssueWorkflow } from "@delegora/core/types";
import { renderWithI18n } from "../../test/i18n";
import { NavigationProvider, type NavigationAdapter } from "../../navigation";
import { WorkflowManagePage } from "./workflow-manage-page";

const { apiMock, testWorkflows, testUsage } = vi.hoisted(() => {
  const testWorkflows = [
    {
      id: "wf-default",
      workspace_id: "ws-1",
      name: "Default Workflow",
      description: "Standard delivery pipeline",
      is_default: true,
      owner_id: null,
      steps: [
        { status_key: "todo", handler: { type: "none" }, instructions: "", transitions: [] },
        {
          status_key: "in_progress",
          handler: { type: "agent", id: "agent-1" },
          instructions: "",
          transitions: [],
        },
        { status_key: "done", handler: { type: "none" }, instructions: "", transitions: [] },
        { status_key: "cancelled", handler: { type: "none" }, instructions: "", transitions: [] },
      ],
      created_at: "2026-10-01T00:00:00Z",
      updated_at: "2026-10-15T00:00:00Z",
    },
    {
      id: "wf-custom",
      workspace_id: "ws-1",
      name: "Custom QA Workflow",
      description: "For QA testing squads",
      is_default: false,
      owner_id: "user-1",
      steps: [
        { status_key: "todo", handler: { type: "none" }, instructions: "", transitions: [] },
        { status_key: "done", handler: { type: "none" }, instructions: "", transitions: [] },
        { status_key: "cancelled", handler: { type: "none" }, instructions: "", transitions: [] },
      ],
      created_at: "2026-10-02T00:00:00Z",
      updated_at: "2026-10-16T00:00:00Z",
    },
  ] as IssueWorkflow[];
  const testUsage = [
    { workflow_id: "wf-default", squad_ids: ["sq-1"], agent_ids: ["agent-1"] },
    { workflow_id: "wf-custom", squad_ids: [], agent_ids: [] },
  ];
  return {
    testWorkflows,
    testUsage,
    apiMock: {
      listIssueWorkflows: vi.fn(),
      listIssueWorkflowUsage: vi.fn(),
      createIssueWorkflow: vi.fn(),
      deleteIssueWorkflow: vi.fn(),
    },
  };
});

vi.mock("@delegora/core/api", async (importOriginal) => {
  const actual = await importOriginal<typeof import("@delegora/core/api")>();
  return { ...actual, api: apiMock };
});

vi.mock("@delegora/core/hooks", () => ({
  useWorkspaceId: () => "ws-1",
}));

vi.mock("@delegora/core/paths", async (importOriginal) => {
  const actual = await importOriginal<typeof import("@delegora/core/paths")>();
  return {
    ...actual,
    useWorkspacePaths: () => actual.paths.workspace("acme"),
  };
});

vi.mock("@delegora/core/issue-statuses/hooks", () => ({
  useIssueStatuses: () => ({ statuses: [] }),
}));

vi.mock("@delegora/core/workspace/hooks", () => ({
  useActorName: () => ({
    getActorName: (_t: string, id: string) => `Actor-${id}`,
    getActorInitials: (_t: string, _id: string) => "A",
    getActorAvatarUrl: () => null,
  }),
}));

function makeAdapter(overrides: Partial<NavigationAdapter> = {}): NavigationAdapter {
  return {
    push: vi.fn(),
    replace: vi.fn(),
    back: vi.fn(),
    forward: vi.fn(),
    prefetch: vi.fn(),
    pathname: "/acme/workflow",
    searchParams: new URLSearchParams(),
    hash: "",
    getShareableUrl: (p) => p,
    ...overrides,
  };
}

/** The card for a workflow, found by its name. */
function cardFor(name: string): HTMLElement {
  return screen.getByText(name).closest('[role="button"]') as HTMLElement;
}

describe("WorkflowManagePage", () => {
  let queryClient: QueryClient;

  beforeEach(() => {
    apiMock.listIssueWorkflows.mockResolvedValue({ workflows: testWorkflows });
    apiMock.listIssueWorkflowUsage.mockResolvedValue({ usage: testUsage, total: testUsage.length });
    apiMock.createIssueWorkflow.mockReset();
    apiMock.deleteIssueWorkflow.mockReset();
    queryClient = new QueryClient({
      defaultOptions: { queries: { retry: false, gcTime: 0 } },
    });
  });

  afterEach(() => {
    cleanup();
    queryClient.clear();
    vi.clearAllMocks();
  });

  const renderComponent = () =>
    renderWithI18n(
      <QueryClientProvider client={queryClient}>
        <NavigationProvider value={makeAdapter()}>
          <WorkflowManagePage />
        </NavigationProvider>
      </QueryClientProvider>,
    );

  it("renders the workflows from the server with step counts and assignments", async () => {
    renderComponent();

    expect(await screen.findByText("Default Workflow")).toBeTruthy();
    expect(screen.getByText("Custom QA Workflow")).toBeTruthy();
    expect(screen.getByText("Default")).toBeTruthy();
    expect(screen.getByText("4 steps")).toBeTruthy();
    expect(screen.getByText("3 steps")).toBeTruthy();
    expect(screen.getByText("Actor-sq-1")).toBeTruthy();
  });

  it("filters workflows by search query", async () => {
    renderComponent();
    await screen.findByText("Default Workflow");

    fireEvent.change(screen.getByPlaceholderText("Search workflows..."), {
      target: { value: "QA" },
    });

    expect(screen.queryByText("Default Workflow")).toBeNull();
    expect(screen.getByText("Custom QA Workflow")).toBeTruthy();
  });

  it("filters workflows by category tab using the server usage", async () => {
    renderComponent();
    await screen.findByText("Default Workflow");

    fireEvent.click(screen.getByRole("button", { name: "Squads" }));

    expect(screen.getByText("Default Workflow")).toBeTruthy();
    expect(screen.queryByText("Custom QA Workflow")).toBeNull();
  });

  it("opens the detail drawer when a workflow card is clicked", async () => {
    renderComponent();
    fireEvent.click(await screen.findByText("Custom QA Workflow"));

    expect(screen.getByText("Workflow details")).toBeTruthy();
    expect(screen.getByText("Open designer")).toBeTruthy();
  });

  it("explains that the default workflow cannot be deleted and sends no delete", async () => {
    renderComponent();
    await screen.findByText("Default Workflow");

    fireEvent.click(within(cardFor("Default Workflow")).getByLabelText("Actions"));
    fireEvent.click(screen.getByText("Delete"));

    expect(screen.getByText("Cannot delete workflow")).toBeTruthy();
    expect(screen.getByText(/The workspace default workflow cannot be deleted/i)).toBeTruthy();
    expect(apiMock.deleteIssueWorkflow).not.toHaveBeenCalled();
  });

  it("duplicates a workflow through the create endpoint with its steps", async () => {
    apiMock.createIssueWorkflow.mockResolvedValue({
      ...testWorkflows[1],
      id: "wf-copy",
      name: "Custom QA Workflow (Copy)",
      steps: testWorkflows[1]!.steps,
    });
    renderComponent();
    await screen.findByText("Custom QA Workflow");

    fireEvent.click(within(cardFor("Custom QA Workflow")).getByLabelText("Actions"));
    fireEvent.click(screen.getByText("Duplicate"));

    expect(await screen.findByText("Custom QA Workflow (Copy)")).toBeTruthy();
    expect(apiMock.createIssueWorkflow).toHaveBeenCalledWith(
      expect.objectContaining({
        name: "Custom QA Workflow (Copy)",
        description: "For QA testing squads",
        steps: [
          expect.objectContaining({ status_key: "todo", transitions: [] }),
          expect.objectContaining({ status_key: "done" }),
          expect.objectContaining({ status_key: "cancelled" }),
        ],
      }),
    );
  });

  it("opens the designer read-only for a template_ref workflow and hides duplicate and delete", async () => {
    const templateWf: IssueWorkflow = {
      id: "wf-template",
      workspace_id: "ws-1",
      name: "Trade · a1b2c3",
      template_ref: "kv_trade@a1b2c3",
      steps: [
        { status_key: "todo", handler: { type: "none" }, instructions: "", transitions: [] },
        { status_key: "done", handler: { type: "none" }, instructions: "", transitions: [] },
      ],
      created_at: "2026-10-03T00:00:00Z",
      updated_at: "2026-10-17T00:00:00Z",
    } as unknown as IssueWorkflow;

    apiMock.listIssueWorkflows.mockResolvedValue({ workflows: [...testWorkflows, templateWf] });
    renderComponent();
    await screen.findByText("Trade · a1b2c3");

    // Shows chip
    expect(screen.getByText(/do kit việt quản lý|managed by kit việt/i)).toBeInTheDocument();

    // The menu offers only the read-only designer; no Edit, Duplicate, or Delete
    const card = cardFor("Trade · a1b2c3");
    fireEvent.click(within(card).getByLabelText("Actions"));
    expect(screen.getByText("Open designer")).toBeInTheDocument();
    expect(screen.queryByText("Edit")).toBeNull();
    expect(screen.queryByText("Duplicate")).toBeNull();
    expect(screen.queryByText("Delete")).toBeNull();
  });

  it("links the detail drawer to the designer for a template_ref workflow", async () => {
    const templateWf = {
      id: "wf-template",
      workspace_id: "ws-1",
      name: "Trade · a1b2c3",
      template_ref: "kv_trade@a1b2c3",
      steps: [
        { status_key: "todo", handler: { type: "none" }, instructions: "", transitions: [] },
        { status_key: "done", handler: { type: "none" }, instructions: "", transitions: [] },
      ],
      created_at: "2026-10-03T00:00:00Z",
      updated_at: "2026-10-17T00:00:00Z",
    } as unknown as IssueWorkflow;

    apiMock.listIssueWorkflows.mockResolvedValue({ workflows: [...testWorkflows, templateWf] });
    renderComponent();
    fireEvent.click(await screen.findByText("Trade · a1b2c3"));

    expect(screen.getByText("Workflow details")).toBeInTheDocument();
    expect(screen.getByText("Open designer").closest("a")?.getAttribute("href")).toMatch(
      /\/workflow\/wf-template$/,
    );
  });

  it("deletes only after the user confirms", async () => {
    apiMock.deleteIssueWorkflow.mockResolvedValue(undefined);
    renderComponent();
    await screen.findByText("Custom QA Workflow");

    fireEvent.click(within(cardFor("Custom QA Workflow")).getByLabelText("Actions"));
    fireEvent.click(screen.getByText("Delete"));

    expect(apiMock.deleteIssueWorkflow).not.toHaveBeenCalled();
    const dialog = screen.getByRole("dialog");
    fireEvent.click(within(dialog).getByRole("button", { name: "Delete" }));

    await waitFor(() => expect(apiMock.deleteIssueWorkflow).toHaveBeenCalledWith("wf-custom"));
    await waitFor(() => expect(screen.queryByText("Custom QA Workflow")).toBeNull());
  });

  it("shows the reasons the server refuses a delete with", async () => {
    const { ApiError } = await import("@delegora/core/api");
    apiMock.deleteIssueWorkflow.mockRejectedValue(
      new ApiError("conflict", 409, "Conflict", {
        error: "2 squad(s) still use this workflow",
        code: "workflow_is_squad_active",
        reasons: [
          { code: "workflow_is_squad_active", count: 2, ids: ["sq-1", "sq-2"], message: "2 squad(s) still use this workflow" },
        ],
      }),
    );
    renderComponent();
    await screen.findByText("Custom QA Workflow");

    fireEvent.click(within(cardFor("Custom QA Workflow")).getByLabelText("Actions"));
    fireEvent.click(screen.getByText("Delete"));
    fireEvent.click(within(screen.getByRole("dialog")).getByRole("button", { name: "Delete" }));

    expect(await screen.findByText("Cannot delete workflow")).toBeTruthy();
    expect(screen.getByText(/This workflow is currently used by 2 squad/)).toBeTruthy();
  });

  it("shows loading skeletons while workflows are fetching", () => {
    apiMock.listIssueWorkflows.mockReturnValue(new Promise(() => {}));
    apiMock.listIssueWorkflowUsage.mockReturnValue(new Promise(() => {}));

    const { container } = renderComponent();

    expect(container.querySelector('[aria-busy="true"]')).not.toBeNull();
    expect(container.querySelectorAll('[data-slot="skeleton"]').length).toBeGreaterThan(0);
    expect(screen.queryByText("No workflows yet")).toBeNull();
  });

  it("renders a dedicated empty state with a create link when the workspace has no workflows", async () => {
    apiMock.listIssueWorkflows.mockResolvedValue({ workflows: [] });
    apiMock.listIssueWorkflowUsage.mockResolvedValue({ usage: [], total: 0 });

    renderComponent();

    expect(await screen.findByText("No workflows yet")).toBeTruthy();
    expect(screen.queryByPlaceholderText("Search workflows...")).toBeNull();
    const createLink = screen.getByText("New workflow").closest("a");
    expect(createLink?.getAttribute("href")).toBe("/acme/workflow/new");
  });

  it("shows a no-matches state with a clear action when search or filters hide all workflows", async () => {
    renderComponent();
    await screen.findByText("Default Workflow");

    const searchInput = screen.getByPlaceholderText("Search workflows...");
    fireEvent.change(searchInput, { target: { value: "does-not-exist" } });

    expect(screen.getByText("No workflows match")).toBeTruthy();
    const emptyState = screen.getByText("No workflows match").closest('[data-slot="empty"]') as HTMLElement;
    fireEvent.click(within(emptyState).getByRole("button", { name: "Clear search" }));

    expect(screen.getByText("Default Workflow")).toBeTruthy();
    expect(screen.getByText("Custom QA Workflow")).toBeTruthy();
  });

  it("resets both filter and search from the no-matches state", async () => {
    renderComponent();
    await screen.findByText("Default Workflow");

    fireEvent.click(screen.getByRole("button", { name: "Agents" }));
    expect(screen.getByText("Default Workflow")).toBeTruthy();
    expect(screen.queryByText("Custom QA Workflow")).toBeNull();

    fireEvent.change(screen.getByPlaceholderText("Search workflows..."), {
      target: { value: "QA" },
    });

    expect(screen.getByText("No workflows match")).toBeTruthy();
    fireEvent.click(screen.getByRole("button", { name: "Clear filters and search" }));

    expect(screen.getByText("Default Workflow")).toBeTruthy();
    expect(screen.getByText("Custom QA Workflow")).toBeTruthy();
  });

  it("shows owner metadata when present and marks the open workflow card selected", async () => {
    renderComponent();
    await screen.findByText("Custom QA Workflow");

    const customCard = cardFor("Custom QA Workflow");
    const defaultCard = cardFor("Default Workflow");

    expect(within(customCard).getByText("Actor-user-1")).toBeTruthy();
    expect(defaultCard.getAttribute("aria-pressed")).toBe("false");
    expect(customCard.getAttribute("aria-pressed")).toBe("false");

    fireEvent.click(screen.getByText("Custom QA Workflow"));

    expect(customCard.getAttribute("aria-pressed")).toBe("true");
    expect(defaultCard.getAttribute("aria-pressed")).toBe("false");
  });
});
