import { act, fireEvent, screen, waitFor, within } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { toast } from "sonner";
import { api } from "@delegora/core/api";
import type { Intent } from "@delegora/core/durable/intents";
import { renderWithI18n } from "../../test/i18n";
import { IntentBatchCard } from "./intent-batch-card";

vi.mock("@delegora/core/hooks", () => ({ useWorkspaceId: () => "ws-1" }));
vi.mock("@delegora/core/api", async (importOriginal) => ({
  ...(await importOriginal<typeof import("@delegora/core/api")>()),
  api: { request: vi.fn() },
}));
vi.mock("sonner", () => ({ toast: { success: vi.fn(), error: vi.fn() } }));

function intent(id: string, target: string): Intent {
  return {
    id,
    created_at: "2026-11-25T08:00:00Z",
    expires_at: "2026-11-28T08:00:00Z",
    agent_id: "a-1",
    issue_id: null,
    source: "connected_app",
    target,
    effect_class: "send",
    state: "pending",
    call: null,
    call_sha256: "h",
    preview: { kind: "generic", title: target, body_markdown: "", fields: [], recipients: [], amount_micros: null },
    rationale: "",
    decision_note: "",
    batch_key: "a-1|gmail|send|2026-11-25",
  };
}

const request = vi.mocked(api.request);

function headersOfCall(n: number): Record<string, string> | undefined {
  const init = request.mock.calls[n]?.[1] as { headers?: Record<string, string> } | undefined;
  return init?.headers;
}

function renderBatch(intents: Intent[]) {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } });
  return renderWithI18n(
    <QueryClientProvider client={qc}>
      <IntentBatchCard intents={intents} />
    </QueryClientProvider>,
  );
}

beforeEach(() => vi.clearAllMocks());
afterEach(() => {
  request.mockReset();
  vi.useRealTimers();
});

