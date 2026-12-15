import { useMutation, useQueryClient } from "@tanstack/react-query";
import { api } from "@delegora/core/api";
import { useAuthStore } from "@delegora/core/auth";
import { useFeatureEnabled } from "@delegora/core/config";
import { SIMPLE_MODE_FLAG, useFlag } from "@delegora/core/feature-flags";
import { resolveUiMode } from "@delegora/core/simple";
import { paths, useHasOnboarded } from "@delegora/core/paths";
import type { Invitation } from "@delegora/core/types";
import {
  workspaceKeys,
  workspaceListOptions,
} from "@delegora/core/workspace/queries";
import { useNavigation } from "../navigation";

/**
 * Accept / decline for a pending invitation. The invitations page is the only
 * surface that answers invitations; the workspace switcher links to it.
 */
export function useInvitationActions() {
  const queryClient = useQueryClient();
  const { push } = useNavigation();
  const hasOnboarded = useHasOnboarded();
  const simpleModeFlagOn = useFlag(
    SIMPLE_MODE_FLAG,
    useFeatureEnabled(SIMPLE_MODE_FLAG, true),
  );

  const accept = useMutation({
    mutationFn: async (invitation: Invitation) => {
      const wasOnboarded = hasOnboarded;
      await api.acceptInvitation(invitation.id);
      // The accept transaction already sets onboarded_at; this records the
      // completion path and brings the local user out of the
      // un-onboarded state before guards look at it. Losing the completion
      // path is fine, but the local user must be onboarded before entering
      // the workspace or its layout bounces back to onboarding.
      if (!wasOnboarded) {
        const { setUser, refreshMe } = useAuthStore.getState();
        try {
          setUser(
            await api.markOnboardingComplete({
              completion_path: "invite_accept",
              workspace_id: invitation.workspace_id,
            }),
          );
        } catch {
          await refreshMe();
        }
      }
      // staleTime: 0 forces a real fetch — the joined workspace has to be in
      // the list before its slug can be resolved.
      const workspaces = await queryClient.fetchQuery({
        ...workspaceListOptions(),
        staleTime: 0,
      });
      return { workspaces, wasOnboarded };
    },
    // Land inside the joined workspace; staying put and just dropping the
    // invitation reads as nothing happened (MUL-820).
    onSuccess: ({ workspaces, wasOnboarded }, invitation) => {
      const joined = workspaces.find((w) => w.id === invitation.workspace_id);
      if (joined) {
        const ws = paths.workspace(joined.slug);
        const uiMode = resolveUiMode(
          simpleModeFlagOn,
          useAuthStore.getState().user?.ui_mode,
        );
        push(uiMode === "simple" && !wasOnboarded ? ws.home() : ws.issues());
      }
    },
    // On failure the invitation was usually concluded on another surface
    // while it was on screen, or the join went through and a later step
    // failed; refetch both so the page reflects what the server has.
    onSettled: () => {
      queryClient.invalidateQueries({ queryKey: workspaceKeys.myInvitations() });
      queryClient.invalidateQueries({ queryKey: workspaceKeys.list() });
    },
  });

  const decline = useMutation({
    mutationFn: (invitation: Invitation) => api.declineInvitation(invitation.id),
    onSettled: () => {
      queryClient.invalidateQueries({ queryKey: workspaceKeys.myInvitations() });
    },
  });

  return { accept, decline };
}
