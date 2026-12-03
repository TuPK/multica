// @vitest-environment jsdom

import { cleanup, fireEvent, screen, waitFor } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import type { User } from "@delegora/core/types";
import { paths } from "@delegora/core/paths";
import { NavigationProvider, type NavigationAdapter } from "../navigation";
import { renderWithI18n } from "../test/i18n";

const mocks = vi.hoisted(() => ({
  patchOnboarding: vi.fn(),
  updateMe: vi.fn(),
  setUser: vi.fn(),
  captureEvent: vi.fn(),
  push: vi.fn(),
  toastError: vi.fn(),
  user: {
    id: "u-1",
    name: "Lan",
    email: "lan@example.com",
    avatar_url: null,
    onboarded_at: "2026-12-01T00:00:00Z",
    onboarding_questionnaire: {},
    language: "vi",
    profile_description: "",
    timezone: null,
    approval_status: "approved",
    is_platform_staff: false,
    ui_mode: "full",
    created_at: "2026-12-01T00:00:00Z",
    updated_at: "2026-12-01T00:00:00Z",
  } as User,
}));

vi.mock("@delegora/core/api", () => ({
  api: {
    patchOnboarding: mocks.patchOnboarding,
    updateMe: mocks.updateMe,
  },
}));

vi.mock("@delegora/core/auth", () => ({
  useAuthStore: Object.assign(
    (selector: (s: { user: User | null }) => unknown) =>
      selector({ user: mocks.user }),
    {
      getState: () => ({
        user: mocks.user,
        setUser: mocks.setUser,
      }),
    },
  ),
}));

vi.mock("@delegora/core/analytics", () => ({
  setPersonProperties: vi.fn(),
  captureEvent: mocks.captureEvent,
}));

vi.mock("@delegora/core/paths", async () => {
  const actual = await vi.importActual<typeof import("@delegora/core/paths")>(
    "@delegora/core/paths",
  );
  return {
    ...actual,
    useWorkspacePaths: () => actual.paths.workspace("acme"),
  };
});

vi.mock("sonner", () => ({
  toast: { error: mocks.toastError, success: vi.fn() },
}));

import { ProfessionPicker } from "./profession-picker";

function navAdapter(): NavigationAdapter {
  return {
    push: mocks.push,
    replace: vi.fn(),
    back: vi.fn(),
    pathname: "/acme/home",
    searchParams: new URLSearchParams(),
    hash: "",
    getShareableUrl: (p) => `https://delegora.io.vn${p}`,
  };
}

describe("ProfessionPicker", () => {
  beforeEach(() => {
    mocks.user = {
      ...mocks.user,
      onboarding_questionnaire: {},
      ui_mode: "full",
    };
    mocks.patchOnboarding.mockImplementation(async ({ questionnaire }) => ({
      ...mocks.user,
      onboarding_questionnaire: questionnaire,
    }));
    mocks.updateMe.mockImplementation(async (patch) => ({
      ...mocks.user,
      ...patch,
    }));
  });

  afterEach(() => {
    cleanup();
    vi.clearAllMocks();
  });

  it("saves role:'teacher' and ui_mode:'simple' when choosing Giáo viên", async () => {
    const onSelect = vi.fn();
    renderWithI18n(
      <NavigationProvider value={navAdapter()}>
        <ProfessionPicker onSelect={onSelect} />
      </NavigationProvider>,
      { locale: "vi" },
    );

    fireEvent.click(screen.getByRole("button", { name: /Giáo viên/i }));

    await waitFor(() => {
      expect(mocks.patchOnboarding).toHaveBeenCalledWith({
        questionnaire: expect.objectContaining({
          role: "teacher",
          role_skipped: false,
        }),
      });
    });
    expect(mocks.updateMe).toHaveBeenCalledWith({ ui_mode: "simple" });
    expect(onSelect).toHaveBeenCalledWith("teacher");
    expect(mocks.captureEvent).toHaveBeenCalledWith("simple_profession_selected", {
      profession: "teacher",
    });
    expect(JSON.stringify(mocks.captureEvent.mock.calls)).not.toContain("lan@example.com");
  });

  it("saves role:'real_estate' and ui_mode:'simple' when choosing Môi giới bất động sản", async () => {
    const onSelect = vi.fn();
    renderWithI18n(
      <NavigationProvider value={navAdapter()}>
        <ProfessionPicker onSelect={onSelect} />
      </NavigationProvider>,
      { locale: "vi" },
    );

    fireEvent.click(
      screen.getByRole("button", { name: /Môi giới bất động sản/i }),
    );

    await waitFor(() => {
      expect(mocks.patchOnboarding).toHaveBeenCalledWith({
        questionnaire: expect.objectContaining({
          role: "real_estate",
          role_skipped: false,
        }),
      });
    });
    expect(mocks.updateMe).toHaveBeenCalledWith({ ui_mode: "simple" });
    expect(onSelect).toHaveBeenCalledWith("real_estate");
    expect(mocks.captureEvent).toHaveBeenCalledWith("simple_profession_selected", {
      profession: "real_estate",
    });
  });

  it("saves role_skipped and navigates to company() on Bỏ qua", async () => {
    const onSkip = vi.fn();
    renderWithI18n(
      <NavigationProvider value={navAdapter()}>
        <ProfessionPicker onSkip={onSkip} />
      </NavigationProvider>,
      { locale: "vi" },
    );

    fireEvent.click(screen.getByRole("button", { name: /Bỏ qua/i }));

    await waitFor(() => {
      expect(mocks.patchOnboarding).toHaveBeenCalledWith({
        questionnaire: expect.objectContaining({
          role: null,
          role_skipped: true,
        }),
      });
    });
    expect(mocks.push).toHaveBeenCalledWith(paths.workspace("acme").company());
    expect(onSkip).toHaveBeenCalled();
    expect(mocks.captureEvent).not.toHaveBeenCalled();
  });
});
