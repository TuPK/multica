// @vitest-environment jsdom
import { describe, it, expect, vi, beforeEach, afterEach } from "vitest";
import { render, screen, fireEvent, waitFor, within } from "@testing-library/react";
import { PaymentNotices } from "./PaymentNotices";
import { PlatformApiError } from "../api/client";
import { setLanguage } from "../i18n";

const mockUsePaymentNotices = vi.fn();
const mockUsePaymentNotice = vi.fn();
const mockResolveMutateAsync = vi.fn();
const mockDismissMutateAsync = vi.fn();
const mockRecordNoticeRefund = vi.fn();
const mockCompleteRefund = vi.fn();
const mockCancelRefund = vi.fn();
let mockMeRole = "billing";

vi.mock("../api/hooks", () => ({
  usePaymentNotices: () => mockUsePaymentNotices(),
  usePaymentNotice: (id: string | null) => mockUsePaymentNotice(id),
  useResolvePaymentNotice: () => ({ mutateAsync: mockResolveMutateAsync, isPending: false }),
  useDismissPaymentNotice: () => ({ mutateAsync: mockDismissMutateAsync, isPending: false }),
  useRecordNoticeRefund: () => ({ mutateAsync: mockRecordNoticeRefund, isPending: false }),
  useCompleteRefund: () => ({ mutateAsync: mockCompleteRefund, isPending: false }),
  useCancelRefund: () => ({ mutateAsync: mockCancelRefund, isPending: false }),
  useMe: () => ({
    data: { user_id: "u-staff", email: "staff@example.com", role: mockMeRole },
  }),
}));

const NOTICE_ID = "11111111-1111-4111-8111-111111111111";
const ORDER_ID = "22222222-2222-4222-8222-222222222222";

const mockNotice = {
  id: NOTICE_ID,
  provider: "sepay",
  provider_event_id: "evt-123",
  state: "needs_review" as const,
  transfer_code: "MUL12345678",
  amount: 660000,
  currency: "vnd",
  review_reason: "ambiguous_code",
  order_id: "",
  received_at: "2026-11-17T10:00:00Z",
  decided_at: null,
};

const mockCandidate = {
  order_id: ORDER_ID,
  workspace_id: "33333333-3333-4333-8333-333333333333",
  state: "pending",
  transfer_code: "MUL12345678",
  amount: 600000,
  vat_amount: 60000,
  currency: "vnd",
  created_at: "2026-11-13T10:00:00Z",
  match: "code",
};

const mockDetail = { ...mockNotice, candidates: [mockCandidate] };

function detailResult(data: unknown) {
  return { data, isLoading: false, isError: false, error: null, refetch: vi.fn() };
}

