"use client";

import { useAuthStore } from "@delegora/core/auth";
import { useWorkspaceList } from "@delegora/core/workspace";
import {
  paths,
  resolvePostAuthDestination,
  useHasOnboarded,
} from "@delegora/core/paths";
import { useUiMode } from "@delegora/core/simple";
import type { UiMode, Workspace } from "@delegora/core/types";

/**
 * While the workspace list is in flight the CTA points at `/issues`, which the
 * proxy rewrites to the last workspace. That keeps the button working during
 * hydration without hiding or disabling it (which would flicker). A visitor
 * with no workspace history lands back on the landing page in that window and
 * can click again once the list resolves.
 */
const LOADING_FALLBACK_HREF = "/issues";

export function resolveDashboardCtaHref({
  isAuthenticated,
  workspaceListReady,
  workspaces,
  hasOnboarded,
  uiMode = "full",
}: {
  isAuthenticated: boolean;
  workspaceListReady: boolean;
  workspaces: Workspace[];
  hasOnboarded: boolean;
  uiMode?: UiMode;
}): string {
  if (!isAuthenticated) return paths.login();
  if (!workspaceListReady) return LOADING_FALLBACK_HREF;
  return resolvePostAuthDestination(workspaces, hasOnboarded, uiMode);
}

/**
 * Destination for the landing "Dashboard" CTA.
 *
 * These CTAs used to point at `/` and lean on the proxy bouncing logged-in
 * visitors from the root path to their workspace. Once `/` stayed public on the
 * official marketing host, that bounce stopped and the CTA resolved to the page
 * the visitor was already on — a click with no visible effect. Resolve the real
 * destination here instead, through the same resolver
 * `RedirectIfAuthenticated` uses, so "where the dashboard lives" has one source
 * of truth.
 *
 * Shares `workspaceListOptions()`' query key with `RedirectIfAuthenticated`, so
 * on the landing page the list is typically already in flight or cached and this
 * adds no request.
 */
export function useDashboardCtaHref(): string {
  const user = useAuthStore((s) => s.user);
  const hasOnboarded = useHasOnboarded();
  const uiMode = useUiMode();

  const { workspaces, ready } = useWorkspaceList({ enabled: !!user });

  return resolveDashboardCtaHref({
    isAuthenticated: !!user,
    workspaceListReady: ready,
    workspaces,
    hasOnboarded,
    uiMode,
  });
}
