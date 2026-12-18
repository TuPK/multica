import { fireEvent, screen, waitFor } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { api } from "@delegora/core/api";
import type { Proposal } from "@delegora/core/company";
import { useDecisionPopupStore } from "@delegora/core/durable/intents";
import { renderWithI18n } from "../../test/i18n";
import { PendingDecisionsDialog } from "./pending-intents";

const { flag, admin } = vi.hoisted(() => ({ flag: { on: false }, admin: { on: false } }));
vi.mock("@delegora/core/hooks", () => ({ useWorkspaceId: () => "ws-1" }));
vi.mock("@delegora/core/config", async (importOriginal) => ({
  ...(await importOriginal<typeof import("@delegora/core/config")>()),
  useFeatureEnabled: () => flag.on,
}));
vi.mock("../../company/lib/use-company-admin", () => ({ useCompanyAdmin: () => admin.on }));
vi.mock("@delegora/core/api", async (importOriginal) => ({
  ...(await importOriginal<typeof import("@delegora/core/api")>()),
  api: { request: vi.fn(), listProposals: vi.fn(), listSquads: vi.fn() },
}));

const request = vi.mocked(api.request);
const listProposals = vi.mocked(api.listProposals);

const proposal = (id: string): Proposal => ({
  id,
  workspace_id: "ws-1",
  squad_id: "sq-1",
  issue_id: "is-1",
  issue_identifier: "MUL-1",
  issue_status: "todo",
  title: `Proposal ${id}`,
  handoff_squad_id: null,
  urgent: false,
  urgent_reason: "",
  state: "pending",
  kind: "decision",
  payload: {},
  created_by_type: "agent",
  created_by_id: "a-1",
  decided_by: null,
  decided_at: null,
  decision_note: "",
  created_at: "2026-11-25T08:00:00Z",
  revision: 1,
  expires_at: null,
  snoozed_until: null,
  related: [],
  cited_issue_ids: [],
  handoff: null,
});

const pendingRow = (id: string, batchKey = "") => ({
  id,
  created_at: "2026-11-25T08:00:00Z",
  expires_at: "2026-11-28T08:00:00Z",
  agent_id: "a-1",
  issue_id: null,
  source: "connected_app",
  target: `gmail:${id}`,
  effect_class: "send",
  state: "pending",
  call: null,
  call_sha256: "h",
  preview: { kind: "generic", title: `Preview ${id}`, body_markdown: "", fields: [], recipients: [], amount_micros: null },
  rationale: "",
  decision_note: "",
  batch_key: batchKey,
});

function renderPopup() {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } });
  return renderWithI18n(
    <QueryClientProvider client={qc}>
      <PendingDecisionsDialog />
    </QueryClientProvider>,
  );
}

beforeEach(() => {
  flag.on = false;
  admin.on = false;
  request.mockReset();
  listProposals.mockReset();
  listProposals.mockResolvedValue([]);
  useDecisionPopupStore.setState({ dismissedIds: [] });
});
afterEach(() => request.mockReset());

describe("PendingDecisionsDialog", () => {
  it("shows nothing and asks for nothing while durable effects is off", async () => {
    const { container } = renderPopup();
    await waitFor(() => expect(container).toBeEmptyDOMElement());
    expect(request).not.toHaveBeenCalled();
  });

  it("opens over any page for a proposal the boss has to decide, with its decision controls", async () => {
    admin.on = true;
    listProposals.mockResolvedValueOnce([proposal("p-1")]);
    renderPopup();

    expect(await screen.findByRole("dialog")).toBeInTheDocument();
    expect(screen.getByText("Proposal p-1")).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Approve" })).toBeInTheDocument();
    expect(listProposals).toHaveBeenCalledWith({ state: "pending" });
  });

  it("does not ask a member who cannot decide proposals for them", async () => {
    const { container } = renderPopup();
    await waitFor(() => expect(container).toBeEmptyDOMElement());
    expect(listProposals).not.toHaveBeenCalled();
  });

  it("opens a popup listing the pending decisions, batches and single cards alike", async () => {
    flag.on = true;
    request.mockResolvedValueOnce({
      intents: [pendingRow("i-1", "k"), pendingRow("i-2", "k"), pendingRow("i-3")],
    });
    renderPopup();

    expect(await screen.findByRole("dialog")).toBeInTheDocument();
    expect(screen.getByRole("heading", { name: "Waiting for approval" })).toBeInTheDocument();
    expect(screen.getByText("2 actions of the same kind")).toBeInTheDocument();
    expect(screen.getByText("Preview i-3")).toBeInTheDocument();
    expect(request).toHaveBeenCalledWith("/api/intents?state=pending");
  });

  it("closes with X and stays closed until a new decision arrives", async () => {
    flag.on = true;
    request.mockResolvedValueOnce({ intents: [pendingRow("i-1"), pendingRow("i-2")] });
    renderPopup();

    await screen.findByRole("dialog");
    fireEvent.click(screen.getByRole("button", { name: "Close" }));

    await waitFor(() => expect(screen.queryByRole("dialog")).not.toBeInTheDocument());
    expect(useDecisionPopupStore.getState().dismissedIds).toEqual(["i-1", "i-2"]);
  });

  it("shows nothing when there is no pending decision", async () => {
    flag.on = true;
    request.mockResolvedValueOnce({ intents: [] });
    const { container } = renderPopup();
    await waitFor(() => expect(request).toHaveBeenCalled());
    expect(container).toBeEmptyDOMElement();
  });
});