describe("PaymentNotices screen", () => {
  beforeEach(() => {
    vi.clearAllMocks();
    mockMeRole = "billing";
    mockUsePaymentNotices.mockReturnValue({
      data: [mockNotice],
      isLoading: false,
      isError: false,
      refetch: vi.fn(),
    });
    mockUsePaymentNotice.mockImplementation((id: string | null) =>
      id === NOTICE_ID ? detailResult(mockDetail) : detailResult(undefined),
    );
  });

  it("lists notices that need review with transfer code, amount and a readable reason", () => {
    render(<PaymentNotices userRole="billing" />);

    expect(screen.getByRole("heading", { name: "Payment notices" })).toBeInTheDocument();
    expect(screen.getByText("MUL12345678")).toBeInTheDocument();
    expect(screen.getByText(/660,000/)).toBeInTheDocument();
    expect(screen.getByText("Ambiguous transfer code")).toBeInTheDocument();
    expect(screen.getByText("No notice selected")).toBeInTheDocument();
  });

  describe("review reason labels", () => {
    const reasons = [
      { reason: "underpaid", en: "Underpaid", vi: "Thiếu tiền" },
      { reason: "overpaid", en: "Overpaid", vi: "Thừa tiền" },
      { reason: "duplicate_payment", en: "Duplicate payment", vi: "Thanh toán trùng" },
      { reason: "late_payment", en: "Late payment", vi: "Thanh toán trễ hạn" },
      { reason: "amount_mismatch", en: "Amount mismatch", vi: "Số tiền không khớp" },
    ];

    function listReasons() {
      mockUsePaymentNotices.mockReturnValue({
        data: reasons.map(({ reason }, i) => ({
          ...mockNotice,
          id: `44444444-4444-4444-8444-44444444444${i}`,
          review_reason: reason,
        })),
        isLoading: false,
        isError: false,
        refetch: vi.fn(),
      });
    }

    afterEach(() => setLanguage("en"));

    it("names every reason in English", () => {
      listReasons();
      render(<PaymentNotices userRole="billing" />);
      for (const { reason, en } of reasons) {
        expect(screen.getByText(en), reason).toBeInTheDocument();
      }
    });

    it("names every reason in Vietnamese", () => {
      setLanguage("vi");
      listReasons();
      render(<PaymentNotices userRole="billing" />);
      for (const { reason, vi: label } of reasons) {
        expect(screen.getByText(label), reason).toBeInTheDocument();
      }
    });
  });

  it("shows the loading state while the queue loads", () => {
    mockUsePaymentNotices.mockReturnValue({ data: undefined, isLoading: true, isError: false, refetch: vi.fn() });
    render(<PaymentNotices userRole="billing" />);

    expect(screen.getByText("Loading payment notices...")).toBeInTheDocument();
  });

  it("shows an error state and retries when the queue fails", () => {
    const refetch = vi.fn();
    mockUsePaymentNotices.mockReturnValue({
      data: undefined,
      isLoading: false,
      isError: true,
      error: new PlatformApiError(500, null, "boom"),
      refetch,
    });
    render(<PaymentNotices userRole="billing" />);

    expect(screen.getByText("Failed to load payment notices")).toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: "Try again" }));
    expect(refetch).toHaveBeenCalledTimes(1);
  });

  it("shows an empty state with refresh action when no notice needs review", () => {
    const refetch = vi.fn();
    mockUsePaymentNotices.mockReturnValue({ data: [], isLoading: false, isError: false, refetch });
    render(<PaymentNotices userRole="billing" />);

    expect(screen.getByText("No payment notices need review")).toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: "Refresh" }));
    expect(refetch).toHaveBeenCalledTimes(1);
  });

  it("opens the detail of one notice with its event id and candidate orders", () => {
    render(<PaymentNotices userRole="billing" />);

    fireEvent.click(screen.getAllByText("MUL12345678")[0]!.closest("tr")!);

    expect(mockUsePaymentNotice).toHaveBeenLastCalledWith(NOTICE_ID);
    expect(screen.getByText("evt-123")).toBeInTheDocument();
    expect(screen.getByText("33333333-3333-4333-8333-333333333333")).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Match" })).toBeInTheDocument();
    expect(screen.getAllByRole("button", { name: "Dismiss" }).length).toBeGreaterThan(0);
  });

  it("says when no order matches the notice", () => {
    mockUsePaymentNotice.mockImplementation(() => detailResult({ ...mockDetail, candidates: [] }));
    render(<PaymentNotices userRole="billing" />);

    fireEvent.click(screen.getAllByText("MUL12345678")[0]!.closest("tr")!);

    expect(screen.getByText("No matching orders")).toBeInTheDocument();
  });

  it("asks for a reason before a manual match and sends the order id with it", async () => {
    mockResolveMutateAsync.mockResolvedValue(mockNotice);
    render(<PaymentNotices userRole="billing" />);
    fireEvent.click(screen.getAllByText("MUL12345678")[0]!.closest("tr")!);
    fireEvent.click(screen.getByRole("button", { name: "Match" }));

    const confirm = screen.getByRole("button", { name: "Match payment" });
    expect(confirm).toBeDisabledControl();

    fireEvent.change(within(screen.getByRole("dialog")).getByLabelText(/Reason/), { target: { value: "Customer sent the wrong code" } });
    expect(confirm).not.toBeDisabledControl();
    fireEvent.click(confirm);

    await waitFor(() =>
      expect(mockResolveMutateAsync).toHaveBeenCalledWith({
        noticeId: NOTICE_ID,
        orderId: ORDER_ID,
        reason: "Customer sent the wrong code",
      }),
    );
  });

  it("asks for a reason before dismissing and sends it with the notice id", async () => {
    mockDismissMutateAsync.mockResolvedValue({ ...mockNotice, state: "dismissed" });
    render(<PaymentNotices userRole="billing" />);
    fireEvent.click(screen.getAllByText("MUL12345678")[0]!.closest("tr")!);
    fireEvent.click(screen.getAllByRole("button", { name: "Dismiss" }).at(-1)!);

    const confirm = screen.getByRole("button", { name: "Dismiss notice" });
    expect(confirm).toBeDisabledControl();

    fireEvent.change(within(screen.getByRole("dialog")).getByLabelText(/Reason/), { target: { value: "Test transfer from the bank" } });
    fireEvent.click(confirm);

    await waitFor(() =>
      expect(mockDismissMutateAsync).toHaveBeenCalledWith({
        noticeId: NOTICE_ID,
        reason: "Test transfer from the bank",
      }),
    );
  });

  it("shows a closed notice conflict in the dialog instead of a generic failure", async () => {
    mockResolveMutateAsync.mockRejectedValue(
      new PlatformApiError(409, "payment_notice_closed", "the payment notice is no longer waiting for review"),
    );
    render(<PaymentNotices userRole="billing" />);
    fireEvent.click(screen.getAllByText("MUL12345678")[0]!.closest("tr")!);
    fireEvent.click(screen.getByRole("button", { name: "Match" }));
    fireEvent.change(within(screen.getByRole("dialog")).getByLabelText(/Reason/), { target: { value: "Matched by hand" } });
    fireEvent.click(screen.getByRole("button", { name: "Match payment" }));

    const dialog = screen.getByRole("dialog");
    expect(await within(dialog).findByRole("alert")).toHaveTextContent("no longer waiting for review");
  });

  it("hides the queue and its actions from support", () => {
    mockMeRole = "support";
    render(<PaymentNotices />);

    expect(screen.queryByRole("heading", { name: "Payment notices" })).not.toBeInTheDocument();
    expect(screen.getByRole("region", { name: "Not found" })).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Match" })).not.toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Dismiss" })).not.toBeInTheDocument();
  });
});

