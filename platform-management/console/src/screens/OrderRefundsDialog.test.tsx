// @vitest-environment jsdom
import { describe, it, expect, vi, beforeEach, afterEach } from "vitest";
import { render, screen, fireEvent, waitFor, within } from "@testing-library/react";
import { OrderRefundsDialog } from "./OrderRefundsDialog";
import { PlatformApiError } from "../api/client";
import { setLanguage } from "../i18n";
import type { Order, Refund } from "../api/schemas";

const mockUseOrderRefunds = vi.fn();
const mockRecord = vi.fn();
const mockComplete = vi.fn();
const mockCancel = vi.fn();

vi.mock("../api/hooks", () => ({
  useOrderRefunds: (orderId: string | null) => mockUseOrderRefunds(orderId),
  useRecordOrderRefund: () => ({ mutateAsync: mockRecord, isPending: false }),
  useCompleteRefund: () => ({ mutateAsync: mockComplete, isPending: false }),
  useCancelRefund: () => ({ mutateAsync: mockCancel, isPending: false }),
}));

const order: Order = {
  id: "ord-1",
  workspace_id: "ws-1",
  workspace_name: "Example Workspace",
  kind: "subscribe",
  plan_key: "pro",
  interval: "month",
  seats: 3,
  amount: 600000,
  vat_amount: 60000,
  currency: "vnd",
  status: "paid",
  invoice_state: null,
  transfer_code: "MUL12345678",
  expires_at: "2026-11-20T10:00:00Z",
  created_at: "2026-11-13T10:00:00Z",
  paid_at: "2026-11-14T12:00:00Z",
  buyer: { name: "", tax_code: "", address: "", invoice_email: "" },
};

function refund(overrides: Partial<Refund> = {}): Refund {
  return {
    id: "ref-1",
    kind: "order_refund",
    order_id: "ord-1",
    notice_id: null,
    amount: 660000,
    currency: "vnd",
    status: "recorded",
    reason: "Customer asked for the money back",
    external_ref: "",
    recorded_at: "2026-11-15T09:00:00Z",
    completed_at: null,
    canceled_at: null,
    revoke_entitlement: false,
    entitlement_revoked: false,
    ...overrides,
  };
}

function listOf(refunds: Refund[]) {
  mockUseOrderRefunds.mockReturnValue({
    data: refunds,
    isLoading: false,
    isError: false,
    error: null,
    refetch: vi.fn(),
  });
}

async function outcomeBanner(): Promise<HTMLElement> {
  const title = await screen.findByText("The refund is completed.");
  return title.closest<HTMLElement>('[role="status"]')!;
}

function open(role: string | undefined, o: Order = order) {
  return render(<OrderRefundsDialog order={o} role={role} onClose={vi.fn()} />);
}

