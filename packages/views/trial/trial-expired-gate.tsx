"use client";

import { useEffect, useState } from "react";
import { toast } from "sonner";
import { useAuthStore } from "@delegora/core/auth";
import { completeOnboardingAfterTrialExpiry } from "@delegora/core/onboarding";
import { paths, useCurrentWorkspace, useWorkspaceSlug } from "@delegora/core/paths";
import type { Workspace } from "@delegora/core/types";
import { Button } from "@delegora/ui/components/ui/button";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@delegora/ui/components/ui/dialog";
import { useLogout } from "../auth/use-logout";
import { useNavigation } from "../navigation";
import { useT } from "../i18n";
import { BillingTab } from "../settings/components/billing-tab";
import { StepWorkspace } from "../onboarding/steps/step-workspace";

/** How often an expired account re-reads its profile, so the popup closes once a paid plan is active. */
export const TRIAL_RECHECK_MS = 30_000;

interface TrialExpiredGateProps {
  /**
   * True while a shell overlay that already creates a workspace is open (desktop's
   * window overlay). The popup then stays out of its way and the overlay's own
   * create step runs; the popup returns once a workspace is open.
   */
  overlayOpen?: boolean;
}

/**
 * Blocking popup for an account whose trial ended with no paid plan (server:
 * user.trial_expired). It cannot be dismissed. With a workspace open it shows the
 * workspace billing tab, so the plan can be bought here. With none open it shows
 * the create-workspace step. After that workspace is created, the account's
 * onboarding is marked done (its questionnaire cannot run while the account is
 * refused, and workspace routes send an un-onboarded account to /onboarding),
 * then the billing tab of the workspace opens. The popup closes on the next profile read after a paid plan
 * is active. The server refuses the account's other requests in the same state.
 */
export function TrialExpiredGate({ overlayOpen = false }: TrialExpiredGateProps) {
  // The user object is a stable store reference; the flag is read at render.
  const user = useAuthStore((s) => s.user);
  const expired = user?.trial_expired === true;
  const refreshMe = useAuthStore((s) => s.refreshMe);

  useEffect(() => {
    if (!expired) return;
    const timer = setInterval(() => {
      // A failed read leaves the popup up; the next tick tries again.
      refreshMe().catch(() => {});
    }, TRIAL_RECHECK_MS);
    return () => clearInterval(timer);
  }, [expired, refreshMe]);

  if (!expired) return null;
  return <TrialExpiredPopup overlayOpen={overlayOpen} />;
}

function TrialExpiredPopup({ overlayOpen }: { overlayOpen: boolean }) {
  const slug = useWorkspaceSlug();
  if (!slug && overlayOpen) return null;
  return (
    <Dialog open onOpenChange={() => {}} disablePointerDismissal>
      <DialogContent
        showCloseButton={false}
        className="max-h-[85%] max-w-5xl overflow-y-auto sm:max-w-5xl"
        onKeyDown={(event) => {
          if (event.key === "Escape") event.preventDefault();
        }}
      >
        {slug ? <UpgradeBody /> : <CreateWorkspaceBody />}
      </DialogContent>
    </Dialog>
  );
}

/** The workspace is open: show the plan choice for it. */
function UpgradeBody() {
  const { t } = useT("billing");
  const logout = useLogout();
  const workspace = useCurrentWorkspace();
  return (
    <>
      <DialogHeader>
        <DialogTitle>{t(($) => $.trial_expired.title)}</DialogTitle>
        <DialogDescription>{t(($) => $.trial_expired.description)}</DialogDescription>
      </DialogHeader>
      {workspace ? <BillingTab /> : null}
      <DialogFooter>
        <SignOutButton onSignOut={logout} />
      </DialogFooter>
    </>
  );
}

/**
 * No workspace is open: the account has nothing to buy a plan for yet. The
 * create step is the existing onboarding one. Its new workspace completes the
 * account's onboarding and opens the billing tab, where the plan is chosen.
 * If the completion fails after the workspace was created, the step offers that
 * workspace to open again instead of a second create.
 */
function CreateWorkspaceBody() {
  const { t } = useT("billing");
  const logout = useLogout();
  const navigation = useNavigation();
  const [created, setCreated] = useState<Workspace | null>(null);

  const openBilling = async (workspace: Workspace) => {
    try {
      await completeOnboardingAfterTrialExpiry(workspace.id);
    } catch {
      setCreated(workspace);
      toast.error(t(($) => $.trial_expired.create_complete_failed));
      return;
    }
    navigation.push(`${paths.workspace(workspace.slug).settings()}?tab=billing`);
  };

  return (
    <>
      <DialogHeader>
        <DialogTitle>{t(($) => $.trial_expired.create_title)}</DialogTitle>
        <DialogDescription>{t(($) => $.trial_expired.create_description)}</DialogDescription>
      </DialogHeader>
      <StepWorkspace existing={created} onCreated={openBilling} />
      <DialogFooter>
        <SignOutButton onSignOut={logout} />
      </DialogFooter>
    </>
  );
}

function SignOutButton({ onSignOut }: { onSignOut: () => void }) {
  const { t } = useT("billing");
  return (
    <Button variant="outline" onClick={() => onSignOut()}>
      {t(($) => $.trial_expired.sign_out)}
    </Button>
  );
}
