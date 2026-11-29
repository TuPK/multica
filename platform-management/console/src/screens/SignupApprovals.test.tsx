// @vitest-environment jsdom
import { describe, it, expect, vi, beforeEach } from "vitest";
import { render, screen, fireEvent, waitFor, within } from "@testing-library/react";
import { SignupApprovals } from "./SignupApprovals";
import { PlatformApiError } from "../api/client";
import { findAlert } from "../test/alert";

const mockUseSignupApprovals = vi.fn();
const mockDecideMutateAsync = vi.fn();

vi.mock("../api/hooks", () => ({
  useMe: () => ({ data: { role: "system_admin" } }),
  useSignupApprovals: (enabled = true) => mockUseSignupApprovals(enabled),
  useDecideSignupApproval: () => ({
    mutateAsync: mockDecideMutateAsync,
    isPending: false,
  }),
}));

const pending = {
  id: "u-1",
  email: "new.person@example.com",
  name: "new.person",
  approval_status: "pending" as const,
  created_at: "2026-11-29T09:00:00Z",
  decided_at: null,
  decided_by: "",
};

function queue(overrides: Partial<{ data: unknown; isLoading: boolean; isError: boolean; error: unknown }> = {}) {
  return {
    data: [pending],
    isLoading: false,
    isError: false,
    error: null,
    isFetching: false,
    refetch: vi.fn(),
    ...overrides,
  };
}

describe("SignupApprovals screen", () => {
  beforeEach(() => {
    vi.clearAllMocks();
    mockUseSignupApprovals.mockReturnValue(queue());
  });

  it("lists the accounts waiting for approval", () => {
    render(<SignupApprovals />);
    expect(screen.getByText("new.person@example.com")).toBeTruthy();
  });

  it("approves an account by its id", async () => {
    mockDecideMutateAsync.mockResolvedValue(undefined);
    render(<SignupApprovals />);
    const row = screen.getByText("new.person@example.com").closest("tr");
    if (!row) throw new Error("row not found");
    fireEvent.click(within(row).getByRole("button", { name: "Approve" }));
    await waitFor(() => expect(mockDecideMutateAsync).toHaveBeenCalledWith({ id: "u-1", decision: "approve" }));
  });

  it("rejects an account by its id", async () => {
    mockDecideMutateAsync.mockResolvedValue(undefined);
    render(<SignupApprovals />);
    const row = screen.getByText("new.person@example.com").closest("tr");
    if (!row) throw new Error("row not found");
    fireEvent.click(within(row).getByRole("button", { name: "Reject" }));
    await waitFor(() => expect(mockDecideMutateAsync).toHaveBeenCalledWith({ id: "u-1", decision: "reject" }));
  });

  it("shows the refusal when the account was already decided", async () => {
    mockDecideMutateAsync.mockRejectedValue(
      new PlatformApiError(409, "not_pending", "the account has already been decided"),
    );
    render(<SignupApprovals />);
    const row = screen.getByText("new.person@example.com").closest("tr");
    if (!row) throw new Error("row not found");
    fireEvent.click(within(row).getByRole("button", { name: "Approve" }));
    await waitFor(() => expect(findAlert()).toBeTruthy());
  });

  it("shows an empty state when nothing waits", () => {
    mockUseSignupApprovals.mockReturnValue(queue({ data: [] }));
    render(<SignupApprovals />);
    expect(screen.getByText("No signups waiting for approval")).toBeTruthy();
  });
});
