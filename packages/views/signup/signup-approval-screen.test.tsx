// @vitest-environment jsdom
import { beforeEach, describe, expect, it, vi } from "vitest";
import { fireEvent, screen, waitFor } from "@testing-library/react";
import { renderWithI18n as render } from "../test/i18n";

const mockRefreshMe = vi.hoisted(() => vi.fn(() => Promise.resolve()));
const mockLogout = vi.hoisted(() => vi.fn());

vi.mock("@delegora/core/auth", () => ({
  useAuthStore: Object.assign(
    (selector?: (s: unknown) => unknown) => {
      const state = { refreshMe: mockRefreshMe };
      return selector ? selector(state) : state;
    },
    { getState: () => ({ refreshMe: mockRefreshMe }) },
  ),
}));

vi.mock("../auth/use-logout", () => ({
  useLogout: () => mockLogout,
}));

import { SignupApprovalScreen } from "./signup-approval-screen";

describe("SignupApprovalScreen", () => {
  beforeEach(() => {
    mockRefreshMe.mockClear();
    mockLogout.mockClear();
  });

  it("tells a pending user the account waits for operator approval", () => {
    render(<SignupApprovalScreen status="pending" />);
    expect(screen.getByText("Waiting for approval")).toBeTruthy();
    expect(screen.getByText(/waiting for a Delegora operator to approve it/)).toBeTruthy();
  });

  it("lets a pending user check again without leaving the page", async () => {
    render(<SignupApprovalScreen status="pending" />);
    fireEvent.click(screen.getByRole("button", { name: "Check again" }));
    await waitFor(() => expect(mockRefreshMe).toHaveBeenCalledTimes(1));
  });

  it("tells a rejected user the account cannot join workspaces, with no check-again action", () => {
    render(<SignupApprovalScreen status="rejected" />);
    expect(screen.getByText("Your account was not approved")).toBeTruthy();
    expect(screen.queryByRole("button", { name: "Check again" })).toBeNull();
  });

  it("signs out from either screen", () => {
    const { unmount } = render(<SignupApprovalScreen status="pending" />);
    fireEvent.click(screen.getByRole("button", { name: "Sign out" }));
    expect(mockLogout).toHaveBeenCalledTimes(1);
    unmount();

    render(<SignupApprovalScreen status="rejected" />);
    fireEvent.click(screen.getByRole("button", { name: "Sign out" }));
    expect(mockLogout).toHaveBeenCalledTimes(2);
  });
});
