"use client";

import { decisionPopupWanted, groupIntents, useDecisionPopupStore } from "@delegora/core/durable/intents";
import { Dialog, DialogContent, DialogHeader, DialogTitle } from "@delegora/ui/components/ui/dialog";
import { CompanyProposalApprovalCard } from "../../company/components/company-proposal-approval-card";
import { useT } from "../../i18n";
import { useWaitingApprovals } from "./approval-queue";
import { IntentBatchCard } from "./intent-batch-card";
import { IntentCard } from "./intent-card";

/**
 * The approvals waiting for a person, in a popup over whatever page is open: the proposals the
 * boss has to decide and the decisions agents asked for (durable spec 5.5). It opens when an
 * approval waits that the person has not closed the popup on. Closing it (X, a click outside,
 * Escape) leaves them in the bottom bar's button, and the popup opens again only when a new
 * approval arrives.
 */
export function PendingDecisionsDialog() {
  const { t } = useT("durable");
  const { proposals, intents } = useWaitingApprovals();
  const dismissedIds = useDecisionPopupStore((s) => s.dismissedIds);
  const dismissAll = useDecisionPopupStore((s) => s.dismissAll);
  const waitingIds = [...proposals.map((proposal) => proposal.id), ...intents.map((intent) => intent.id)];
  const groups = groupIntents(intents);
  const open = waitingIds.length > 0 && decisionPopupWanted(waitingIds, dismissedIds);

  return (
    <Dialog
      open={open}
      onOpenChange={(next) => {
        if (!next) dismissAll(waitingIds);
      }}
    >
      <DialogContent className="max-h-[85%] overflow-y-auto sm:max-w-xl">
        <DialogHeader>
          <DialogTitle>{t(($) => $.intent.title)}</DialogTitle>
        </DialogHeader>
        {proposals.map((proposal) => (
          <CompanyProposalApprovalCard key={`proposal-${proposal.id}`} proposal={proposal} />
        ))}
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
