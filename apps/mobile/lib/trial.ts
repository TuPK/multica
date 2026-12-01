/** How often an expired account re-reads its profile, so the popup closes once a paid plan is active. */
export const TRIAL_RECHECK_MS = 30_000;

/** True when the server reports the account's trial as ended with no paid plan (user.trial_expired). */
export function isTrialExpired(user: { trial_expired?: boolean } | null): boolean {
  return user?.trial_expired === true;
}

/**
 * Where the popup sends the account to buy a plan. Mobile has no plan-purchase
 * screen, so the choice happens on the web: the workspace's billing tab, or the
 * web create-workspace page when no workspace is open. Null when the web URL is
 * not configured, so the popup offers no link it cannot follow.
 */
export function trialWebUrl(webUrl: string | undefined, workspaceSlug: string | null): string | null {
  if (!webUrl) return null;
  const base = webUrl.replace(/\/+$/, "");
  if (!workspaceSlug) return `${base}/workspaces/new`;
  return `${base}/${encodeURIComponent(workspaceSlug)}/settings?tab=billing`;
}
