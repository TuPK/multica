// @vitest-environment jsdom
import { beforeEach, describe, expect, it, vi } from "vitest";
import { screen } from "@testing-library/react";
import { renderWithI18n } from "../test/i18n";

const mockGuard = vi.hoisted(() => ({
  current: {
    user: { id: "u1", approval_status: "approved" },
    isLoading: false,
    workspace: { id: "w1", slug: "acme" },
    guestBlocked: false,
  } as Record<string, unknown>,
}));

vi.mock("./use-dashboard-guard", () => ({
  useDashboardGuard: () => mockGuard.current,
}));

vi.mock("@delegora/core/auth", () => ({
  useAuthStore: Object.assign(
    (selector?: (s: unknown) => unknown) => {
      const state = { refreshMe: vi.fn() };
      return selector ? selector(state) : state;
    },
    { getState: () => ({ refreshMe: vi.fn() }) },
  ),
}));

vi.mock("../auth/use-logout", () => ({ useLogout: () => vi.fn() }));

import { DashboardGuard } from "./dashboard-guard";

describe("DashboardGuard and public signup approval", () => {
  beforeEach(() => {
    mockGuard.current = {
      user: { id: "u1", approval_status: "approved" },
      isLoading: false,
      workspace: { id: "w1", slug: "acme" },
      guestBlocked: false,
    };
  });

  it("renders the dashboard for an approved user", () => {
    renderWithI18n(
      <DashboardGuard>
        <div>dashboard body</div>
      </DashboardGuard>,
    );
    expect(screen.getByText("dashboard body")).toBeTruthy();
  });

  it("shows the waiting screen, not the dashboard, for a pending user with no workspace", () => {
    mockGuard.current = { ...mockGuard.current, user: { id: "u1", approval_status: "pending" }, workspace: null };
    renderWithI18n(
      <DashboardGuard>
        <div>dashboard body</div>
      </DashboardGuard>,
    );
    expect(screen.getByText("Waiting for approval")).toBeTruthy();
    expect(screen.queryByText("dashboard body")).toBeNull();
  });

  it("shows the rejected screen for a rejected user even if a workspace resolved", () => {
    mockGuard.current = { ...mockGuard.current, user: { id: "u1", approval_status: "rejected" } };
    renderWithI18n(
      <DashboardGuard>
        <div>dashboard body</div>
      </DashboardGuard>,
    );
    expect(screen.getByText("Your account was not approved")).toBeTruthy();
    expect(screen.queryByText("dashboard body")).toBeNull();
  });
});
