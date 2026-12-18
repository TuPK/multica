"use client";

import { useQuery } from "@tanstack/react-query";
import { proposalListOptions, type Proposal } from "@delegora/core/company";
import { useWorkspaceId } from "@delegora/core/hooks";
import type { Squad } from "@delegora/core/types";
import { squadListOptions } from "@delegora/core/workspace/queries";
import { CompanyDecisionsDialog } from "../../company/components/company-decisions-dialog";
import { useCompanyAdmin } from "../../company/lib/use-company-admin";

const EMPTY_PROPOSALS: Proposal[] = [];
const EMPTY_SQUADS: Squad[] = [];

/**
 * The decision dialog of one proposal, opened from the approval buttons on any page. It is given
 * the whole proposal list, so a decided proposal opens read only, as in the company page.
 */
export function ApprovalProposalDialog({
  proposalId,
  onClose,
}: {
  proposalId: string | null;
  onClose: () => void;
}) {
  const wsId = useWorkspaceId();
  const canDecide = useCompanyAdmin();
  const { data: proposals = EMPTY_PROPOSALS } = useQuery({ ...proposalListOptions(wsId), enabled: !!wsId });
  const { data: squads = EMPTY_SQUADS } = useQuery(squadListOptions(wsId));
  return (
    <CompanyDecisionsDialog
      open={proposalId !== null}
      proposals={proposals}
      squads={squads}
      canDecide={canDecide}
      focusId={proposalId}
      onClose={onClose}
    />
  );
}
