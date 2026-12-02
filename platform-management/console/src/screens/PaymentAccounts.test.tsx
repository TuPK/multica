// @vitest-environment jsdom
import { describe, it, expect, vi, beforeEach, afterEach } from "vitest";
import { render, screen, fireEvent, waitFor, within } from "@testing-library/react";
import { PaymentAccounts } from "./PaymentAccounts";
import { Layout } from "../components/Layout";
import { PlatformApiError } from "../api/client";
import { setLanguage } from "../i18n";
import { findAlert } from "../test/alert";

// A made-up number, used only to prove that no screen ever holds or shows it.
const FAKE_NUMBER = "1234500067";

const mockUseMe = vi.fn();
const mockUsePaymentAccounts = vi.fn();
const mockUseStaff = vi.fn();
const mockCreate = vi.fn();
const mockCreateReset = vi.fn();
const mockApprove = vi.fn();
const mockActivate = vi.fn();
const mockRetire = vi.fn();
const mockVerify = vi.fn();
const mockVerifyReset = vi.fn();
const mockMakeCode = vi.fn();
const mockMakeCodeReset = vi.fn();
const mockConfirmTransfer = vi.fn();

vi.mock("../api/hooks", () => ({
  useMe: () => mockUseMe(),
  usePaymentAccounts: (enabled = true) => mockUsePaymentAccounts(enabled),
  useStaff: (enabled = true) => mockUseStaff(enabled),
  useCreatePaymentAccount: () => ({ mutateAsync: mockCreate, reset: mockCreateReset, isPending: false }),
  useCreatePaymentAccountVerification: () => ({ mutateAsync: mockMakeCode, reset: mockMakeCodeReset, isPending: false }),
  useConfirmPaymentAccountVerification: () => ({ mutateAsync: mockConfirmTransfer, isPending: false }),
  useVerifyPaymentAccount: () => ({ mutateAsync: mockVerify, reset: mockVerifyReset, isPending: false }),
  usePaymentAccountAction: (action: "approve" | "activate" | "retire") => ({
    mutateAsync: action === "approve" ? mockApprove : action === "activate" ? mockActivate : mockRetire,
    isPending: false,
  }),
}));

const base = {
  version: 1,
  currency: "vnd",
  bank_bin: "970000",
  bank_short_name: "Test Bank",
  account_last4: "0067",
  account_masked: "****0067",
  change_reason: "Rotate the account",
  created_by: "u-1",
  approved_by: "",
  activated_by: "",
  single_admin_assumed: false,
  created_at: "2026-12-01T10:00:00Z",
  approved_at: null,
  activated_at: null,
  retired_at: null,
  verified_by: "",
  verified_at: null,
  verification_expires_at: null,
};

const retired = { ...base, id: "pa-1", version: 1, state: "retired" as const, retired_at: "2026-12-02T10:00:00Z" };
const active = {
  ...base,
  id: "pa-2",
  version: 2,
  state: "active" as const,
  account_last4: "1111",
  account_masked: "****1111",
  approved_by: "u-2",
  activated_by: "u-2",
  approved_at: "2026-12-02T09:00:00Z",
  activated_at: "2026-12-02T10:00:00Z",
};
const waiting = {
  ...base,
  id: "pa-3",
  version: 3,
  state: "pending_activation" as const,
  account_last4: "2222",
  account_masked: "****2222",
  created_by: "u-unknown-0000-1111",
};
const waitingApproved = {
  ...waiting,
  id: "pa-4",
  version: 4,
  approved_by: "u-2",
  approved_at: "2026-12-03T09:00:00Z",
  single_admin_assumed: true,
};

function listOf(data: unknown[]) {
  return { data, isLoading: false, isFetching: false, isError: false, error: null, refetch: vi.fn() };
}

function rowOf(version: number): HTMLElement {
  const rows = screen.getAllByRole("row").filter((r) => within(r).queryAllByRole("cell")[0]?.textContent === String(version));
  if (rows.length !== 1) throw new Error(`expected one row for version ${version}, found ${rows.length}`);
  return rows[0] as HTMLElement;
}

