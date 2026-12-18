import { fireEvent, screen, within } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { api } from "@delegora/core/api";
import type { Proposal, ProposalState } from "@delegora/core/company";
import { renderWithI18n } from "../../test/i18n";
import { IntentHistoryButton } from "./intent-history-button";

const { flag } = vi.hoisted(() => ({ flag: { on: false } }));
vi.mock("@delegora/core/hooks", () => ({ useWorkspaceId: () => "ws-1" }));
vi.mock("@delegora/core/config", async (importOriginal) => ({
  ...(await importOriginal<typeof import("@delegora/core/config")>()),
  useFeatureEnabled: () => flag.on,
}));
vi.mock("../../company/lib/use-company-admin", () => ({ useCompanyAdmin: () => false }));
vi.mock("@delegora/core/api", async (importOriginal) => ({
  ...(await importOriginal<typeof import("@delegora/core/api")>()),
  api: { request: vi.fn(), listProposals: vi.fn(), listSquads: vi.fn() },
}));

const request = vi.mocked(api.request);
const listProposals = vi.mocked(api.listProposals);

const proposal = (id: string, state: ProposalState): Proposal => ({
  id,
  workspace_id: "ws-1",
  squad_id: "sq-1",
  issue_id: "is-1",
  issue_identifier: "MUL-1",
  issue_status: "done",
  title: `Proposal ${id}`,
  handoff_squad_id: null,
  urgent: false,
  urgent_reason: "",
  state,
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

const row = (id: string, state: string, extra: Record<string, unknown> = {}) => ({
  id,
  created_at: "2026-11-25T08:00:00Z",
  expires_at: "2026-11-28T08:00:00Z",
  agent_id: "a-1",
  issue_id: null,
  source: "connected_app",
  target: `gmail:${id}`,
  effect_class: "send",
  state,
  call: null,
  call_sha256: "h",
  preview: { kind: "generic", title: `Preview ${id}`, body_markdown: "", fields: [], recipients: [], amount_micros: null },
  rationale: "",
  decision_note: "",
  batch_key: "",
  ...extra,
});

function renderHistory() {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } });
  return renderWithI18n(
    <QueryClientProvider client={qc}>
      <IntentHistoryButton />
    </QueryClientProvider>,
  );
}

beforeEach(() => {
  flag.on = false;
  request.mockReset();
  listProposals.mockReset();
  listProposals.mockResolvedValue([]);
});
afterEach(() => request.mockReset());

describe("IntentHistoryButton", () => {
  it("keeps decided proposals in the history while durable effects is off, and asks for no intents", async () => {
    listProposals.mockResolvedValueOnce([proposal("p-1", "approved")]);
    renderHistory();

    fireEvent.click(await screen.findByRole("button", { name: "Action history" }));
    expect(await screen.findByRole("menuitem", { name: /Proposal p-1.*Approved/ })).toBeInTheDocument();
    expect(request).not.toHaveBeenCalled();
  });

  it("lists every intent with its state, and opens a decided one read only", async () => {
    flag.on = true;
    request.mockResolvedValueOnce({
      intents: [
        row("i-1", "approved", { decision_note: "Looks right" }),
        row("i-2", "pending"),
        row("i-3", "failed"),
      ],
    });
    renderHistory();

    fireEvent.click(await screen.findByRole("button", { name: "Action history" }));
    expect(await screen.findByRole("menuitem", { name: /Preview i-1.*Approved/ })).toBeInTheDocument();
    expect(screen.getByRole("menuitem", { name: /Preview i-2.*Waiting for approval/ })).toBeInTheDocument();
    expect(screen.getByRole("menuitem", { name: /Preview i-3.*Failed/ })).toBeInTheDocument();
    expect(request).toHaveBeenCalledWith("/api/intents");

    fireEvent.click(screen.getByRole("menuitem", { name: /Preview i-1/ }));

    const details = await screen.findByRole("dialog");
    expect(within(details).getByRole("heading", { name: "Approved" })).toBeInTheDocument();
    expect(within(details).getByText("Looks right")).toBeInTheDocument();
    expect(within(details).queryByRole("button", { name: "Approve" })).not.toBeInTheDocument();
  });

  it("opens a waiting intent as its decision card, to approve or reject it", async () => {
    flag.on = true;
    request.mockResolvedValueOnce({ intents: [row("i-2", "pending")] });
    renderHistory();

    fireEvent.click(await screen.findByRole("button", { name: "Action history" }));
    fireEvent.click(await screen.findByRole("menuitem", { name: /Preview i-2/ }));

    const details = await screen.findByRole("dialog");
    expect(within(details).getByRole("button", { name: "Approve" })).toBeInTheDocument();
    expect(within(details).getByRole("button", { name: "Reject" })).toBeInTheDocument();
  });

  it("says so when there is no action yet", async () => {
    flag.on = true;
    request.mockResolvedValueOnce({ intents: [] });
    renderHistory();

    fireEvent.click(await screen.findByRole("button", { name: "Action history" }));
    expect(await screen.findByRole("menuitem", { name: "No actions yet" })).toBeInTheDocument();
  });
});
