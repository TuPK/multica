"use client";

import { useQuery } from "@tanstack/react-query";
import { ArrowRight } from "@delegora/ui/icons";
import { proposalListOptions } from "@delegora/core/company";
import { useWorkspaceId } from "@delegora/core/hooks";
import { useWorkspacePaths } from "@delegora/core/paths";
import { useIsGuest } from "@delegora/core/permissions";
import { AppLink } from "../../navigation";
import { useT } from "../../i18n";

/**
 * Strip above a request that waits for the boss. A squad cites the request in a
 * pending proposal as evidence; the strip links to that decision in the company
 * queue, so the request page says what it is waiting on.
 */
export function IssueDecisionBanner({ issueId }: { issueId: string }) {
  const { t } = useT("issues");
  const wsId = useWorkspaceId();
  const paths = useWorkspacePaths();
  const guest = useIsGuest(wsId);
  const { data: pending = [] } = useQuery({
    ...proposalListOptions(wsId, { state: "pending" }),
    enabled: !guest && !!issueId,
  });
  const decision = pending.find((proposal) => proposal.cited_issue_ids.includes(issueId));
  if (!decision) return null;

  return (
    <div className="mb-4 flex items-center rounded-md border bg-muted/40 py-1 pl-3 pr-1 text-body">
      <AppLink
        href={`${paths.company()}?decision=${decision.id}`}
        className="group flex min-w-0 flex-1 items-center gap-2 py-1"
      >
        <span className="shrink-0 text-muted-foreground">{t(($) => $.decision_banner.prefix)}</span>
        <span className="truncate font-medium underline-offset-4 group-hover:underline">{decision.title}</span>
        <ArrowRight className="ml-auto h-4 w-4 shrink-0 text-muted-foreground transition-colors group-hover:text-foreground" />
      </AppLink>
    </div>
  );
}
