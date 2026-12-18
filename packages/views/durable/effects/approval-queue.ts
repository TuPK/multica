"use client";

import { useQuery } from "@tanstack/react-query";
import { proposalListOptions, type Proposal } from "@delegora/core/company";
import { intentListOptions, type Intent } from "@delegora/core/durable/intents";
import { useWorkspaceId } from "@delegora/core/hooks";
import { useDecisionQueue } from "../../company/lib/decision-queue";
import { useCompanyAdmin } from "../../company/lib/use-company-admin";
import { useEffectsEnabled } from "./use-effects-enabled";

const EMPTY_PROPOSALS: Proposal[] = [];
const EMPTY_INTENTS: Intent[] = [];

/**
 * The approvals waiting for the person, on every page: the proposals the boss has to decide (not
 * put aside) and the intents an agent asked to run (durable effects). Only an owner or admin can
 * decide a proposal, so the others are not asked for them.
 */
export function useWaitingApprovals(): { proposals: Proposal[]; intents: Intent[] } {
  const wsId = useWorkspaceId();
  const canDecide = useCompanyAdmin();
  const effectsOn = useEffectsEnabled();
  const pendingProposals = useQuery({
    ...proposalListOptions(wsId, { state: "pending" }),
    enabled: !!wsId && canDecide,
  });
  const pendingIntents = useQuery({ ...intentListOptions(wsId, "pending"), enabled: !!wsId && effectsOn });
  const { needsDecision } = useDecisionQueue(pendingProposals.data ?? EMPTY_PROPOSALS);
  return { proposals: needsDecision, intents: pendingIntents.data ?? EMPTY_INTENTS };
}

/**
 * The approval history: every proposal in any state, and every intent when durable effects is on,
 * so a decided approval stays findable after it leaves the waiting list. `ready` is false until
 * the lists have loaded, so an empty history is not shown while it is still loading.
 */
export function useApprovalHistory(): {
  proposals: Proposal[];
  intents: Intent[];
  ready: boolean;
} {
  const wsId = useWorkspaceId();
  const effectsOn = useEffectsEnabled();
  const allProposals = useQuery({ ...proposalListOptions(wsId), enabled: !!wsId });
  const allIntents = useQuery({ ...intentListOptions(wsId, ""), enabled: !!wsId && effectsOn });
  return {
    proposals: allProposals.data ?? EMPTY_PROPOSALS,
    intents: allIntents.data ?? EMPTY_INTENTS,
    ready: allProposals.isSuccess && (!effectsOn || allIntents.isSuccess),
  };
}