function openNotice(overrides: Record<string, unknown>, role = "billing") {
  const detail = { ...mockDetail, ...overrides };
  mockUsePaymentNotices.mockReturnValue({
    data: [{ ...mockNotice, ...overrides }],
    isLoading: false,
    isError: false,
    refetch: vi.fn(),
  });
  mockUsePaymentNotice.mockImplementation((id: string | null) =>
    id === NOTICE_ID ? detailResult(detail) : detailResult(undefined),
  );
  render(<PaymentNotices userRole={role as "billing"} />);
  fireEvent.click(screen.getAllByText("MUL12345678")[0]!.closest("tr")!);
}

describe("PaymentNotices match button", () => {
  beforeEach(() => {
    vi.clearAllMocks();
    mockMeRole = "billing";
  });
  afterEach(() => setLanguage("en"));

  // Resolve refuses an expired, a paid, and a canceled or refunded order with 409.
  it.each(["late_payment", "duplicate_payment", "order_not_pending"])(
    "turns Match off for %s and says why in words",
    (reason) => {
      openNotice({ review_reason: reason });

      const match = screen.getByRole("button", { name: "Match" });
      expect(match).toBeDisabledControl();
      const note = document.getElementById(match.getAttribute("aria-describedby") ?? "");
      expect(note).not.toBeNull();
      expect(note!.textContent).toMatch(/cannot be matched/);
    },
  );

  it.each([
    "unknown_code",
    "ambiguous_code",
    "underpaid",
    "overpaid",
    "amount_mismatch",
    "currency_mismatch",
    "unparsable",
    "apply_failed",
  ])("keeps Match on for %s", (reason) => {
    openNotice({ review_reason: reason });

    expect(screen.getByRole("button", { name: "Match" })).not.toBeDisabledControl();
    expect(screen.queryByText(/cannot be matched/)).not.toBeInTheDocument();
  });

  it("does not open the match dialog from a disabled button", () => {
    openNotice({ review_reason: "late_payment" });

    fireEvent.click(screen.getByRole("button", { name: "Match" }));

    expect(screen.queryByRole("dialog")).not.toBeInTheDocument();
  });

  it("gives the reason for the off button in Vietnamese", () => {
    setLanguage("vi");
    openNotice({ review_reason: "duplicate_payment" });

    expect(screen.getByText(/Đơn đã được thanh toán nên không ghép thêm được/)).toBeInTheDocument();
  });
});

