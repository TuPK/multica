import { fireEvent, screen, waitFor } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { api } from "@delegora/core/api";
import type { Proposal } from "@delegora/core/company";
import { renderWithI18n } from "../../test/i18n";
import { PendingDecisionsButton } from "./pending-decisions-button";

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

const pendingRow = (id: string) => ({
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
  batch_key: "",
});

function renderButton() {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } });
  return renderWithI18n(
    <QueryClientProvider client={qc}>
      <PendingDecisionsButton />
    </QueryClientProvider>,
  );
}

beforeEach(() => {
  flag.on = false;
  admin.on = false;
  request.mockReset();
  listProposals.mockReset();
  listProposals.mockResolvedValue([]);
});
afterEach(() => request.mockReset());

describe("PendingDecisionsButton", () => {
  it("shows nothing while durable effects is off", async () => {
    const { container } = renderButton();
    await waitFor(() => expect(container).toBeEmptyDOMElement());
    expect(request).not.toHaveBeenCalled();
  });

  it("counts a proposal the boss has to decide beside the intents, on any page", async () => {
    admin.on = true;
    listProposals.mockResolvedValueOnce([
      {
        id: "p-1",
        workspace_id: "ws-1",
        squad_id: "sq-1",
        issue_id: "is-1",
        issue_identifier: "MUL-1",
        issue_status: "todo",
        title: "Launch the plan",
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
      } satisfies Proposal,
    ]);
    renderButton();

    fireEvent.click(await screen.findByRole("button", { name: "1 waiting for your approval" }));
    expect(screen.getByRole("menuitem", { name: /Launch the plan/ })).toBeInTheDocument();
  });

  it("shows the count, lists each decision, and opens one decision's details", async () => {
    flag.on = true;
    request.mockResolvedValueOnce({ intents: [pendingRow("i-1"), pendingRow("i-2")] });
    renderButton();

    fireEvent.click(await screen.findByRole("button", { name: "2 waiting for your approval" }));
    expect(screen.getByRole("menuitem", { name: /Preview i-1/ })).toBeInTheDocument();
    expect(screen.getByRole("menuitem", { name: /Preview i-2/ })).toBeInTheDocument();

    fireEvent.click(screen.getByRole("menuitem", { name: /Preview i-2/ }));

    const details = await screen.findByRole("dialog");
    expect(details).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Approve" })).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Reject" })).toBeInTheDocument();
  });

  it("shows nothing when no decision waits", async () => {
    flag.on = true;
    request.mockResolvedValueOnce({ intents: [] });
    const { container } = renderButton();
    await waitFor(() => expect(request).toHaveBeenCalled());
    expect(container).toBeEmptyDOMElement();
  });
});
