"use client";

import { useQuery } from "@tanstack/react-query";
import type { Proposal } from "@delegora/core/company";
import { useWorkspaceId } from "@delegora/core/hooks";
import { squadListOptions } from "@delegora/core/workspace/queries";
import { useT } from "../../i18n";
import { CompanyProposalDecision } from "./company-proposal-decision";
import { CompanyProposalKindLabel, CompanyProposalKindSummary } from "./company-proposal-details";
import { PublishProposalSummary } from "./publish-proposal-view";

/**
 * A proposal the boss has to decide, as a card in the approval popup: what it asks, then the
 * decision controls, so it is settled without opening the company page.
 */
export function CompanyProposalApprovalCard({ proposal }: { proposal: Proposal }) {
  const { t } = useT("issues");
  const wsId = useWorkspaceId();
  const { data: squads = [] } = useQuery(squadListOptions(wsId));
  const from = squads.find((squad) => squad.id === proposal.squad_id);
  const handoff = squads.find((squad) => squad.id === proposal.handoff_squad_id);

  return (
    <article className="flex flex-col rounded-lg border bg-card">
      <div className="flex flex-col gap-3 p-4">
        <header className="flex flex-wrap items-center gap-x-2 gap-y-1 text-caption text-muted-foreground">
          {proposal.issue_identifier ? <span>{proposal.issue_identifier}</span> : null}
          {from ? <span>{t(($) => $.company.decision_from, { name: from.name })}</span> : null}
          {proposal.urgent ? (
            <span className="font-medium text-destructive">{t(($) => $.company.decision_urgent)}</span>
          ) : null}
          <CompanyProposalKindLabel kind={proposal.kind} />
        </header>
        <h3 className="text-heading">{proposal.title}</h3>
        {proposal.kind === "publish" ? (
          <PublishProposalSummary proposal={proposal} />
        ) : (
          <CompanyProposalKindSummary proposal={proposal} />
        )}
      </div>
      <CompanyProposalDecision
        proposal={proposal}
        handoffName={handoff?.name ?? null}
        canDecide
        className="border-t-0 px-4 pt-0 pb-4"
      />
    </article>
  );
}
