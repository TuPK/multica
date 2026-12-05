"use client";

import {
  decisionPopupWanted,
  groupIntents,
  useDecisionPopupStore,
  useIntents,
} from "@delegora/core/durable/intents";
import { useWorkspaceId } from "@delegora/core/hooks";
import { Dialog, DialogContent, DialogHeader, DialogTitle } from "@delegora/ui/components/ui/dialog";
import { useT } from "../../i18n";
import { IntentBatchCard } from "./intent-batch-card";
import { IntentCard } from "./intent-card";
import { useEffectsEnabled } from "./use-effects-enabled";

/**
 * The decisions waiting for a person, in a popup over the page (durable spec 5.5). It opens when
 * a decision waits that the person has not closed the popup on. Closing it (X, a click outside,
 * Escape) leaves the decisions in the bottom bar's button, and the popup opens again only when a
 * new decision arrives. Renders nothing while durable effects is off.
 */
export function PendingDecisionsDialog() {
  const enabled = useEffectsEnabled();
  if (!enabled) return null;
  return <PendingDecisionsPopup />;
}

function PendingDecisionsPopup() {
  const { t } = useT("durable");
  const wsId = useWorkspaceId();
  const intents = useIntents(wsId, "pending");
  const dismissedIds = useDecisionPopupStore((s) => s.dismissedIds);
  const dismissAll = useDecisionPopupStore((s) => s.dismissAll);
  const pending = intents.data ?? [];
  const pendingIds = pending.map((intent) => intent.id);
  const groups = groupIntents(pending);
  const open = groups.length > 0 && decisionPopupWanted(pendingIds, dismissedIds);

  return (
    <Dialog
      open={open}
      onOpenChange={(next) => {
        if (!next) dismissAll(pendingIds);
      }}
    >
      <DialogContent className="max-h-[85vh] overflow-y-auto sm:max-w-xl">
        <DialogHeader>
          <DialogTitle>{t(($) => $.intent.title)}</DialogTitle>
        </DialogHeader>
        {groups.map((group) =>
          group.kind === "batch" ? (
            <IntentBatchCard key={`batch-${group.key}`} intents={group.intents} />
          ) : (
            <IntentCard key={group.intent.id} intent={group.intent} />
          ),
        )}
      </DialogContent>
    </Dialog>
  );
}
