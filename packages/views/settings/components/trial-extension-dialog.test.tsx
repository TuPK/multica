// @vitest-environment jsdom
import type { ComponentProps } from "react";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { fireEvent, screen, waitFor, within } from "@testing-library/react";
import { ApiError } from "@delegora/core/api";
import { renderWithI18n as render } from "../../test/i18n";

const mockMutateAsync = vi.hoisted(() => vi.fn());
const mockToast = vi.hoisted(() => ({ success: vi.fn(), info: vi.fn(), error: vi.fn() }));

vi.mock("@delegora/core/trial", () => ({
  useExtendUserTrials: () => ({ mutateAsync: mockMutateAsync, isPending: false }),
}));
vi.mock("sonner", () => ({ toast: mockToast }));

import { TrialExtensionDialog } from "./trial-extension-dialog";

const ADA = { user_id: "user-1", name: "Ada Lovelace", email: "ada@acme.dev" };
const GRACE = { user_id: "user-2", name: "Grace Hopper", email: "grace@acme.dev" };

function renderDialog(overrides: Partial<ComponentProps<typeof TrialExtensionDialog>> = {}) {
  const onOpenChange = vi.fn();
  render(
    <TrialExtensionDialog
      open
      onOpenChange={onOpenChange}
      members={[ADA, GRACE] as never}
      workspaceId="ws-1"
      systemAdmin={false}
      {...overrides}
    />,
  );
  return { onOpenChange };
}

const extendButton = () => screen.getByRole("button", { name: "Extend" });

describe("TrialExtensionDialog", () => {
  beforeEach(() => {
    mockMutateAsync.mockReset();
    mockToast.success.mockReset();
    mockToast.info.mockReset();
    mockToast.error.mockReset();
  });

  it("keeps Extend disabled until an account is selected", () => {
    renderDialog();
    expect(extendButton()).toBeDisabled();

    fireEvent.click(screen.getByRole("checkbox", { name: /Ada Lovelace/ }));
    expect(extendButton()).toBeEnabled();
  });

  it("sends the selected accounts, the days and the workspace, then closes", async () => {
    mockMutateAsync.mockResolvedValue({
      updated: [{ user_id: "user-1", trial_ends_at: "2026-03-17T00:00:00Z" }],
      skipped: [],
    });
    const { onOpenChange } = renderDialog();

    fireEvent.click(screen.getByRole("checkbox", { name: /Ada Lovelace/ }));
    fireEvent.click(screen.getByRole("checkbox", { name: /Grace Hopper/ }));
    fireEvent.change(screen.getByLabelText("Days"), { target: { value: "14" } });
    fireEvent.click(extendButton());

    await waitFor(() => expect(onOpenChange).toHaveBeenCalledWith(false));
    expect(mockMutateAsync).toHaveBeenCalledWith({
      userIds: ["user-1", "user-2"],
      days: 14,
      workspaceId: "ws-1",
    });
    expect(mockToast.success).toHaveBeenCalledWith("Trial extended for Ada Lovelace.");
  });

  it("sends a null workspace for a system admin", async () => {
    mockMutateAsync.mockResolvedValue({ updated: [], skipped: [] });
    renderDialog({ systemAdmin: true });

    fireEvent.click(screen.getByRole("checkbox", { name: /Grace Hopper/ }));
    fireEvent.click(extendButton());

    await waitFor(() => expect(mockMutateAsync).toHaveBeenCalledTimes(1));
    expect(mockMutateAsync.mock.calls[0]![0]).toMatchObject({ workspaceId: null });
  });

  it("reports accounts with no trial to extend", async () => {
    mockMutateAsync.mockResolvedValue({ updated: [], skipped: ["user-2"] });
    const { onOpenChange } = renderDialog();

    fireEvent.click(screen.getByRole("checkbox", { name: /Grace Hopper/ }));
    fireEvent.click(extendButton());

    await waitFor(() => expect(onOpenChange).toHaveBeenCalledWith(false));
    expect(mockToast.info).toHaveBeenCalledWith(
      "No trial to extend for Grace Hopper. Only accounts on a trial can be extended.",
    );
    expect(mockToast.success).not.toHaveBeenCalled();
  });

  it("keeps the dialog open and shows the refusal when the server refuses", async () => {
    mockMutateAsync.mockRejectedValue(
      new ApiError("refused", 400, "Bad Request", { code: "trial_target_not_in_workspace" }),
    );
    const { onOpenChange } = renderDialog();

    fireEvent.click(screen.getByRole("checkbox", { name: /Ada Lovelace/ }));
    fireEvent.click(extendButton());

    await waitFor(() =>
      expect(mockToast.error).toHaveBeenCalledWith(
        "Every selected account must be a member of this workspace.",
      ),
    );
    expect(onOpenChange).not.toHaveBeenCalledWith(false);
    expect(screen.getByRole("dialog")).toBeInTheDocument();
  });

  it("falls back to the generic message for an unknown failure", async () => {
    mockMutateAsync.mockRejectedValue(new Error("network down"));
    renderDialog();

    fireEvent.click(screen.getByRole("checkbox", { name: /Ada Lovelace/ }));
    fireEvent.click(extendButton());

    await waitFor(() =>
      expect(mockToast.error).toHaveBeenCalledWith("The trial could not be extended. Try again."),
    );
  });

  it("refuses a day count outside 1 to 365 and disables Extend", () => {
    renderDialog();
    fireEvent.click(screen.getByRole("checkbox", { name: /Ada Lovelace/ }));

    fireEvent.change(screen.getByLabelText("Days"), { target: { value: "0" } });
    expect(screen.getByText("Enter a whole number of days from 1 to 365.")).toBeInTheDocument();
    expect(extendButton()).toBeDisabled();

    fireEvent.change(screen.getByLabelText("Days"), { target: { value: "400" } });
    expect(extendButton()).toBeDisabled();

    fireEvent.change(screen.getByLabelText("Days"), { target: { value: "365" } });
    expect(extendButton()).toBeEnabled();
  });

  it("closes without sending when Cancel is pressed", () => {
    const { onOpenChange } = renderDialog();
    const dialog = screen.getByRole("dialog");
    fireEvent.click(within(dialog).getByRole("button", { name: "Cancel" }));

    // Base UI passes the close details as a second argument.
    expect(onOpenChange.mock.calls[0]?.[0]).toBe(false);
    expect(mockMutateAsync).not.toHaveBeenCalled();
  });
});