describe("OrderRefundsDialog", () => {
  beforeEach(() => {
    vi.clearAllMocks();
    listOf([]);
  });
  afterEach(() => setLanguage("en"));

  describe("who sees it", () => {
    it.each(["billing", "system_admin"])("shows the refunds to %s", (role) => {
      open(role);

      expect(screen.getByRole("dialog")).toBeInTheDocument();
      expect(screen.getByRole("button", { name: "Record a refund" })).toBeInTheDocument();
    });

    it.each(["admin", "support", undefined])("renders nothing and reads nothing for %s", (role) => {
      open(role);

      expect(screen.queryByRole("dialog")).not.toBeInTheDocument();
      expect(mockUseOrderRefunds).not.toHaveBeenCalled();
    });

    it("renders nothing while no order is chosen", () => {
      render(<OrderRefundsDialog order={null} role="billing" onClose={vi.fn()} />);

      expect(screen.queryByRole("dialog")).not.toBeInTheDocument();
    });
  });

  describe("the list", () => {
    it("shows amount, status, reference and time of each refund, and what is left", () => {
      listOf([
        refund({ id: "a", amount: 100000, status: "completed", external_ref: "FT-1", completed_at: "2026-11-16T09:00:00Z" }),
        refund({ id: "b", amount: 50000, status: "recorded" }),
        refund({ id: "c", amount: 70000, status: "canceled", canceled_at: "2026-11-17T09:00:00Z" }),
      ]);
      open("billing");

      const dialog = screen.getByRole("dialog");
      expect(within(dialog).getByText("FT-1")).toBeInTheDocument();
      expect(within(dialog).getByText("Completed")).toBeInTheDocument();
      expect(within(dialog).getByText("Recorded")).toBeInTheDocument();
      expect(within(dialog).getByText("Canceled")).toBeInTheDocument();
      // 660,000 total, 100,000 + 50,000 count; the canceled 70,000 does not.
      expect(within(dialog).getByText("510,000 VND")).toBeInTheDocument();
    });

    it("says so when the order has no refund", () => {
      open("billing");

      expect(screen.getByText("No refunds recorded for this order.")).toBeInTheDocument();
    });

    it("offers no new record for a refunded order or when nothing is left", () => {
      open("billing", { ...order, status: "refunded" });
      expect(screen.queryByRole("button", { name: "Record a refund" })).not.toBeInTheDocument();
    });

    it("offers no new record when the live refunds already add up to the order", () => {
      listOf([refund({ status: "recorded", amount: 660000 })]);
      open("billing");

      expect(screen.queryByRole("button", { name: "Record a refund" })).not.toBeInTheDocument();
    });
  });

  describe("recording", () => {
    function openRecordForm(refunds: Refund[] = []) {
      listOf(refunds);
      open("billing");
      fireEvent.click(screen.getByRole("button", { name: "Record a refund" }));
      return screen.getByRole("dialog");
    }

    it("blocks an amount above what is left and sends nothing", () => {
      const dialog = openRecordForm([refund({ id: "a", amount: 100000, status: "completed", external_ref: "FT-1" })]);
      const submit = within(dialog).getByRole("button", { name: "Record" });

      fireEvent.change(within(dialog).getByLabelText(/Refund amount/), { target: { value: "560001" } });
      fireEvent.change(within(dialog).getByLabelText(/Reason/), { target: { value: "Wrong plan bought" } });

      expect(within(dialog).getByText(/more than the 560,000 VND/)).toBeInTheDocument();
      expect(submit).toBeDisabledControl();
      fireEvent.click(submit);
      expect(mockRecord).not.toHaveBeenCalled();

      fireEvent.change(within(dialog).getByLabelText(/Refund amount/), { target: { value: "560000" } });
      expect(submit).not.toBeDisabledControl();
    });

    it("needs a reason and an amount above zero", () => {
      const dialog = openRecordForm();
      const submit = within(dialog).getByRole("button", { name: "Record" });

      fireEvent.change(within(dialog).getByLabelText(/Refund amount/), { target: { value: "0" } });
      fireEvent.change(within(dialog).getByLabelText(/Reason/), { target: { value: "Wrong plan bought" } });
      expect(submit).toBeDisabledControl();

      fireEvent.change(within(dialog).getByLabelText(/Refund amount/), { target: { value: "1000.5" } });
      expect(submit).toBeDisabledControl();

      fireEvent.change(within(dialog).getByLabelText(/Refund amount/), { target: { value: "1000" } });
      expect(submit).not.toBeDisabledControl();
      fireEvent.change(within(dialog).getByLabelText(/Reason/), { target: { value: "   " } });
      expect(submit).toBeDisabledControl();
    });

    it("sends the amount in minor units with the reason, then returns to the list", async () => {
      mockRecord.mockResolvedValue(refund());
      const dialog = openRecordForm();

      fireEvent.change(within(dialog).getByLabelText(/Refund amount/), { target: { value: "300000" } });
      fireEvent.change(within(dialog).getByLabelText(/Reason/), { target: { value: " Wrong plan bought " } });
      fireEvent.click(within(dialog).getByRole("button", { name: "Record" }));

      await waitFor(() =>
        expect(mockRecord).toHaveBeenCalledWith({ orderId: "ord-1", amount: 300000, reason: "Wrong plan bought" }),
      );
      expect(await screen.findByRole("button", { name: "Record a refund" })).toBeInTheDocument();
    });

    it("shows a server refusal by its code", async () => {
      mockRecord.mockRejectedValue(new PlatformApiError(409, "order_not_paid", "only a paid order can be refunded"));
      const dialog = openRecordForm();
      fireEvent.change(within(dialog).getByLabelText(/Refund amount/), { target: { value: "1000" } });
      fireEvent.change(within(dialog).getByLabelText(/Reason/), { target: { value: "Wrong plan bought" } });
      fireEvent.click(within(dialog).getByRole("button", { name: "Record" }));

      expect(await within(dialog).findByRole("alert")).toHaveTextContent("Only a paid order can be refunded.");
    });
  });

  describe("completing", () => {
    function openCompleteForm(refunds: Refund[]) {
      listOf(refunds);
      open("billing");
      fireEvent.click(screen.getByRole("button", { name: /^(Complete|Hoàn tất)$/ }));
      return screen.getByRole("dialog");
    }

    it("needs the bank transfer reference", () => {
      const dialog = openCompleteForm([refund()]);
      const submit = within(dialog).getByRole("button", { name: "Complete refund" });

      expect(submit).toBeDisabledControl();
      fireEvent.click(submit);
      expect(mockComplete).not.toHaveBeenCalled();

      fireEvent.change(within(dialog).getByLabelText(/Bank transfer reference/), { target: { value: "   " } });
      expect(submit).toBeDisabledControl();
      fireEvent.change(within(dialog).getByLabelText(/Bank transfer reference/), { target: { value: "FT-9" } });
      expect(submit).not.toBeDisabledControl();
    });

    it("starts from the reference stored when the refund was recorded", () => {
      const dialog = openCompleteForm([refund({ external_ref: "FT-STORED" })]);

      expect(within(dialog).getByLabelText(/Bank transfer reference/)).toHaveValue("FT-STORED");
      expect(within(dialog).getByRole("button", { name: "Complete refund" })).not.toBeDisabledControl();
    });

    it("revokes the plan by default and says what that does", async () => {
      mockComplete.mockResolvedValue({
        refund: refund({ status: "completed" }),
        order_refunded: true,
        entitlement_revoked: true,
        revocation_skipped: null,
      });
      const dialog = openCompleteForm([refund()]);

      expect(within(dialog).getByRole("switch", { name: "Revoke the plan" })).toBeChecked();
      expect(within(dialog).getByTestId("revoke-consequence")).toHaveTextContent(
        "The plan goes back to free right away if this is the order of the current period.",
      );

      fireEvent.change(within(dialog).getByLabelText(/Bank transfer reference/), { target: { value: "FT-9" } });
      fireEvent.click(within(dialog).getByRole("button", { name: "Complete refund" }));

      await waitFor(() =>
        expect(mockComplete).toHaveBeenCalledWith({ refundId: "ref-1", externalRef: "FT-9", revokeEntitlement: true }),
      );
      const outcome = await outcomeBanner();
      expect(outcome).toHaveTextContent("The refund is completed.");
      expect(outcome).toHaveTextContent("The workspace went back to the free plan.");
      expect(outcome).toHaveTextContent("The order is now fully refunded.");
    });

    it("turning the plan revocation off changes the message and asks why the plan is kept", async () => {
      mockComplete.mockResolvedValue({
        refund: refund({ status: "completed" }),
        order_refunded: true,
        entitlement_revoked: false,
        revocation_skipped: "revoke_disabled_by_staff",
      });
      const dialog = openCompleteForm([refund()]);
      fireEvent.change(within(dialog).getByLabelText(/Bank transfer reference/), { target: { value: "FT-9" } });

      fireEvent.click(within(dialog).getByRole("switch", { name: "Revoke the plan" }));

      expect(within(dialog).getByTestId("revoke-consequence")).toHaveTextContent("The plan stays as it is.");
      const submit = within(dialog).getByRole("button", { name: "Complete refund" });
      expect(submit).toBeDisabledControl();

      fireEvent.change(within(dialog).getByLabelText(/Reason to keep the plan/), { target: { value: "Customer keeps using it" } });
      expect(submit).not.toBeDisabledControl();
      fireEvent.click(submit);

      await waitFor(() =>
        expect(mockComplete).toHaveBeenCalledWith({
          refundId: "ref-1",
          externalRef: "FT-9",
          revokeEntitlement: false,
          revokeReason: "Customer keeps using it",
        }),
      );
      const outcome = await outcomeBanner();
      expect(outcome).toHaveTextContent("The plan stays as it is, as you chose.");
      expect(outcome).not.toHaveTextContent("went back to the free plan");
    });

    it("turning it back on drops the keep reason from the request", async () => {
      mockComplete.mockResolvedValue({ refund: refund({ status: "completed" }), order_refunded: true, entitlement_revoked: true, revocation_skipped: null });
      const dialog = openCompleteForm([refund()]);
      fireEvent.change(within(dialog).getByLabelText(/Bank transfer reference/), { target: { value: "FT-9" } });
      fireEvent.click(within(dialog).getByRole("switch", { name: "Revoke the plan" }));
      fireEvent.change(within(dialog).getByLabelText(/Reason to keep the plan/), { target: { value: "Customer keeps using it" } });
      fireEvent.click(within(dialog).getByRole("switch", { name: "Revoke the plan" }));
      fireEvent.click(within(dialog).getByRole("button", { name: "Complete refund" }));

      await waitFor(() => expect(mockComplete).toHaveBeenCalledTimes(1));
      expect(mockComplete.mock.calls[0]![0]).toEqual({ refundId: "ref-1", externalRef: "FT-9", revokeEntitlement: true });
    });

    it("a refund that leaves the order partly refunded has no revoke choice and keeps the plan", async () => {
      mockComplete.mockResolvedValue({ refund: refund({ status: "completed" }), order_refunded: false, entitlement_revoked: false, revocation_skipped: null });
      const dialog = openCompleteForm([refund({ amount: 100000 })]);

      expect(within(dialog).queryByRole("switch")).not.toBeInTheDocument();
      expect(within(dialog).getByTestId("revoke-consequence")).toHaveTextContent("so the plan stays as it is");
      fireEvent.change(within(dialog).getByLabelText(/Bank transfer reference/), { target: { value: "FT-9" } });
      fireEvent.click(within(dialog).getByRole("button", { name: "Complete refund" }));

      await waitFor(() => expect(mockComplete).toHaveBeenCalledWith({ refundId: "ref-1", externalRef: "FT-9" }));
    });

    it("counts only completed refunds when it decides whether the order is fully refunded", () => {
      const dialog = openCompleteForm([
        refund({ id: "done", amount: 600000, status: "completed", external_ref: "FT-1", completed_at: "2026-11-16T09:00:00Z" }),
        refund({ id: "open", amount: 60000, status: "recorded" }),
      ]);

      // 600,000 completed + 60,000 now = the 660,000 total.
      expect(within(dialog).getByRole("switch", { name: "Revoke the plan" })).toBeInTheDocument();
    });

    it("says why the plan was not revoked when the server skips it", async () => {
      mockComplete.mockResolvedValue({
        refund: refund({ status: "completed" }),
        order_refunded: true,
        entitlement_revoked: false,
        revocation_skipped: "revoke_requires_current_period",
      });
      const dialog = openCompleteForm([refund()]);
      fireEvent.change(within(dialog).getByLabelText(/Bank transfer reference/), { target: { value: "FT-9" } });
      fireEvent.click(within(dialog).getByRole("button", { name: "Complete refund" }));

      const outcome = await outcomeBanner();
      expect(outcome).toHaveTextContent("this is not the order of the current period");
      expect(outcome).not.toHaveTextContent("went back to the free plan");
    });

    it("shows a server refusal by its code and stays on the form", async () => {
      mockComplete.mockRejectedValue(new PlatformApiError(409, "refund_not_recorded", "no longer recorded"));
      const dialog = openCompleteForm([refund()]);
      fireEvent.change(within(dialog).getByLabelText(/Bank transfer reference/), { target: { value: "FT-9" } });
      fireEvent.click(within(dialog).getByRole("button", { name: "Complete refund" }));

      expect(await within(dialog).findByRole("alert")).toHaveTextContent("already completed or canceled");
      expect(within(dialog).getByRole("button", { name: "Complete refund" })).toBeInTheDocument();
    });

    it("says the consequence in Vietnamese", () => {
      setLanguage("vi");
      const dialog = openCompleteForm([refund()]);

      expect(within(dialog).getByTestId("revoke-consequence")).toHaveTextContent(
        "Gói sẽ về miễn phí ngay nếu đơn là đơn của kỳ hiện tại.",
      );
      fireEvent.click(within(dialog).getByRole("switch", { name: "Thu hồi gói" }));
      expect(within(dialog).getByTestId("revoke-consequence")).toHaveTextContent("Gói không đổi.");
    });
  });

  describe("canceling a record", () => {
    it("asks first, then cancels only the chosen record", async () => {
      mockCancel.mockResolvedValue(refund({ status: "canceled" }));
      listOf([refund({ amount: 100000 })]);
      open("billing");

      fireEvent.click(screen.getByRole("button", { name: /^Cancel record/ }));
      expect(mockCancel).not.toHaveBeenCalled();
      const dialog = screen.getByRole("dialog");
      fireEvent.click(within(dialog).getByRole("button", { name: "Cancel record" }));

      await waitFor(() => expect(mockCancel).toHaveBeenCalledWith({ refundId: "ref-1" }));
      expect(await screen.findByRole("button", { name: "Record a refund" })).toBeInTheDocument();
    });

    it("offers complete and cancel only on a refund that is still recorded", () => {
      listOf([
        refund({ id: "a", status: "completed", external_ref: "FT-1" }),
        refund({ id: "b", status: "canceled" }),
      ]);
      open("billing");

      expect(screen.queryByRole("button", { name: /^Complete/ })).not.toBeInTheDocument();
      expect(screen.queryByRole("button", { name: /^Cancel record/ })).not.toBeInTheDocument();
    });
  });

  it("shows a failed load with a retry instead of an empty list", () => {
    const refetch = vi.fn();
    mockUseOrderRefunds.mockReturnValue({
      data: undefined,
      isLoading: false,
      isError: true,
      error: new PlatformApiError(500, null, "boom"),
      refetch,
    });
    open("billing");

    expect(screen.getByText("Failed to load refunds")).toBeInTheDocument();
    expect(screen.queryByText("No refunds recorded for this order.")).not.toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: "Try again" }));
    expect(refetch).toHaveBeenCalledTimes(1);
  });
});
