// @vitest-environment jsdom
import { cleanup, screen, waitFor } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import userEvent from "@testing-library/user-event";
import { toast } from "sonner";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { api, ApiError } from "@delegora/core/api";
import { renderWithI18n } from "../test/i18n";
import { PostSeatOfferDialog } from "./seat-offer-post-dialog";

vi.mock("@delegora/core/api", async (importOriginal) => ({
  ...(await importOriginal<typeof import("@delegora/core/api")>()),
  api: { request: vi.fn(), listSquads: vi.fn(), listRuntimes: vi.fn() },
}));
vi.mock("sonner", () => ({ toast: { success: vi.fn(), error: vi.fn() } }));

const request = vi.mocked(api.request);
const listSquads = vi.mocked(api.listSquads);
const listRuntimes = vi.mocked(api.listRuntimes);

const postedOffer = {
  id: "o-1",
  workspace_id: "ws-1",
  name: "Chăm sóc khách hàng",
  squad_id: "sq-1",
  runtime_id: null,
  status: "open",
};

function renderDialog(onOpenChange = vi.fn()) {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } });
  renderWithI18n(
    <QueryClientProvider client={qc}>
      <PostSeatOfferDialog open onOpenChange={onOpenChange} wsId="ws-1" />
    </QueryClientProvider>,
    { locale: "en" },
  );
  return { onOpenChange };
}

async function pickSquad(user: ReturnType<typeof userEvent.setup>) {
  await user.click(screen.getByRole("combobox", { name: "Squad" }));
  await user.click(await screen.findByRole("option", { name: "Support squad" }));
}

function bodyOf(n: number): unknown {
  const init = request.mock.calls[n]?.[1] as { body?: string } | undefined;
  return JSON.parse(init?.body ?? "null");
}

beforeEach(() => {
  listSquads.mockResolvedValue([{ id: "sq-1", name: "Support squad" }] as never);
  listRuntimes.mockResolvedValue([]);
});

afterEach(() => {
  cleanup();
  request.mockReset();
  listSquads.mockReset();
  listRuntimes.mockReset();
  vi.mocked(toast.success).mockReset();
  vi.mocked(toast.error).mockReset();
});

describe("PostSeatOfferDialog", () => {
  it("keeps Post disabled until name, squad and rationale are set, then posts with no budget or envelope", async () => {
    request.mockResolvedValueOnce(postedOffer);
    const user = userEvent.setup();
    const { onOpenChange } = renderDialog();

    const submit = screen.getByRole("button", { name: "Post seat" });
    expect((submit as HTMLButtonElement).disabled).toBe(true);

    await user.type(screen.getByRole("textbox", { name: "Seat name" }), "Chăm sóc khách hàng");
    await pickSquad(user);
    expect((submit as HTMLButtonElement).disabled).toBe(true);

    await user.type(screen.getByRole("textbox", { name: "Why hire" }), "Cần thêm người");
    expect((submit as HTMLButtonElement).disabled).toBe(false);

    await user.click(submit);

    await waitFor(() => expect(onOpenChange).toHaveBeenCalledWith(false));
    expect(request).toHaveBeenCalledWith("/api/hub/seat-offers", expect.objectContaining({ method: "POST" }));
    expect(bodyOf(0)).toEqual({
      name: "Chăm sóc khách hàng",
      role: "",
      work_class: "",
      squad_id: "sq-1",
      runtime_id: "",
      outcome_criteria: "",
      rationale: "Cần thêm người",
      proposed_budget: null,
      proposed_envelope: null,
    });
    expect(toast.success).toHaveBeenCalled();
  });

  it("sends the budget in micros with the chosen period", async () => {
    request.mockResolvedValueOnce(postedOffer);
    const user = userEvent.setup();
    renderDialog();

    await user.type(screen.getByRole("textbox", { name: "Seat name" }), "Seat");
    await pickSquad(user);
    await user.type(screen.getByRole("textbox", { name: "Why hire" }), "Why");
    await user.type(screen.getByRole("textbox", { name: "Proposed budget (USD)" }), "5");
    await user.click(screen.getByRole("button", { name: "Post seat" }));

    await waitFor(() => expect(request).toHaveBeenCalledTimes(1));
    expect(bodyOf(0)).toMatchObject({ proposed_budget: { amount_micros: 5_000_000, period: "month" } });
  });

  it("refuses an envelope with only one level set", async () => {
    const user = userEvent.setup();
    renderDialog();

    await user.type(screen.getByRole("textbox", { name: "Seat name" }), "Seat");
    await pickSquad(user);
    await user.type(screen.getByRole("textbox", { name: "Why hire" }), "Why");
    await user.click(screen.getByRole("combobox", { name: "Floor level" }));
    await user.click(await screen.findByRole("option", { name: "Level 1" }));

    expect(screen.getByRole("alert").textContent).toContain("floor and the ceiling");
    expect((screen.getByRole("button", { name: "Post seat" }) as HTMLButtonElement).disabled).toBe(true);
    expect(request).not.toHaveBeenCalled();
  });

  it("keeps what was typed and stays open when the server refuses the budget", async () => {
    request.mockRejectedValueOnce(new ApiError("bad budget", 400, "Bad Request", { code: "seat_offer_budget_invalid" }));
    const user = userEvent.setup();
    const { onOpenChange } = renderDialog();

    await user.type(screen.getByRole("textbox", { name: "Seat name" }), "Seat");
    await pickSquad(user);
    await user.type(screen.getByRole("textbox", { name: "Why hire" }), "Why");
    await user.click(screen.getByRole("button", { name: "Post seat" }));

    expect(await screen.findByText("The proposed budget is not valid.")).toBeTruthy();
    expect(onOpenChange).not.toHaveBeenCalledWith(false);
    expect((screen.getByRole("textbox", { name: "Seat name" }) as HTMLInputElement).value).toBe("Seat");
    expect(toast.error).toHaveBeenCalled();
  });

  it("does not close when the server reads back an empty offer", async () => {
    request.mockResolvedValueOnce({ unexpected: true });
    const user = userEvent.setup();
    const { onOpenChange } = renderDialog();

    await user.type(screen.getByRole("textbox", { name: "Seat name" }), "Seat");
    await pickSquad(user);
    await user.type(screen.getByRole("textbox", { name: "Why hire" }), "Why");
    await user.click(screen.getByRole("button", { name: "Post seat" }));

    await waitFor(() => expect(toast.error).toHaveBeenCalled());
    expect(onOpenChange).not.toHaveBeenCalledWith(false);
  });
});
