import type { ReactNode } from "react";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { screen } from "@testing-library/react";
import { NavigationProvider, type NavigationAdapter } from "../navigation";
import { renderWithI18n } from "../test/i18n";

const h = vi.hoisted(() => ({
  pathname: "/acme/home",
  uiMode: "simple" as "simple" | "full",
}));

vi.mock("@delegora/core/simple", async (importOriginal) => ({
  ...(await importOriginal<typeof import("@delegora/core/simple")>()),
  useUiMode: () => h.uiMode,
}));

vi.mock("@delegora/core/paths", async (importOriginal) => {
  const actual = await importOriginal<typeof import("@delegora/core/paths")>();
  return {
    ...actual,
    useCurrentWorkspace: () => ({ id: "ws-1", name: "Acme", slug: "acme" }),
    useWorkspacePaths: () => actual.paths.workspace("acme"),
  };
});

vi.mock("./account-menu", () => ({
  AccountMenu: ({ side }: { side?: string }) => (
    <button type="button" data-testid="account-menu" data-side={side ?? "right"}>
      Account
    </button>
  ),
}));

vi.mock("./app-rail", () => ({
  AppRail: () => <nav data-testid="app-rail" />,
}));
vi.mock("./bottom-bar", () => ({
  AppBottomBar: () => <footer data-testid="app-bottom-bar" />,
}));
vi.mock("./compact-nav-sheet", () => ({
  CompactNavSheet: () => <div data-testid="compact-nav-sheet" />,
}));
vi.mock("./space-panel", () => ({
  SpacePanel: () => <aside data-testid="space-panel" />,
}));
vi.mock("../durable/effects/pending-intents", () => ({ PendingDecisionsDialog: () => null }));
vi.mock("./dashboard-guard", () => ({
  DashboardGuard: ({ children }: { children: ReactNode }) => (
    <div data-testid="dashboard-guard">{children}</div>
  ),
}));
vi.mock("../legal/consent-gate", () => ({
  ConsentGate: () => <div data-testid="consent-gate" />,
}));
vi.mock("../account/deletion-gate", () => ({
  DeletionGate: () => <div data-testid="deletion-gate" />,
}));
vi.mock("../trial/trial-expired-gate", () => ({
  TrialExpiredGate: () => <div data-testid="trial-expired-gate" />,
}));
vi.mock("../modals/registry", () => ({
  ModalRegistry: () => <div data-testid="modal-registry" />,
}));
vi.mock("../onboarding", () => ({
  SourceBackfillModal: () => null,
}));
vi.mock("../common/appearance-sync", () => ({
  AppearanceSync: () => null,
}));
vi.mock("./global-shortcuts", () => ({
  GlobalShortcuts: () => null,
}));
vi.mock("./navigation-progress", () => ({
  NavigationProgress: () => null,
}));
vi.mock("./route-data-prefetch", () => ({
  ShellRouteDataPrefetch: ({ children }: { children: ReactNode }) => <>{children}</>,
}));
vi.mock("./workspace-presence-prefetch", () => ({
  WorkspacePresencePrefetch: () => null,
}));

import { SimpleBottomNav, SimpleNav } from "./simple-nav";
import { DashboardLayout } from "./dashboard-layout";

function renderWithNav(ui: ReactNode, pathname = h.pathname, locale: "en" | "vi" = "vi") {
  const adapter: NavigationAdapter = {
    push: vi.fn(),
    replace: vi.fn(),
    back: vi.fn(),
    pathname,
    searchParams: new URLSearchParams(),
    hash: "",
    getShareableUrl: (path) => path,
  };
  return renderWithI18n(<NavigationProvider value={adapter}>{ui}</NavigationProvider>, {
    locale,
  });
}

beforeEach(() => {
  h.pathname = "/acme/home";
  h.uiMode = "simple";
});