describe("PaymentNotices refund of a notice", () => {
  beforeEach(() => {
    vi.clearAllMocks();
    mockMeRole = "billing";
  });
  afterEach(() => setLanguage("en"));

  it.each(["late_payment", "duplicate_payment", "unknown_code"])("offers the refund for %s", (reason) => {
    openNotice({ review_reason: reason });

    expect(screen.getByRole("button", { name: "Refund notice" })).toBeInTheDocument();
  });

  it.each([
    "ambiguous_code",
    "underpaid",
    "overpaid",
    "amount_mismatch",
    "currency_mismatch",
    "order_not_pending",
    "unparsable",
    "apply_failed",
  ])("does not offer the refund for %s", (reason) => {
    openNotice({ review_reason: reason });

    expect(screen.queryByRole("button", { name: "Refund notice" })).not.toBeInTheDocument();
  });

  it("does not offer the refund once the notice is no longer waiting for review", () => {
    openNotice({ review_reason: "late_payment", state: "dismissed" });

    expect(screen.queryByRole("button", { name: "Refund notice" })).not.toBeInTheDocument();
  });

  it("names the button in Vietnamese", () => {
    setLanguage("vi");
    openNotice({ review_reason: "late_payment" });

    expect(screen.getByRole("button", { name: "Hoàn tiền thông báo" })).toBeInTheDocument();
  });

  function openRefundForm() {
    openNotice({ review_reason: "late_payment" });
    fireEvent.click(screen.getByRole("button", { name: "Refund notice" }));
    return screen.getByRole("dialog");
  }

  it("blocks an amount above the transfer, an empty reason and an empty reference", () => {
    const dialog = openRefundForm();
    const submit = within(dialog).getByRole("button", { name: "Complete refund" });
    const amount = within(dialog).getByLabelText(/Refund amount/);
    const reason = within(dialog).getByLabelText(/Reason/);
    const reference = within(dialog).getByLabelText(/Bank transfer reference/);

    expect(submit).toBeDisabledControl();

    fireEvent.change(amount, { target: { value: "660001" } });
    fireEvent.change(reason, { target: { value: "Paid after the order expired" } });
    fireEvent.change(reference, { target: { value: "FT-REFUND-1" } });
    expect(within(dialog).getByText(/more than the .*660,000/)).toBeInTheDocument();
    expect(submit).toBeDisabledControl();

    fireEvent.change(amount, { target: { value: "660000" } });
    expect(submit).not.toBeDisabledControl();

    fireEvent.change(reference, { target: { value: "  " } });
    expect(submit).toBeDisabledControl();
    fireEvent.change(reference, { target: { value: "FT-REFUND-1" } });
    fireEvent.change(reason, { target: { value: "" } });
    expect(submit).toBeDisabledControl();
    expect(mockRecordNoticeRefund).not.toHaveBeenCalled();
  });

  it("records the refund with its reference, then completes it, and leaves the notice alone", async () => {
    const refund = { id: "r-1", amount: 660000, currency: "vnd", external_ref: "FT-REFUND-1" };
    mockRecordNoticeRefund.mockResolvedValue(refund);
    mockCompleteRefund.mockResolvedValue({ refund: { ...refund, status: "completed" } });
    const dialog = openRefundForm();

    fireEvent.change(within(dialog).getByLabelText(/Refund amount/), { target: { value: "660000" } });
    fireEvent.change(within(dialog).getByLabelText(/Reason/), { target: { value: "Paid after the order expired" } });
    fireEvent.change(within(dialog).getByLabelText(/Bank transfer reference/), { target: { value: "FT-REFUND-1" } });
    fireEvent.click(within(dialog).getByRole("button", { name: "Complete refund" }));

    await waitFor(() =>
      expect(mockRecordNoticeRefund).toHaveBeenCalledWith({
        noticeId: NOTICE_ID,
        amount: 660000,
        reason: "Paid after the order expired",
        externalRef: "FT-REFUND-1",
      }),
    );
    await waitFor(() => expect(mockCompleteRefund).toHaveBeenCalledWith({ refundId: "r-1", externalRef: "FT-REFUND-1" }));
    expect(await screen.findByText(/Refunded 660,000 VND for the transfer MUL12345678/)).toBeInTheDocument();
    // Nothing here closes or resolves the notice: it stays in the queue as the server left it.
    expect(mockResolveMutateAsync).not.toHaveBeenCalled();
    expect(mockDismissMutateAsync).not.toHaveBeenCalled();
    expect(screen.getAllByText("MUL12345678").length).toBeGreaterThan(0);
  });

  it("shows the server refusal by its code and records nothing more", async () => {
    mockRecordNoticeRefund.mockRejectedValue(
      new PlatformApiError(409, "refund_exceeds_notice_amount", "the refunds of the notice would pass the amount of its transfer"),
    );
    const dialog = openRefundForm();
    fireEvent.change(within(dialog).getByLabelText(/Refund amount/), { target: { value: "1000" } });
    fireEvent.change(within(dialog).getByLabelText(/Reason/), { target: { value: "Paid after the order expired" } });
    fireEvent.change(within(dialog).getByLabelText(/Bank transfer reference/), { target: { value: "FT-REFUND-1" } });
    fireEvent.click(within(dialog).getByRole("button", { name: "Complete refund" }));

    expect(await within(dialog).findByRole("alert")).toHaveTextContent("would pass the amount of its transfer");
    expect(mockCompleteRefund).not.toHaveBeenCalled();
  });

  it("keeps a recorded refund on screen when completing it fails, and cancels it on request", async () => {
    mockRecordNoticeRefund.mockResolvedValue({ id: "r-2", amount: 1000, currency: "vnd", external_ref: "FT-REFUND-2" });
    mockCompleteRefund.mockRejectedValue(new PlatformApiError(500, null, "boom"));
    mockCancelRefund.mockResolvedValue({ id: "r-2" });
    const dialog = openRefundForm();
    fireEvent.change(within(dialog).getByLabelText(/Refund amount/), { target: { value: "1000" } });
    fireEvent.change(within(dialog).getByLabelText(/Reason/), { target: { value: "Paid after the order expired" } });
    fireEvent.change(within(dialog).getByLabelText(/Bank transfer reference/), { target: { value: "FT-REFUND-2" } });
    fireEvent.click(within(dialog).getByRole("button", { name: "Complete refund" }));

    expect(await within(dialog).findByText(/is recorded but not completed/)).toBeInTheDocument();
    expect(within(dialog).getByRole("alert")).toHaveTextContent("boom");

    fireEvent.click(within(dialog).getByRole("button", { name: "Cancel record" }));
    await waitFor(() => expect(mockCancelRefund).toHaveBeenCalledWith({ refundId: "r-2" }));
    await waitFor(() => expect(screen.queryByRole("dialog")).not.toBeInTheDocument());
  });
});
