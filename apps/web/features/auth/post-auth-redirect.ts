"use client";

import { useCallback, useEffect, useRef } from "react";
import { useRouter } from "next/navigation";
import { useQueryClient, type QueryClient } from "@tanstack/react-query";
import { useAuthStore } from "@delegora/core/auth";
import {
  workspaceKeys,
  workspaceListOptions,
} from "@delegora/core/workspace/queries";
import {
  paths,
  resolvePostAuthDestination,
  useHasOnboarded,
} from "@delegora/core/paths";
import { api } from "@delegora/core/api";
import type { Workspace } from "@delegora/core/types";

/**
 * Pick where a logged-in user with no explicit `?next=` should land.
 * Un-onboarded users with pending invitations on their email get routed to
 * the batch /invitations page; everyone else falls through to the standard
 * resolver. A network blip on listMyInvitations is non-fatal — we fall
 * through rather than trap the user on an error screen.
 */
export async function resolveLoggedInDestination(
  qc: QueryClient,
  hasOnboarded: boolean,
  workspaces: Workspace[],
): Promise<string> {
  if (!hasOnboarded) {
    try {
      const invites = await api.listMyInvitations();
      if (invites.length > 0) {
        qc.setQueryData(workspaceKeys.myInvitations(), invites);
        return paths.invitations();
      }
    } catch {
      // fall through
    }
  }
  return resolvePostAuthDestination(workspaces, hasOnboarded);
}

/**
 * Redirects visitors who arrive on an auth page already signed in, while
 * remaining silent if auth settled logged-out first (fresh form auth owns
 * its own navigation in `usePostAuthSuccess`).
 */
export function useArrivalAuthRedirect({
  nextUrl,
  skipRedirect = false,
  onAlreadyAuthenticated,
}: {
  nextUrl: string | null;
  skipRedirect?: boolean;
  onAlreadyAuthenticated?: () => boolean;
}) {
  const router = useRouter();
  const qc = useQueryClient();
  const user = useAuthStore((s) => s.user);
  const isLoading = useAuthStore((s) => s.isLoading);
  const hasOnboarded = useHasOnboarded();
  const settledLoggedOutRef = useRef(false);

  useEffect(() => {
    if (isLoading) return;
    if (!user) {
      settledLoggedOutRef.current = true;
      return;
    }
    if (skipRedirect) return;
    if (onAlreadyAuthenticated?.()) return;
    if (settledLoggedOutRef.current) return;
    if (nextUrl) {
      router.replace(nextUrl);
      return;
    }
    void qc
      .ensureQueryData(workspaceListOptions())
      .catch(() => [] as Workspace[])
      .then((list) => resolveLoggedInDestination(qc, hasOnboarded, list))
      .then((dest) => router.replace(dest));
  }, [
    isLoading,
    user,
    router,
    nextUrl,
    skipRedirect,
    onAlreadyAuthenticated,
    hasOnboarded,
    qc,
  ]);
}

export function usePostAuthSuccess(
  nextUrl: string | null,
  { disabled = false }: { disabled?: boolean } = {},
) {
  const router = useRouter();
  const qc = useQueryClient();

  return useCallback(async () => {
    if (disabled) return;
    const currentUser = useAuthStore.getState().user;
    const onboarded = currentUser?.onboarded_at != null;
    if (nextUrl) {
      router.push(nextUrl);
      return;
    }
    const list = qc.getQueryData<Workspace[]>(workspaceKeys.list()) ?? [];
    router.push(await resolveLoggedInDestination(qc, onboarded, list));
  }, [disabled, nextUrl, qc, router]);
}