describe("SimpleNav", () => {
  it("renders only Home, My tasks, Team, and AccountMenu in the rail", () => {
    renderWithNav(<SimpleNav />, "/acme/home", "vi");

    const links = screen.getAllByRole("link");
    expect(links).toHaveLength(3);
    expect(screen.getByRole("link", { name: "Đội" })).toHaveAttribute("href", "/acme/team");
    expect(screen.getByRole("link", { name: "Trang chủ" })).toHaveAttribute("href", "/acme/home");
    expect(screen.getByRole("link", { name: "Trang chủ" })).toHaveAttribute("aria-current", "page");
    expect(screen.getByRole("link", { name: "Việc của tôi" })).toHaveAttribute("href", "/acme/tasks");
    expect(screen.getByRole("link", { name: "Việc của tôi" })).not.toHaveAttribute("aria-current");
    expect(screen.getByTestId("account-menu")).toBeInTheDocument();
  });

  it("marks My tasks active on task detail routes", () => {
    renderWithNav(<SimpleNav />, "/acme/tasks/MUL-12", "vi");

    expect(screen.getByRole("link", { name: "Trang chủ" })).not.toHaveAttribute("aria-current");
    expect(screen.getByRole("link", { name: "Việc của tôi" })).toHaveAttribute(
      "aria-current",
      "page",
    );
  });
});

describe("SimpleBottomNav", () => {
  it("renders the three items and AccountMenu in a mobile-only bottom bar (below md)", () => {
    renderWithNav(<SimpleBottomNav />, "/acme/tasks", "vi");

    const nav = screen.getByRole("navigation");
    expect(nav).toHaveClass("md:hidden");
    expect(screen.getAllByRole("link")).toHaveLength(3);
    expect(screen.getByRole("link", { name: "Đội" })).toHaveAttribute("href", "/acme/team");
    expect(screen.getByRole("link", { name: "Trang chủ" })).toHaveAttribute("href", "/acme/home");
    expect(screen.getByRole("link", { name: "Việc của tôi" })).toHaveAttribute("href", "/acme/tasks");
    expect(screen.getByRole("link", { name: "Việc của tôi" })).toHaveAttribute(
      "aria-current",
      "page",
    );
    expect(screen.getByTestId("account-menu")).toHaveAttribute("data-side", "top");
  });
});

describe("DashboardLayout UI mode switch", () => {
  it("renders SimpleNav and SimpleBottomNav in simple mode while keeping all gates and ModalRegistry", () => {
    h.uiMode = "simple";
    renderWithNav(
      <DashboardLayout>
        <div data-testid="page-body">body</div>
      </DashboardLayout>,
    );

    expect(screen.getByTestId("simple-nav")).toBeInTheDocument();
    expect(screen.getByTestId("simple-bottom-nav")).toBeInTheDocument();
    expect(screen.queryByTestId("app-rail")).not.toBeInTheDocument();
    expect(screen.queryByTestId("app-bottom-bar")).not.toBeInTheDocument();
    expect(screen.queryByTestId("compact-nav-sheet")).not.toBeInTheDocument();
    expect(screen.queryByTestId("space-panel")).not.toBeInTheDocument();

    expect(screen.getByTestId("dashboard-guard")).toBeInTheDocument();
    expect(screen.getByTestId("consent-gate")).toBeInTheDocument();
    expect(screen.getByTestId("deletion-gate")).toBeInTheDocument();
    expect(screen.getByTestId("trial-expired-gate")).toBeInTheDocument();
    expect(screen.getByTestId("modal-registry")).toBeInTheDocument();
    expect(screen.getByTestId("page-body")).toBeInTheDocument();
  });

  it("renders AppRail and full shell chrome in full mode", () => {
    h.uiMode = "full";
    renderWithNav(
      <DashboardLayout>
        <div data-testid="page-body">body</div>
      </DashboardLayout>,
    );

    expect(screen.getByTestId("app-rail")).toBeInTheDocument();
    expect(screen.getByTestId("app-bottom-bar")).toBeInTheDocument();
    expect(screen.getByTestId("compact-nav-sheet")).toBeInTheDocument();
    expect(screen.getByTestId("space-panel")).toBeInTheDocument();
    expect(screen.queryByTestId("simple-nav")).not.toBeInTheDocument();
    expect(screen.queryByTestId("simple-bottom-nav")).not.toBeInTheDocument();
  });
});
