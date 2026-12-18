"use client";

import { useState } from "react";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from "@delegora/ui/components/ui/dropdown-menu";
import { cn } from "@delegora/ui/lib/utils";
import { CompanyProposalKindLabel } from "../../company/components/company-proposal-details";
import { useT } from "../../i18n";
import { BOTTOM_BAR_ITEM_CLASS } from "../../layout/bottom-bar-styles";
import { ApprovalProposalDialog } from "./approval-proposal-dialog";
import { useWaitingApprovals } from "./approval-queue";
import { IntentDetailDialog } from "./intent-detail-dialog";

/**
 * The count of approvals waiting for the person, in the bottom bar beside Ask Delegora, on every
 * page. Its list opens on click: a proposal opens its decision, and an intent opens its details
 * to approve or reject it. Renders nothing while no approval waits.
 */
export function PendingDecisionsButton() {
  const { t } = useT("durable");
  const { proposals, intents } = useWaitingApprovals();
  const [intentId, setIntentId] = useState<string | null>(null);
  const [proposalId, setProposalId] = useState<string | null>(null);
  const total = proposals.length + intents.length;
  if (total === 0) return null;

  const detail = intents.find((intent) => intent.id === intentId) ?? null;
  const label = t(($) => $.bar.waiting, { count: total });

  return (
    <>
      <DropdownMenu>
        <DropdownMenuTrigger aria-label={label} className={cn(BOTTOM_BAR_ITEM_CLASS, "text-foreground")}>
          <span aria-hidden className="size-2 shrink-0 rounded-full bg-warning" />
          {label}
        </DropdownMenuTrigger>
        <DropdownMenuContent align="end" side="top" sideOffset={8} className="max-w-80 min-w-56">
          {proposals.map((proposal) => (
            <DropdownMenuItem key={`proposal-${proposal.id}`} onClick={() => setProposalId(proposal.id)}>
              <span className="min-w-0 truncate">{proposal.title}</span>
              <CompanyProposalKindLabel kind={proposal.kind} />
            </DropdownMenuItem>
          ))}
          {intents.map((intent) => (
            <DropdownMenuItem key={`intent-${intent.id}`} onClick={() => setIntentId(intent.id)}>
              <span className="min-w-0 truncate">{intent.preview.title || intent.target}</span>
              <span className="shrink-0 text-caption text-muted-foreground">
                {t(($) => $.intent.kind[intent.preview.kind])}
              </span>
            </DropdownMenuItem>
          ))}
        </DropdownMenuContent>
      </DropdownMenu>
      <IntentDetailDialog intent={detail} onClose={() => setIntentId(null)} />
      <ApprovalProposalDialog proposalId={proposalId} onClose={() => setProposalId(null)} />
    </>
  );
}
