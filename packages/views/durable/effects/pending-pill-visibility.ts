import { inboxTabFromParam } from "../../inbox/components/inbox-view";

/**
 * Whether the floating decision pill shows on the current page. The Inbox shows the
 * decisions itself (above its detail on wide screens, in its list on narrow ones), so the
 * pill hides there. Elsewhere, and on the Inbox's other tabs and the narrow detail view, the
 * pill is the way to reach a decision that is waiting.
 */
export function pendingPillVisible({
  onInboxRoute,
  view,
  isCompact,
  hasOpenItem,
  count,
}: {
  onInboxRoute: boolean;
  view: string | null;
  isCompact: boolean;
  hasOpenItem: boolean;
  count: number;
}): boolean {
  if (count === 0) return false;
  if (!onInboxRoute) return true;
  if (inboxTabFromParam(view) !== "inbox") return true;
  return isCompact && hasOpenItem;
}
