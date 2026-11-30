// @vitest-environment jsdom
import { cleanup, fireEvent, screen, waitFor } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import userEvent from "@testing-library/user-event";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { api, ApiError } from "@delegora/core/api";
import type { SeatOffer } from "@delegora/core/durable/seat-offers";
import { renderWithI18n } from "../test/i18n";
import { ApplySeatOfferDialog } from "./seat-offer-apply-dialog";

const flags = vi.hoisted(() => ({ open: true }));

vi.mock("@delegora/core/config", async (importOriginal) => ({
  ...(await importOriginal<typeof import("@delegora/core/config")>()),
  useFeatureEnabled: (key: string, fallback: boolean) => (key === "durable_open" ? flags.open : fallback),
}));
vi.mock("@delegora/core/api", async (importOriginal) => ({
  ...(await importOriginal<typeof import("@delegora/core/api")>()),
  api: { request: vi.fn(), listRuntimes: vi.fn() },
}));

const request = vi.mocked(api.request);
const listRuntimes = vi.mocked(api.listRuntimes);

const pinnedOffer: SeatOffer = {
  id: "o-1",
  workspace_id: "ws-1",
  name: "Chăm sóc khách hàng",
  role: "",
  work_class: "",
  squad_id: "sq-1",
  runtime_id: "rt-1",
  outcome_criteria: "",
  proposed_budget: null,
  proposed_envelope: null,
  rationale: "Cần thêm người",
  status: "open",
  created_by: "u-1",
  created_at: "2026-11-20T08:00:00Z",
};

const openRuntimeOffer: SeatOffer = { ...pinnedOffer, runtime_id: null };

const sampleRuntime = {
  id: "rt-2",
  workspace_id: "ws-1",
  daemon_id: "d-1",
  name: "Claude Code (sandbox)",
  custom_name: "Sandbox Runner",
  runtime_mode: "local",
  provider: "claude",
  launch_header: "",
  status: "online",
  device_info: "linux",
  metadata: {},
  owner_id: "u-1",
  visibility: "public",
  last_seen_at: "2026-11-26T00:00:00Z",
  created_at: "2026-11-01T00:00:00Z",
  updated_at: "2026-11-26T00:00:00Z",
};

function renderDialog(offer: SeatOffer, onOpenChange = vi.fn()) {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } });
  renderWithI18n(
    <QueryClientProvider client={qc}>
      <ApplySeatOfferDialog offer={offer} wsId="ws-1" onOpenChange={onOpenChange} />
    </QueryClientProvider>,
    { locale: "en" },
  );
  return { onOpenChange };
}

function bodyOf(n: number): unknown {
  const init = request.mock.calls[n]?.[1] as { body?: string } | undefined;
  return JSON.parse(init?.body ?? "null");
}

beforeEach(() => {
  flags.open = true;
  listRuntimes.mockResolvedValue([sampleRuntime] as never);
  // The live attestation preview asks the verify route; default to "not valid".
  request.mockImplementation(async (path: string) =>
    path.startsWith("/api/attestations/verify") ? { valid: false } : undefined,
  );
});

afterEach(() => {
  cleanup();
  request.mockReset();
  listRuntimes.mockReset();
});

