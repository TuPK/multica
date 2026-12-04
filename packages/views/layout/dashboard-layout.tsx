"use client";

import type { ReactNode } from "react";
import { useUiMode } from "@delegora/core/simple";
import { SidebarProvider } from "@delegora/ui/components/ui/sidebar";
import { cn } from "@delegora/ui/lib/utils";
import { AppearanceSync } from "../common/appearance-sync";
import { ModalRegistry } from "../modals/registry";
import { SourceBackfillModal } from "../onboarding";
import { AppRail } from "./app-rail";
import { AppBottomBar } from "./bottom-bar";
import { SimpleBottomNav, SimpleNav } from "./simple-nav";
import { AppShellProvider } from "./app-shell-context";
import { CompactNavSheet } from "./compact-nav-sheet";
import { DashboardGuard } from "./dashboard-guard";
import { ConsentGate } from "../legal/consent-gate";
import { DeletionGate } from "../account/deletion-gate";
import { TrialExpiredGate } from "../trial/trial-expired-gate";
import { NavigationProgress } from "./navigation-progress";
import { ShellRouteDataPrefetch } from "./route-data-prefetch";
import { SpacePanel } from "./space-panel";
import { WorkspacePresencePrefetch } from "./workspace-presence-prefetch";
import { GlobalShortcuts } from "./global-shortcuts";
import { PendingDecisionsPill } from "../durable/effects/pending-decisions-pill";

interface DashboardLayoutProps {
  children: ReactNode;
  /** Rendered inside the content column (e.g. ChatWindow, ChatFab — absolute-positioned overlays) */
  extra?: ReactNode;
  /** Loading indicator */
  loadingIndicator?: ReactNode;
}

/**
 * The content card: the space panel and the page share one surface on the
 * app shell, split by a single hairline. From `md` up the bottom bar sits
 * under it, in place of a bottom margin; below `md` the card is the whole
 * window. Desktop builds the same card in its own layout, under the tab bar.
 */
export function AppShellCard({ children }: { children: ReactNode }) {
  const isSimple = useUiMode() === "simple";
  return (
    <main
      data-mc="page"
      className={cn(
        "relative flex min-h-0 min-w-0 flex-1 flex-row overflow-hidden bg-page-canvas md:mt-2 md:mr-2 md:rounded-page md:shadow-[var(--page-shadow,var(--surface-shadow))] md:ring-1 md:ring-page-border",
        isSimple && "md:mb-2",
      )}
    >
      {!isSimple && <SpacePanel />}
      <div className="relative flex min-w-0 flex-1 flex-col overflow-hidden">{children}</div>
    </main>
  );
}

export function DashboardLayout({
  children,
  extra,
  loadingIndicator,
}: DashboardLayoutProps) {
  const isSimple = useUiMode() === "simple";
  return (
    <>
      <AppearanceSync />
      <DashboardGuard
        loadingFallback={
          <div className="flex h-svh items-center justify-center">
            {loadingIndicator}
          </div>
        }
      >
        <ConsentGate />
        <DeletionGate />
        <TrialExpiredGate />
        {/* Fills the screen with its content inside the safe area, so the
            strips match what borders them: the card below `md`, where it is
            the whole window, the app shell from `md` up. `data-app-shell`
            lifts the body's side insets (apps/web/app/globals.css). */}
        <SidebarProvider
          defaultOpen
          data-app-shell=""
          className="h-svh bg-page-canvas pt-[env(safe-area-inset-top)] pr-[env(safe-area-inset-right)] pb-[env(safe-area-inset-bottom)] pl-[env(safe-area-inset-left)] [--sidebar-wrapper-fill:var(--page-canvas)] md:bg-app-shell md:[--sidebar-wrapper-fill:var(--app-shell)]"
        >
          <AppShellProvider isSimple={isSimple}>
            <ShellRouteDataPrefetch>
              <GlobalShortcuts />
              <WorkspacePresencePrefetch />
              {isSimple ? (
                <SimpleNav className="hidden md:flex" />
              ) : (
                <AppRail className="hidden md:flex" />
              )}
              {!isSimple && <CompactNavSheet />}
              <div className="flex min-w-0 flex-1 flex-col">
                <AppShellCard>
                  <NavigationProgress />
                  {children}
                  <ModalRegistry />
                  <SourceBackfillModal />
                  <PendingDecisionsPill />
                  {extra}
                </AppShellCard>
                {isSimple ? <SimpleBottomNav /> : <AppBottomBar />}
              </div>
            </ShellRouteDataPrefetch>
          </AppShellProvider>
        </SidebarProvider>
      </DashboardGuard>
    </>
  );
}
