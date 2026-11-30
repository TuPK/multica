// @vitest-environment jsdom
import { cleanup, screen, waitFor, within } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import userEvent from "@testing-library/user-event";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { api } from "@delegora/core/api";
import { renderWithI18n } from "../test/i18n";
import { SeatOfferList } from "./seat-offer-list";

const flags = vi.hoisted(() => ({ open: true }));

vi.mock("@delegora/core/config", async (importOriginal) => ({
  ...(await importOriginal<typeof import("@delegora/core/config")>()),
  useFeatureEnabled: (key: string, fallback: boolean) => (key === "durable_open" ? flags.open : fallback),
}));
vi.mock("@delegora/core/api", async (importOriginal) => ({
  ...(await importOriginal<typeof import("@delegora/core/api")>()),
  api: { request: vi.fn(), listSquads: vi.fn(), listRuntimes: vi.fn() },
}));

const request = vi.mocked(api.request);
const listSquads = vi.mocked(api.listSquads);
const listRuntimes = vi.mocked(api.listRuntimes);

const openOffer = {
  id: "o-1",
  workspace_id: "ws-1",
  name: "Chăm sóc khách hàng",
  role: "Trả lời ticket",
  work_class: "area:support",
  squad_id: "sq-1",
  runtime_id: null,
  outcome_criteria: "",
  proposed_budget: null,
  proposed_envelope: null,
  rationale: "Cần thêm người",
  status: "open",
  created_by: "u-1",
  created_at: "2026-11-20T08:00:00Z",
};

const closedOffer = { ...openOffer, id: "o-2", name: "Đã đóng", status: "closed" };

function renderList(canManage: boolean) {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } });
  renderWithI18n(
    <QueryClientProvider client={qc}>
      <SeatOfferList wsId="ws-1" canManage={canManage} />
    </QueryClientProvider>,
    { locale: "en" },
  );
}

beforeEach(() => {
  flags.open = true;
  listSquads.mockResolvedValue([{ id: "sq-1", name: "Support squad" }] as never);
  listRuntimes.mockResolvedValue([]);
});

afterEach(() => {
  cleanup();
  request.mockReset();
  listSquads.mockReset();
  listRuntimes.mockReset();
});

describe("SeatOfferList", () => {
  it("lists offers with their status and applies only to open ones", async () => {
    request.mockResolvedValueOnce({ offers: [openOffer, closedOffer] });
    renderList(false);

    expect(await screen.findByText("Chăm sóc khách hàng")).toBeTruthy();
    expect(screen.getByText("Đã đóng")).toBeTruthy();
    expect(screen.getByText("Open")).toBeTruthy();
    expect(screen.getByText("Closed")).toBeTruthy();

    const applyButtons = screen.getAllByRole("button", { name: "Apply" });
    expect(applyButtons).toHaveLength(1);
    expect(request).toHaveBeenCalledWith("/api/hub/seat-offers");
  });

  it("shows the post button only to owners and admins", async () => {
    request.mockResolvedValue({ offers: [] });
    renderList(false);
    await screen.findByText("No seats have been posted yet.");
    expect(screen.queryByRole("button", { name: "Post a seat" })).toBeNull();
    cleanup();

    renderList(true);
    expect(await screen.findByRole("button", { name: "Post a seat" })).toBeTruthy();
  });

  it("drops a malformed offer item and keeps the rest", async () => {
    request.mockResolvedValueOnce({ offers: [openOffer, { name: "no id" }, "garbage"] });
    renderList(false);

    expect(await screen.findByText("Chăm sóc khách hàng")).toBeTruthy();
    expect(screen.getAllByRole("listitem")).toHaveLength(1);
  });

  it("shows the empty state for a body that is not a seat offer list", async () => {
    request.mockResolvedValueOnce("<html>oops</html>");
    renderList(false);
    expect(await screen.findByText("No seats have been posted yet.")).toBeTruthy();
  });

  it("shows an error with retry when the list cannot load", async () => {
    request.mockRejectedValueOnce(new Error("network down"));
    renderList(false);

    const alert = await screen.findByRole("alert");
    expect(within(alert).getByText("Could not load seats.")).toBeTruthy();
    request.mockResolvedValueOnce({ offers: [openOffer] });
    const user = userEvent.setup();
    await user.click(within(alert).getByRole("button", { name: "Retry" }));
    await waitFor(() => expect(screen.getByText("Chăm sóc khách hàng")).toBeTruthy());
  });

  it("offers Hire on open offers only to owners and admins", async () => {
    request.mockResolvedValue({ offers: [openOffer, closedOffer] });
    renderList(false);
    await screen.findByText("Chăm sóc khách hàng");
    expect(screen.queryByRole("button", { name: "Hire" })).toBeNull();
    cleanup();

    renderList(true);
    await screen.findByText("Chăm sóc khách hàng");
    expect(screen.getAllByRole("button", { name: "Hire" })).toHaveLength(1);
    expect(screen.getAllByRole("button", { name: "Apply" })).toHaveLength(1);
  });

  it("renders nothing while the durable open flag is off", () => {
    flags.open = false;
    renderList(true);
    expect(screen.queryByText("Open seats")).toBeNull();
    expect(request).not.toHaveBeenCalled();
  });
});