describe("ApplySeatOfferDialog", () => {
  it("applies with the template reference only and shows Unverified from the server result", async () => {
    request.mockImplementation(async (path: string) => {
      if (path.startsWith("/api/attestations/verify")) return { valid: false };
      return { proposal_id: "p-1", offer_id: "o-1", status: "pending", attestation_verified: false };
    });
    const user = userEvent.setup();
    renderDialog(pinnedOffer);

    await user.type(screen.getByRole("textbox", { name: "Hub template" }), "hub:skill-a@1.0.0");
    await user.click(screen.getByRole("button", { name: "Apply" }));

    expect(await screen.findByText("Application sent")).toBeTruthy();
    expect(screen.getByText("Unverified")).toBeTruthy();
    expect(request).toHaveBeenCalledWith("/api/hub/seat-offers/o-1/apply", expect.objectContaining({ method: "POST" }));
    expect(bodyOf(0)).toEqual({ template_ref: "hub:skill-a@1.0.0", runtime_id: "" });
  });

  it("sends a valid attestation and shows Verified only when the server says so", async () => {
    const attestation = { format: "ocf-attestation/1", subject: { template_ref: "hub:skill-a@1.0.0" } };
    request.mockImplementation(async (path: string) => {
      if (path.startsWith("/api/attestations/verify")) return { valid: false };
      return { proposal_id: "p-2", offer_id: "o-1", status: "pending", attestation_verified: true };
    });
    const user = userEvent.setup();
    renderDialog(pinnedOffer);

    await user.type(screen.getByRole("textbox", { name: "Hub template" }), "hub:skill-a@1.0.0");
    fireEvent.change(screen.getByRole("textbox", { name: "Track-record attestation (JSON, optional)" }), {
      target: { value: JSON.stringify(attestation) },
    });
    await user.click(screen.getByRole("button", { name: "Apply" }));

    expect(await screen.findByText("Verified")).toBeTruthy();
    const applyCall = request.mock.calls.find(([path]) => String(path).endsWith("/apply"));
    expect(JSON.parse((applyCall?.[1] as { body: string }).body)).toMatchObject({ attestation });
  });

  it("never shows Verified for a malformed apply reply, and says the result is unconfirmed", async () => {
    request.mockImplementation(async (path: string) => {
      if (path.startsWith("/api/attestations/verify")) return { valid: false };
      return { attestation_verified: true };
    });
    const user = userEvent.setup();
    renderDialog(pinnedOffer);

    await user.type(screen.getByRole("textbox", { name: "Hub template" }), "hub:skill-a@1.0.0");
    await user.click(screen.getByRole("button", { name: "Apply" }));

    expect(
      await screen.findByText(/The application may have gone through, but the reply could not be read/),
    ).toBeTruthy();
    expect(screen.queryByText("Verified")).toBeNull();
    expect(screen.queryByText("Application sent")).toBeNull();
  });

  it("requires a runtime when the offer does not fix one", async () => {
    const user = userEvent.setup();
    renderDialog(openRuntimeOffer);

    await user.type(screen.getByRole("textbox", { name: "Hub template" }), "hub:skill-a@1.0.0");
    const submit = screen.getByRole("button", { name: "Apply" }) as HTMLButtonElement;
    expect(submit.disabled).toBe(true);

    await user.click(screen.getByRole("combobox", { name: "Seat runtime" }));
    await user.click(await screen.findByRole("option", { name: "Sandbox Runner (Claude)" }));
    expect(submit.disabled).toBe(false);

    await user.click(submit);
    await waitFor(() => expect(request).toHaveBeenCalledWith("/api/hub/seat-offers/o-1/apply", expect.anything()));
    expect(bodyOf(request.mock.calls.findIndex(([p]) => String(p).endsWith("/apply")))).toMatchObject({
      runtime_id: "rt-2",
    });
  });

  it("blocks submit for an attestation that is not a JSON object", async () => {
    const user = userEvent.setup();
    renderDialog(pinnedOffer);

    await user.type(screen.getByRole("textbox", { name: "Hub template" }), "hub:skill-a@1.0.0");
    fireEvent.change(screen.getByRole("textbox", { name: "Track-record attestation (JSON, optional)" }), {
      target: { value: "[1, 2]" },
    });

    expect(screen.getByText("The attestation must be a valid JSON object.")).toBeTruthy();
    expect((screen.getByRole("button", { name: "Apply" }) as HTMLButtonElement).disabled).toBe(true);
    expect(request.mock.calls.some(([p]) => String(p).endsWith("/apply"))).toBe(false);
  });

  it("explains that the seat no longer takes applications when the server answers 404", async () => {
    request.mockImplementation(async (path: string) => {
      if (path.startsWith("/api/attestations/verify")) return { valid: false };
      throw new ApiError("not found", 404, "Not Found", { error: "seat offer not found" });
    });
    const user = userEvent.setup();
    renderDialog(pinnedOffer);

    await user.type(screen.getByRole("textbox", { name: "Hub template" }), "hub:skill-a@1.0.0");
    await user.click(screen.getByRole("button", { name: "Apply" }));

    expect(await screen.findByText("This seat no longer takes applications.")).toBeTruthy();
  });
});

describe("ApplySeatOfferDialog in hire mode", () => {
  function renderHire(offer: SeatOffer) {
    const qc = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } });
    renderWithI18n(
      <QueryClientProvider client={qc}>
        <ApplySeatOfferDialog offer={offer} wsId="ws-1" mode="hire" onOpenChange={vi.fn()} />
      </QueryClientProvider>,
      { locale: "en" },
    );
  }

  it("files the hire on the hire route and shows the server's verification result", async () => {
    request.mockImplementation(async (path: string) => {
      if (path.startsWith("/api/attestations/verify")) return { valid: false };
      return { proposal_id: "p-7", offer_id: "o-1", status: "pending", attestation_verified: true };
    });
    const user = userEvent.setup();
    renderHire(pinnedOffer);

    expect(screen.getByText("Hire Chăm sóc khách hàng")).toBeTruthy();
    await user.type(screen.getByRole("textbox", { name: "Hub template" }), "hub:skill-a@1.0.0");
    await user.click(screen.getByRole("button", { name: "Hire" }));

    expect(await screen.findByText("Verified")).toBeTruthy();
    expect(request).toHaveBeenCalledWith("/api/hub/seat-offers/o-1/hire", expect.objectContaining({ method: "POST" }));
    expect(request.mock.calls.some(([p]) => String(p).endsWith("/apply"))).toBe(false);
  });

  it("explains that only owners and admins can hire when the server refuses", async () => {
    request.mockImplementation(async (path: string) => {
      if (path.startsWith("/api/attestations/verify")) return { valid: false };
      throw new ApiError("forbidden", 403, "Forbidden", { error: "forbidden" });
    });
    const user = userEvent.setup();
    renderHire(pinnedOffer);

    await user.type(screen.getByRole("textbox", { name: "Hub template" }), "hub:skill-a@1.0.0");
    await user.click(screen.getByRole("button", { name: "Hire" }));

    expect(await screen.findByText("Only owners and admins can hire.")).toBeTruthy();
  });
});
