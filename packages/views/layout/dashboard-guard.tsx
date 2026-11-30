"use client";

import type { ReactNode } from "react";
import { SignupApprovalScreen } from "../signup/signup-approval-screen";
import { useDashboardGuard } from "./use-dashboard-guard";

interface DashboardGuardProps {
  children: ReactNode;
  /** Rendered when auth or workspace is loading */
  loadingFallback?: ReactNode;
}

/**
 * Shared guard for dashboard layouts.
 *
 * Handles: auth check → workspace check → render children.
 * Both web and desktop layouts compose their own UI structure inside this.
 *
 * WorkspaceIdProvider has been removed — useWorkspaceId() now derives from
 * the URL slug via useCurrentWorkspace(). The guard still gates on workspace
 * being resolved so downstream components can safely call useWorkspaceId().
 */
export function DashboardGuard({
  children,
  loadingFallback = null,
}: DashboardGuardProps) {
  const { user, isLoading, workspace, guestBlocked } = useDashboardGuard();

  if (isLoading) return <>{loadingFallback}</>;
  // Public signup waits for operator approval. The workspace list is empty for
  // these users, so the waiting or rejected screen replaces the dashboard.
  if (user && user.approval_status !== "approved") {
    return <SignupApprovalScreen status={user.approval_status} />;
  }
  if (!workspace || guestBlocked) return <>{loadingFallback}</>;
  if (!user) return null;

  return <>{children}</>;
}