describe("IntentBatchCard", () => {
  it("shows each email's recipients and full content in its own row", () => {
    const first = intent("i-1", "gmail:first");
    first.preview = { ...first.preview, kind: "email", recipients: ["first@example.com"], body_markdown: "First line\n  Second line", fields: [{ label: "Subject", before: "Old", after: "New" }] };
    const second = intent("i-2", "gmail:second");
    second.preview = { ...second.preview, kind: "email", recipients: ["second@example.com"], body_markdown: "Another email body" };
    renderBatch([first, second]);

    const rows = screen.getAllByRole("listitem");
    expect(within(rows[0]!).getByText("first@example.com")).toBeInTheDocument();
    expect(within(rows[0]!).getByText("First line\n  Second line", { normalizer: (text) => text })).toHaveClass("whitespace-pre-wrap");
    expect(within(rows[0]!).getByText("Old")).toBeInTheDocument();
    expect(within(rows[0]!).getByText("New")).toBeInTheDocument();
    expect(within(rows[1]!).getByText("second@example.com")).toBeInTheDocument();
    expect(within(rows[1]!).getByText("Another email body")).toBeInTheDocument();
  });

  it("titles the batch with its count and lists each action", () => {
    renderBatch([intent("i-1", "gmail:first"), intent("i-2", "gmail:second")]);

    expect(screen.getByText("2 actions of the same kind")).toBeInTheDocument();
    expect(screen.getByText("gmail:first")).toBeInTheDocument();
    expect(screen.getByText("gmail:second")).toBeInTheDocument();
  });

  it("approves every action in one request and reports the count", async () => {
    request.mockResolvedValueOnce({
      results: [
        { id: "i-1", state: "executed", error: "", status: 200 },
        { id: "i-2", state: "executed", error: "", status: 200 },
      ],
    });
    renderBatch([intent("i-1", "gmail:first"), intent("i-2", "gmail:second")]);

    fireEvent.click(screen.getByRole("button", { name: "Approve all" }));

    await waitFor(() => expect(toast.success).toHaveBeenCalledWith("2 actions approved."));
    expect(request).toHaveBeenCalledWith("/api/intents/approve-batch", expect.objectContaining({ method: "POST" }));
    expect(JSON.parse(String((request.mock.calls[0]![1] as RequestInit).body))).toEqual({ ids: ["i-1", "i-2"] });
  });

  it("reports a partial approval with what did not go through", async () => {
    request.mockResolvedValueOnce({
      results: [
        { id: "i-1", state: "executed", error: "", status: 200 },
        { id: "i-2", state: "", error: "already decided", status: 409 },
      ],
    });
    renderBatch([intent("i-1", "gmail:first"), intent("i-2", "gmail:second")]);

    fireEvent.click(screen.getByRole("button", { name: "Approve all" }));

    await waitFor(() => expect(toast.success).toHaveBeenCalledWith("1 approved, 1 could not be approved."));
  });

  it("counts failed states, conflicts, and missing results as failures", async () => {
    request.mockResolvedValueOnce({
      results: [
        { id: "i-1", state: "executed", error: "", status: 200 },
        { id: "i-2", state: "failed", error: "provider failed", status: 200 },
        { id: "i-3", state: "", error: "already decided", status: 409 },
      ],
    });
    renderBatch([intent("i-1", "first"), intent("i-2", "second"), intent("i-3", "third"), intent("i-4", "fourth")]);

    fireEvent.click(screen.getByRole("button", { name: "Approve all" }));

    await waitFor(() => expect(toast.success).toHaveBeenCalledWith("1 approved, 3 could not be approved."));
  });

  it("reports an error, not a success, when no action was approved", async () => {
    request.mockResolvedValueOnce({ results: [{ id: "i-1", state: "", error: "already decided", status: 409 }] });
    renderBatch([intent("i-1", "first")]);

    fireEvent.click(screen.getByRole("button", { name: "Approve all" }));

    await waitFor(() => expect(toast.error).toHaveBeenCalledWith("Could not approve these actions."));
    expect(toast.success).not.toHaveBeenCalled();
  });

  it("counts an approved declared intent as successful", async () => {
    request.mockResolvedValueOnce({ results: [{ id: "i-1", state: "approved", error: "", status: 200 }] });
    renderBatch([intent("i-1", "declared")]);

    fireEvent.click(screen.getByRole("button", { name: "Approve all" }));

    await waitFor(() => expect(toast.success).toHaveBeenCalledWith("1 actions approved."));
  });

  it("still reports the outcome after the card unmounts before the request settles", async () => {
    let finish!: (value: unknown) => void;
    request.mockImplementationOnce(() => new Promise((resolve) => (finish = resolve)));
    const { unmount } = renderBatch([intent("i-1", "gmail:first"), intent("i-2", "gmail:second")]);

    fireEvent.click(screen.getByRole("button", { name: "Approve all" }));
    await waitFor(() => expect(request).toHaveBeenCalled());
    unmount();
    await act(async () =>
      finish({ results: [{ id: "i-1", state: "executed", error: "", status: 200 }, { id: "i-2", state: "executed", error: "", status: 200 }] }),
    );

    await waitFor(() => expect(toast.success).toHaveBeenCalledWith("2 actions approved."));
  });

  it("sends X-Attention-Opened-At with elapsed seconds on approve all", async () => {
    vi.useFakeTimers({ toFake: ["Date"] });
    vi.setSystemTime(1_700_000_000_000);
    request.mockResolvedValueOnce({
      results: [
        { id: "i-1", state: "executed", error: "", status: 200 },
        { id: "i-2", state: "executed", error: "", status: 200 },
      ],
    });
    renderBatch([intent("i-1", "gmail:first"), intent("i-2", "gmail:second")]);

    vi.setSystemTime(1_700_000_019_900);
    fireEvent.click(screen.getByRole("button", { name: "Approve all" }));

    await waitFor(() => expect(request).toHaveBeenCalledTimes(1));
    expect(request).toHaveBeenCalledWith("/api/intents/approve-batch", expect.objectContaining({ method: "POST" }));
    expect(headersOfCall(0)).toEqual({ "X-Attention-Opened-At": "19" });
  });

  it("sends X-Attention-Opened-At with elapsed seconds when approving a single row", async () => {
    vi.useFakeTimers({ toFake: ["Date"] });
    vi.setSystemTime(1_700_000_000_000);
    request.mockResolvedValueOnce({ ...intent("i-1", "gmail:first"), state: "executed" });
    renderBatch([intent("i-1", "gmail:first"), intent("i-2", "gmail:second")]);

    vi.setSystemTime(1_700_000_012_400);
    const rows = screen.getAllByRole("listitem");
    fireEvent.click(within(rows[0]!).getByRole("button", { name: "Approve" }));

    await waitFor(() => expect(request).toHaveBeenCalledTimes(1));
    expect(request).toHaveBeenCalledWith("/api/intents/i-1/approve", expect.objectContaining({ method: "POST" }));
    expect(headersOfCall(0)).toEqual({ "X-Attention-Opened-At": "12" });
  });
});