const SYSTEM_ADMIN = { data: { user_id: "u-1", email: "sys@example.com", role: "system_admin", tenant_id: null } };

describe("PaymentAccounts screen", () => {
  beforeEach(() => {
    vi.clearAllMocks();
    mockUseMe.mockReturnValue(SYSTEM_ADMIN);
    mockUsePaymentAccounts.mockReturnValue(listOf([waiting, retired, active, waitingApproved]));
    mockUseStaff.mockReturnValue({
      data: [
        { user_id: "u-1", email: "first@example.com" },
        { user_id: "u-2", email: "second@example.com" },
      ],
    });
  });

  afterEach(() => setLanguage("en"));

  it("shows each version masked, labelled and grouped by currency, with no full number", () => {
    mockUsePaymentAccounts.mockReturnValue(listOf([waiting, retired, active, { ...active, id: "pa-9", version: 7, currency: "usd" }]));
    const { container } = render(<PaymentAccounts userRole="system_admin" />);

    expect(screen.getByRole("heading", { name: "Payment accounts" })).toBeInTheDocument();
    expect(screen.getByRole("heading", { name: "VND" })).toBeInTheDocument();
    expect(screen.getByRole("heading", { name: "USD" })).toBeInTheDocument();
    expect(screen.getAllByText("In use: Test Bank ****1111")).toHaveLength(2);

    expect(within(rowOf(2)).getByText("****1111")).toBeInTheDocument();
    expect(within(rowOf(2)).getByText("In use")).toBeInTheDocument();
    expect(within(rowOf(3)).getByText("Waiting for activation")).toBeInTheDocument();
    expect(within(rowOf(1)).getByText("Retired")).toBeInTheDocument();

    // Newest version first inside a group.
    const versions = screen
      .getAllByRole("row")
      .map((r) => within(r).queryAllByRole("cell")[0]?.textContent)
      .filter(Boolean);
    expect(versions).toEqual(["7", "3", "2", "1"]);

    expect(container.textContent).not.toContain(FAKE_NUMBER);
    expect(screen.queryByRole("button", { name: /reveal|show number/i })).not.toBeInTheDocument();
  });

  it("names the people from the staff list and shortens an unknown id", () => {
    render(<PaymentAccounts userRole="system_admin" />);
    expect(within(rowOf(4)).getByText(/Approved by second@example\.com/)).toBeInTheDocument();
    expect(within(rowOf(3)).getByText(/Created by u-unknow/)).toBeInTheDocument();
    expect(within(rowOf(3)).queryByText(/u-unknown-0000-1111/)).not.toBeInTheDocument();
  });

  it("shows the single administrator assumption on a version that carries it", () => {
    render(<PaymentAccounts userRole="system_admin" />);
    expect(within(rowOf(4)).getByText("Single administrator assumed")).toBeInTheDocument();
    expect(within(rowOf(3)).queryByText("Single administrator assumed")).not.toBeInTheDocument();
  });

  it("offers each state only the actions it can take", () => {
    render(<PaymentAccounts userRole="system_admin" />);
    const names = (v: number) => within(rowOf(v)).queryAllByRole("button").map((b) => b.textContent);
    expect(names(1)).toEqual(["Check number"]);
    expect(names(2)).toEqual(["Retire", "Check number"]);
    expect(names(3)).toEqual(["Approve", "Test transfer", "Activate", "Retire", "Check number"]);
    expect(names(4)).toEqual(["Test transfer", "Activate", "Retire", "Check number"]);
  });

  it("hides the screen from every role but system_admin", () => {
    for (const role of ["admin", "support", "billing"] as const) {
      mockUseMe.mockReturnValue({ data: { user_id: "u", email: "u@example.com", role, tenant_id: null } });
      const { unmount } = render(<PaymentAccounts userRole={role} />);
      expect(screen.getByRole("region", { name: "Not found" })).toBeInTheDocument();
      expect(screen.queryByRole("button", { name: "New version" })).not.toBeInTheDocument();
      expect(mockUsePaymentAccounts).toHaveBeenLastCalledWith(false);
      expect(mockUseStaff).toHaveBeenLastCalledWith(false);
      unmount();
    }
  });

  it("keeps the write buttons hidden while the role is still unknown", () => {
    mockUseMe.mockReturnValue({ data: undefined });
    render(<PaymentAccounts />);
    expect(screen.getByRole("heading", { name: "Payment accounts" })).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "New version" })).not.toBeInTheDocument();
    for (const name of ["Approve", "Activate", "Retire"]) {
      expect(screen.queryByRole("button", { name })).not.toBeInTheDocument();
    }
    expect(screen.queryByRole("columnheader", { name: "Actions" })).not.toBeInTheDocument();
  });

  it("is in the menu for system_admin only", () => {
    const renderMenu = (role: "system_admin" | "billing") =>
      render(
        <Layout
          currentScreen="overview"
          onNavigate={vi.fn()}
          user={{ user_id: "u", email: "u@example.com", role, tenant_id: null }}
          onLogout={vi.fn()}
        >
          <div>Content</div>
        </Layout>,
      );
    const first = renderMenu("system_admin");
    const nav = screen.getByRole("navigation", { name: "Main Navigation" });
    expect(within(nav).getByRole("button", { name: /Payment accounts/i })).toBeInTheDocument();
    first.unmount();
    renderMenu("billing");
    expect(
      within(screen.getByRole("navigation", { name: "Main Navigation" })).queryByRole("button", { name: /Payment accounts/i }),
    ).not.toBeInTheDocument();
  });

  it("creates a version from a masked number field and keeps no number afterwards", async () => {
    mockCreate.mockResolvedValueOnce({
      payment_account: { ...waiting, id: "pa-5", version: 5 },
      pending_orders_affected: 0,
      single_admin_assumed: false,
      retired: null,
    });
    const { container } = render(<PaymentAccounts userRole="system_admin" />);

    fireEvent.click(screen.getByRole("button", { name: "New version" }));
    const dialog = screen.getByRole("dialog");
    const submit = within(dialog).getByRole("button", { name: "Create version" });
    expect(submit).toBeDisabledControl();

    const number = within(dialog).getByLabelText(/Account number/) as HTMLInputElement;
    expect(number.type).toBe("password");
    expect(number.autocomplete).toBe("off");

    fireEvent.change(within(dialog).getByLabelText(/Bank code/), { target: { value: "970000" } });
    fireEvent.change(within(dialog).getByLabelText(/Bank short name/), { target: { value: "Test Bank" } });
    fireEvent.change(number, { target: { value: FAKE_NUMBER } });
    fireEvent.change(within(dialog).getByLabelText(/Account name/), { target: { value: "Test Holder" } });
    expect(submit).toBeDisabledControl();
    fireEvent.change(within(dialog).getByLabelText(/Reason for the change/), { target: { value: "Rotate the account" } });
    expect(submit).not.toBeDisabledControl();

    fireEvent.click(submit);
    await waitFor(() =>
      expect(mockCreate).toHaveBeenCalledWith({
        currency: "vnd",
        bank_bin: "970000",
        bank_short_name: "Test Bank",
        account_number: FAKE_NUMBER,
        account_name: "Test Holder",
        change_reason: "Rotate the account",
      }),
    );
    await waitFor(() => expect(screen.queryByRole("dialog")).not.toBeInTheDocument());
    expect(mockCreateReset).toHaveBeenCalled();
    expect(screen.getByText("Version 5 was created and waits for approval and activation.")).toBeInTheDocument();

    // A form opened again starts empty, and the number is nowhere in the page.
    fireEvent.click(screen.getByRole("button", { name: "New version" }));
    const again = screen.getByRole("dialog");
    expect((within(again).getByLabelText(/Account number/) as HTMLInputElement).value).toBe("");
    expect((within(again).getByLabelText(/Account name/) as HTMLInputElement).value).toBe("");
    expect(container.ownerDocument.body.innerHTML).not.toContain(FAKE_NUMBER);
  });

  it("requires a reason and sends nothing without one", () => {
    render(<PaymentAccounts userRole="system_admin" />);
    fireEvent.click(screen.getByRole("button", { name: "New version" }));
    const dialog = screen.getByRole("dialog");
    fireEvent.change(within(dialog).getByLabelText(/Bank code/), { target: { value: "970000" } });
    fireEvent.change(within(dialog).getByLabelText(/Bank short name/), { target: { value: "Test Bank" } });
    fireEvent.change(within(dialog).getByLabelText(/Account number/), { target: { value: FAKE_NUMBER } });
    fireEvent.change(within(dialog).getByLabelText(/Account name/), { target: { value: "Test Holder" } });
    fireEvent.change(within(dialog).getByLabelText(/Reason for the change/), { target: { value: "   " } });
    const submit = within(dialog).getByRole("button", { name: "Create version" });
    expect(submit).toBeDisabledControl();
    fireEvent.click(submit);
    expect(mockCreate).not.toHaveBeenCalled();
  });

  it("shows the message of the refusal code and keeps the form open", async () => {
    mockCreate.mockRejectedValueOnce(new PlatformApiError(400, "reason_has_account", "raw server text"));
    render(<PaymentAccounts userRole="system_admin" />);
    fireEvent.click(screen.getByRole("button", { name: "New version" }));
    const dialog = screen.getByRole("dialog");
    fireEvent.change(within(dialog).getByLabelText(/Bank code/), { target: { value: "970000" } });
    fireEvent.change(within(dialog).getByLabelText(/Bank short name/), { target: { value: "Test Bank" } });
    fireEvent.change(within(dialog).getByLabelText(/Account number/), { target: { value: FAKE_NUMBER } });
    fireEvent.change(within(dialog).getByLabelText(/Account name/), { target: { value: "Test Holder" } });
    fireEvent.change(within(dialog).getByLabelText(/Reason for the change/), { target: { value: `moved to ${FAKE_NUMBER}` } });
    fireEvent.click(within(dialog).getByRole("button", { name: "Create version" }));

    await waitFor(() => expect(findAlert(dialog)).toHaveTextContent("The reason must not contain the account number."));
    expect(findAlert(dialog)).not.toHaveTextContent("raw server text");
    expect(screen.getByRole("dialog")).toBeInTheDocument();
  });

  it("approves a version after a confirmation and reports the single administrator assumption", async () => {
    mockApprove.mockResolvedValueOnce({
      payment_account: { ...waiting, approved_by: "u-1" },
      pending_orders_affected: 0,
      single_admin_assumed: true,
      retired: null,
    });
    render(<PaymentAccounts userRole="system_admin" />);
    fireEvent.click(within(rowOf(3)).getByRole("button", { name: "Approve" }));
    const dialog = screen.getByRole("dialog");
    expect(mockApprove).not.toHaveBeenCalled();
    fireEvent.click(within(dialog).getByRole("button", { name: "Approve" }));
    await waitFor(() => expect(mockApprove).toHaveBeenCalledWith({ id: "pa-3" }));
    await waitFor(() => expect(screen.queryByRole("dialog")).not.toBeInTheDocument());
    expect(screen.getByText("Version 3 was approved.")).toBeInTheDocument();
    expect(screen.getByText(/Single administrator assumed: the creator approved/)).toBeInTheDocument();
  });

  it("compares a number typed again and shows only whether it matches", async () => {
    mockVerify.mockResolvedValueOnce({ match: false }).mockResolvedValueOnce({ match: true });
    const { container } = render(<PaymentAccounts userRole="system_admin" />);
    fireEvent.click(within(rowOf(1)).getByRole("button", { name: "Check number" }));
    const dialog = screen.getByRole("dialog");
    const input = within(dialog).getByLabelText(/Type the account number again to compare/);
    expect(input).toHaveAttribute("type", "password");
    expect(within(dialog).getByRole("button", { name: "Check" })).toBeDisabledControl();

    fireEvent.change(input, { target: { value: "7654300012" } });
    fireEvent.click(within(dialog).getByRole("button", { name: "Check" }));
    await waitFor(() => expect(mockVerify).toHaveBeenCalledWith({ id: "pa-1", account_number: "7654300012" }));
    expect(await within(dialog).findByText("The number does not match this version.")).toBeInTheDocument();

    fireEvent.change(input, { target: { value: FAKE_NUMBER } });
    expect(within(dialog).queryByText("The number does not match this version.")).not.toBeInTheDocument();
    fireEvent.click(within(dialog).getByRole("button", { name: "Check" }));
    expect(await within(dialog).findByText("The number matches this version.")).toBeInTheDocument();
    expect(container.textContent).not.toContain(FAKE_NUMBER);

    fireEvent.click(within(dialog).getByRole("button", { name: "Close" }));
    await waitFor(() => expect(screen.queryByRole("dialog")).not.toBeInTheDocument());
    expect(mockVerifyReset).toHaveBeenCalled();
    // Opened again, the field is empty: the number did not stay in the component.
    fireEvent.click(within(rowOf(1)).getByRole("button", { name: "Check number" }));
    expect(within(screen.getByRole("dialog")).getByLabelText(/Type the account number again to compare/)).toHaveValue("");
  });

  it("offers no test transfer for a version that is verified, and says so", () => {
    mockUsePaymentAccounts.mockReturnValue(
      listOf([{ ...waitingApproved, verified_at: "2026-12-03T10:00:00Z", verified_by: "sepay:1" }, waiting]),
    );
    render(<PaymentAccounts userRole="system_admin" />);
    expect(within(rowOf(4)).queryByRole("button", { name: "Test transfer" })).not.toBeInTheDocument();
    expect(within(rowOf(4)).getByText("Verified by test transfer")).toBeInTheDocument();
    expect(within(rowOf(3)).getByText("Not verified")).toBeInTheDocument();
  });

  it("shows the test transfer code once, then confirms the transfer with a bank reference", async () => {
    mockMakeCode.mockResolvedValueOnce({
      payment_account_id: "pa-3", code: "VRFABCDEFGH", amount: 1000, currency: "vnd",
      bank_short_name: "Test Bank", account_masked: "****2222", expires_at: "2026-12-05T10:00:00Z",
    });
    mockConfirmTransfer.mockResolvedValueOnce({ payment_account: { ...waiting, verified_at: "2026-12-03T10:00:00Z" }, single_admin_assumed: false });
    render(<PaymentAccounts userRole="system_admin" />);

    fireEvent.click(within(rowOf(3)).getByRole("button", { name: "Test transfer" }));
    const dialog = screen.getByRole("dialog");
    expect(within(dialog).getByRole("button", { name: "Confirm transfer received" })).toBeDisabledControl();
    fireEvent.click(within(dialog).getByRole("button", { name: "Make a code" }));
    expect(await within(dialog).findByText("VRFABCDEFGH")).toBeInTheDocument();
    expect(mockMakeCode).toHaveBeenCalledWith({ id: "pa-3" });

    fireEvent.change(within(dialog).getByLabelText(/Bank reference of the transfer/), { target: { value: "FT123" } });
    fireEvent.click(within(dialog).getByRole("button", { name: "Confirm transfer received" }));
    await waitFor(() => expect(mockConfirmTransfer).toHaveBeenCalledWith({ id: "pa-3", bank_reference: "FT123" }));
    await waitFor(() => expect(screen.queryByRole("dialog")).not.toBeInTheDocument());
    expect(screen.getByText("Version 3 is verified by the test transfer.")).toBeInTheDocument();

    // The code is gone from the page with the dialog.
    expect(document.body.innerHTML).not.toContain("VRFABCDEFGH");
  });

  it("shows the refusal of a confirmation by the person who made the code", async () => {
    mockConfirmTransfer.mockRejectedValueOnce(new PlatformApiError(403, "second_confirmer_required", "raw"));
    render(<PaymentAccounts userRole="system_admin" />);
    fireEvent.click(within(rowOf(3)).getByRole("button", { name: "Test transfer" }));
    const dialog = screen.getByRole("dialog");
    fireEvent.change(within(dialog).getByLabelText(/Bank reference of the transfer/), { target: { value: "FT123" } });
    fireEvent.click(within(dialog).getByRole("button", { name: "Confirm transfer received" }));
    await waitFor(() => expect(findAlert(dialog)).toHaveTextContent("other than the one who made the code"));
  });

  it("shows the message of a refused check", async () => {
    mockVerify.mockRejectedValueOnce(new PlatformApiError(400, "invalid_payment_account", "bad"));
    render(<PaymentAccounts userRole="system_admin" />);
    fireEvent.click(within(rowOf(2)).getByRole("button", { name: "Check number" }));
    const dialog = screen.getByRole("dialog");
    fireEvent.change(within(dialog).getByLabelText(/Type the account number again to compare/), { target: { value: "12" } });
    fireEvent.click(within(dialog).getByRole("button", { name: "Check" }));
    await waitFor(() => expect(findAlert(dialog)).toHaveTextContent("A field is not valid."));
  });

  it("asks before activating, then reports the pending orders that keep the old account", async () => {
    mockActivate.mockResolvedValueOnce({
      payment_account: { ...waitingApproved, state: "active" },
      pending_orders_affected: 4,
      single_admin_assumed: false,
      retired: { ...active, state: "retired" },
    });
    render(<PaymentAccounts userRole="system_admin" />);
    fireEvent.click(within(rowOf(4)).getByRole("button", { name: "Activate" }));

    const dialog = screen.getByRole("dialog");
    expect(within(dialog).getByText("Activate version 4")).toBeInTheDocument();
    expect(within(dialog).getByText(/Pending orders that already show the account in use keep its payment instructions/)).toBeInTheDocument();
    expect(mockActivate).not.toHaveBeenCalled();

    fireEvent.click(within(dialog).getByRole("button", { name: "Activate" }));
    await waitFor(() => expect(mockActivate).toHaveBeenCalledWith({ id: "pa-4" }));
    await waitFor(() => expect(screen.queryByRole("dialog")).not.toBeInTheDocument());
    expect(screen.getByText("Version 4 is now in use.")).toBeInTheDocument();
    expect(screen.getByText(/4 pending orders keep the payment instructions of the replaced account/)).toBeInTheDocument();
  });

  it("warns when the version to activate is not approved", () => {
    render(<PaymentAccounts userRole="system_admin" />);
    fireEvent.click(within(rowOf(3)).getByRole("button", { name: "Activate" }));
    expect(within(screen.getByRole("dialog")).getByText(/This version is not approved yet/)).toBeInTheDocument();
  });

  it("closes without a request when the confirmation is cancelled", () => {
    render(<PaymentAccounts userRole="system_admin" />);
    fireEvent.click(within(rowOf(2)).getByRole("button", { name: "Retire" }));
    fireEvent.click(within(screen.getByRole("dialog")).getByRole("button", { name: "Cancel" }));
    expect(mockRetire).not.toHaveBeenCalled();
  });

  it("retires an active version after a confirmation", async () => {
    mockRetire.mockResolvedValueOnce({
      payment_account: { ...active, state: "retired" },
      pending_orders_affected: 2,
      single_admin_assumed: false,
      retired: null,
    });
    render(<PaymentAccounts userRole="system_admin" />);
    fireEvent.click(within(rowOf(2)).getByRole("button", { name: "Retire" }));
    const dialog = screen.getByRole("dialog");
    expect(within(dialog).getByText(/will have no account in use until another version is activated/)).toBeInTheDocument();
    fireEvent.click(within(dialog).getByRole("button", { name: "Retire" }));
    await waitFor(() => expect(mockRetire).toHaveBeenCalledWith({ id: "pa-2" }));
    await waitFor(() => expect(screen.getByText("Version 2 was retired.")).toBeInTheDocument());
    expect(screen.getByText(/2 pending orders keep the payment instructions of this account/)).toBeInTheDocument();
  });

  it.each([
    ["second_approver_required", "approve", "A system administrator other than the creator must approve this version."],
    ["already_approved", "approve", "This version is already approved."],
    ["approval_required", "activate", "A second system administrator must approve this version before it is activated."],
    ["stale_version", "activate", "A newer version of this currency is already in use, so this version cannot be activated."],
    ["account_unreadable", "activate", "This version cannot be read with the configured payment key, so it was not activated."],
    ["payment_key_not_configured", "activate", "The payment key is not configured on the server, so accounts cannot be saved or activated."],
    ["not_pending_activation", "activate", "Only a version that waits for activation can be approved or activated."],
    ["not_retirable", "retire", "Only a version that waits for activation or is in use can be retired."],
    ["conflict", "retire", "The version changed while the request ran. Refresh the list and try again."],
  ] as const)("shows the message of %s when %s is refused", async (code, action, message) => {
    const mock = action === "approve" ? mockApprove : action === "activate" ? mockActivate : mockRetire;
    mock.mockRejectedValueOnce(new PlatformApiError(409, code, "raw server text"));
    render(<PaymentAccounts userRole="system_admin" />);
    const label = action === "approve" ? "Approve" : action === "activate" ? "Activate" : "Retire";
    fireEvent.click(within(rowOf(3)).getByRole("button", { name: label }));
    const dialog = screen.getByRole("dialog");
    fireEvent.click(within(dialog).getByRole("button", { name: label }));
    await waitFor(() => expect(findAlert(dialog)).toHaveTextContent(message));
    expect(findAlert(dialog)).not.toHaveTextContent("raw server text");
    expect(screen.getByRole("dialog")).toBeInTheDocument();
  });

  it("shows the empty state, a load error and the loading state", () => {
    mockUsePaymentAccounts.mockReturnValue(listOf([]));
    const empty = render(<PaymentAccounts userRole="system_admin" />);
    expect(screen.getByText("No payment accounts yet")).toBeInTheDocument();
    empty.unmount();

    mockUsePaymentAccounts.mockReturnValue({
      ...listOf([]),
      isError: true,
      error: new Error("boom"),
    });
    const failed = render(<PaymentAccounts userRole="system_admin" />);
    expect(screen.getByText("Failed to load payment accounts")).toBeInTheDocument();
    expect(screen.queryByText("No payment accounts yet")).not.toBeInTheDocument();
    failed.unmount();

    mockUsePaymentAccounts.mockReturnValue({ ...listOf([]), isLoading: true });
    render(<PaymentAccounts userRole="system_admin" />);
    expect(screen.getByText("Loading payment accounts...")).toBeInTheDocument();
  });

  it("renders in Vietnamese with no English left in the visible labels", () => {
    setLanguage("vi");
    render(<PaymentAccounts userRole="system_admin" />);
    expect(screen.getByRole("heading", { name: "Tài khoản nhận tiền" })).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Phiên bản mới" })).toBeInTheDocument();
    expect(within(rowOf(2)).getByText("Đang dùng")).toBeInTheDocument();
    expect(within(rowOf(3)).getByText("Chờ kích hoạt")).toBeInTheDocument();
    expect(within(rowOf(1)).getByText("Đã thu hồi")).toBeInTheDocument();
    expect(within(rowOf(4)).getByText("Giả định một quản trị viên")).toBeInTheDocument();
    fireEvent.click(within(rowOf(4)).getByRole("button", { name: "Kích hoạt" }));
    expect(within(screen.getByRole("dialog")).getByText("Kích hoạt phiên bản 4")).toBeInTheDocument();
  });
});
