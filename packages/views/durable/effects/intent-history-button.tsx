"use client";

import { useState } from "react";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from "@delegora/ui/components/ui/dropdown-menu";
import { cn } from "@delegora/ui/lib/utils";
import { useProposalStateLabel } from "../../company/components/company-proposal-details";
import { useT } from "../../i18n";
import { BOTTOM_BAR_ITEM_CLASS } from "../../layout/bottom-bar-styles";
import { ApprovalProposalDialog } from "./approval-proposal-dialog";
import { useApprovalHistory } from "./approval-queue";
import { IntentDetailDialog } from "./intent-detail-dialog";

/**
 * The action history in the bottom bar beside Ask Delegora, on every page: the proposals and the
 * intents, newest first, with their states. Its list opens on click; choosing an item opens its
 * details (a decided one reads only). Intents appear only while durable effects is on.
 */
export function IntentHistoryButton() {
  const { t } = useT("durable");
  const { proposals, intents, ready } = useApprovalHistory();
  const proposalStateLabel = useProposalStateLabel();
  const [intentId, setIntentId] = useState<string | null>(null);
  const [proposalId, setProposalId] = useState<string | null>(null);

  const items = [
    ...proposals.map((proposal) => ({ key: `proposal-${proposal.id}`, at: proposal.created_at, proposal, intent: null })),
    ...intents.map((intent) => ({ key: `intent-${intent.id}`, at: intent.created_at, proposal: null, intent })),
  ].sort((a, b) => Date.parse(b.at) - Date.parse(a.at));
  const detail = intents.find((intent) => intent.id === intentId) ?? null;

  return (
    <>
      <DropdownMenu>
        <DropdownMenuTrigger className={cn(BOTTOM_BAR_ITEM_CLASS)}>{t(($) => $.bar.history)}</DropdownMenuTrigger>
        <DropdownMenuContent align="end" side="top" sideOffset={8} className="max-h-96 max-w-80 min-w-56 overflow-y-auto">
          {ready && items.length === 0 && (
            <DropdownMenuItem disabled>{t(($) => $.bar.history_empty)}</DropdownMenuItem>
          )}
          {items.map(({ key, proposal, intent }) =>
            proposal ? (
              <DropdownMenuItem key={key} onClick={() => setProposalId(proposal.id)}>
                <span className="min-w-0 truncate">{proposal.title}</span>
                <span className="shrink-0 text-caption text-muted-foreground">
                  {proposal.state === "pending"
                    ? t(($) => $.intent.state.pending)
                    : proposalStateLabel(proposal.state)}
                </span>
              </DropdownMenuItem>
            ) : (
              intent && (
                <DropdownMenuItem key={key} onClick={() => setIntentId(intent.id)}>
                  <span className="min-w-0 truncate">{intent.preview.title || intent.target}</span>
                  <span className="shrink-0 text-caption text-muted-foreground">
                    {t(($) => $.intent.state[intent.state])}
                  </span>
                </DropdownMenuItem>
              )
            ),
          )}
        </DropdownMenuContent>
      </DropdownMenu>
      <IntentDetailDialog intent={detail} onClose={() => setIntentId(null)} />
      <ApprovalProposalDialog proposalId={proposalId} onClose={() => setProposalId(null)} />
    </>
  );
}
