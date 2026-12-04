"use client";

import { useIntents } from "@delegora/core/durable/intents";
import { useWorkspaceId } from "@delegora/core/hooks";
import { useWorkspacePaths } from "@delegora/core/paths";
import { useIsCompact } from "@delegora/ui/hooks/use-mobile";
import { AppLink, useNavigation } from "../../navigation";
import { useT } from "../../i18n";
import { pendingPillVisible } from "./pending-pill-visibility";
import { useEffectsEnabled } from "./use-effects-enabled";

/**
 * A pill over the bottom of every workspace page that says how many decisions wait for the
 * person, and links to the Inbox. It shows only while durable effects is on and a decision is
 * open, and it does not move the page under it.
 */
export function PendingDecisionsPill() {
  const enabled = useEffectsEnabled();
  if (!enabled) return null;
  return <PendingDecisionsPillBody />;
}

function PendingDecisionsPillBody() {
  const { t } = useT("durable");
  const wsId = useWorkspaceId();
  const wsPaths = useWorkspacePaths();
  const { pathname, searchParams } = useNavigation();
  const isCompact = useIsCompact();
  const intents = useIntents(wsId, "pending");
  const count = (intents.data ?? []).filter((intent) => intent.state === "pending").length;

  const visible = pendingPillVisible({
    onInboxRoute: pathname === wsPaths.inbox(),
    view: searchParams.get("view"),
    isCompact,
    hasOpenItem: searchParams.has("issue"),
    count,
  });
  if (!visible) return null;

  return (
    <div className="pointer-events-none fixed inset-x-0 bottom-4 z-40 flex justify-center px-4">
      <AppLink
        href={wsPaths.inbox()}
        className="pointer-events-auto flex items-center gap-3 rounded-lg border bg-popover px-4 py-2 text-body text-popover-foreground shadow-md hover:bg-accent"
      >
        <span aria-hidden className="size-2 shrink-0 rounded-full bg-warning" />
        <span>{t(($) => $.pill.waiting, { count })}</span>
        <span className="font-medium text-primary">{t(($) => $.pill.review)}</span>
      </AppLink>
    </div>
  );
}
