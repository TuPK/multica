"use client";

import { useQuery } from "@tanstack/react-query";
import {
  reviewsOptions,
  type Review,
  type ReviewRating,
  type ReviewRecommendation,
} from "@delegora/core/governance";
import { useWorkspaceId } from "@delegora/core/hooks";
import { useWorkspacePaths, issueRouteRef } from "@delegora/core/paths";
import { useActorName } from "@delegora/core/workspace/hooks";
import { Skeleton } from "@delegora/ui/components/ui/skeleton";
import {
  BookCheck,
  Bot,
  Building2,
  Calendar,
  ExternalLink,
  Users,
  type IconComponent,
} from "@delegora/ui/icons";
import { useT } from "../i18n";
import { AppLink } from "../navigation";
import {
  GovernanceCard,
  GovernanceCountBadge,
  GovernanceStatusPill,
  GovernanceTabBody,
  type GovernanceTone,
} from "./governance-layout";
import { GovernancePlaceholder } from "./governance-placeholder";

const KNOWN_CHANGES = [
  "instruction_change",
  "skill_change",
  "charter_change",
  "autonomy_change",
  "hire",
  "retire",
  "move",
  "merge_squads",
  "unretire",
  "unmerge",
  "observe",
] as const;

type KnownChange = (typeof KNOWN_CHANGES)[number];

function knownChange(type: string): KnownChange | null {
  return (KNOWN_CHANGES as readonly string[]).includes(type) ? (type as KnownChange) : null;
}

const RATING_TONE: Record<ReviewRating, GovernanceTone> = {
  exceeds: "success",
  meets: "brand",
  below: "warning",
  at_risk: "destructive",
  unknown: "neutral",
};

const SUBJECT_ICON: Record<Review["subject_type"], IconComponent> = {
  agent: Bot,
  squad: Users,
  company: Building2,
  unknown: BookCheck,
};

/**
 * The Reviews tab (spec 4.6): the reviews the caller may read, newest first.
 * Each review shows its rating, the scorecard figures it cites (kept in its
 * narrative by the server), and each recommendation with the proposal filed for
 * it. The server decides who sees what; an empty list is the answer for a caller
 * who sees no review.
 */
export function GovernanceReviewsTab() {
  const { t } = useT("governance");
  const wsId = useWorkspaceId();
  const { getActorName } = useActorName();
  const reviews = useQuery(reviewsOptions(wsId));

  if (reviews.isPending) {
    return (
      <GovernanceTabBody>
        <div className="flex flex-col gap-4" aria-label={t(($) => $.reviews_tab.loading)} aria-busy="true">
          <Skeleton className="h-36 w-full rounded-xl" />
          <Skeleton className="h-36 w-full rounded-xl" />
        </div>
      </GovernanceTabBody>
    );
  }

  const list = reviews.data?.reviews ?? [];
  if (list.length === 0) {
    return (
      <GovernanceTabBody>
        <GovernancePlaceholder icon={BookCheck} title={t(($) => $.reviews_tab.empty)} />
      </GovernanceTabBody>
    );
  }

  const subjectName = (review: Review) =>
    review.subject_type === "agent" ? getActorName("agent", review.subject_id) : null;

  return (
    <GovernanceTabBody className="gap-5">
      {list.map((review) => {
        const SubjectIcon = SUBJECT_ICON[review.subject_type] ?? BookCheck;
        return (
          <article key={review.id}>
            <GovernanceCard className="overflow-hidden">
              <header className="flex flex-wrap items-center justify-between gap-3 border-b border-surface-border bg-muted/25 px-5 py-3.5">
                <div className="flex min-w-0 flex-wrap items-center gap-2.5">
                  <div className="flex size-7 shrink-0 items-center justify-center rounded-md bg-surface text-muted-foreground ring-1 ring-surface-border">
                    <SubjectIcon aria-hidden="true" className="size-3.5" />
                  </div>
                  <span className="min-w-0 break-words text-body font-semibold text-foreground">
                    {subjectName(review) ?? t(($) => $.reviews_tab.subject[review.subject_type])}
                  </span>
                  <span className="inline-flex items-center gap-1 text-caption tabular-nums text-muted-foreground">
                    <Calendar aria-hidden="true" className="size-3.5 shrink-0 text-faint-foreground" />
                    {t(($) => $.reviews_tab.period.month, { start: review.period_start })}
                  </span>
                </div>
                <GovernanceStatusPill tone={RATING_TONE[review.rating]} dot>
                  {t(($) => $.reviews_tab.rating[review.rating])}
                </GovernanceStatusPill>
              </header>

              <div className="px-5 py-4">
                <p className="whitespace-pre-wrap break-words text-body leading-relaxed text-foreground">
                  {review.narrative}
                </p>
              </div>

              <section className="flex flex-col gap-3 border-t border-surface-border bg-muted/15 px-5 py-4">
                <div className="flex items-center gap-2">
                  <h3 className="text-caption font-semibold uppercase tracking-wide text-muted-foreground">
                    {t(($) => $.reviews_tab.generic)}
                  </h3>
                  <GovernanceCountBadge count={review.recommendations.length} />
                </div>
                {review.recommendations.length === 0 ? (
                  <p className="text-label text-muted-foreground">{t(($) => $.reviews_tab.no_recommendations)}</p>
                ) : (
                  <ul className="flex flex-col gap-2.5">
                    {review.recommendations.map((rec, index) => (
                      <RecommendationRow key={`${review.id}-${index}`} rec={rec} />
                    ))}
                  </ul>
                )}
              </section>
            </GovernanceCard>
          </article>
        );
      })}
    </GovernanceTabBody>
  );
}

function RecommendationRow({ rec }: { rec: ReviewRecommendation }) {
  const { t } = useT("governance");
  const paths = useWorkspacePaths();
  const change = knownChange(rec.type);
  const label = change ? t(($) => $.reviews_tab.change[change]) : rec.type;

  let status: string;
  let statusTone: GovernanceTone;
  if (rec.proposal_id) {
    status = t(($) => $.reviews_tab.recommendation.filed);
    statusTone = "brand";
  } else if (rec.refused) {
    status = t(($) => $.reviews_tab.recommendation.refused);
    statusTone = "destructive";
  } else {
    status = t(($) => $.reviews_tab.recommendation.observe);
    statusTone = "neutral";
  }

  return (
    <li className="flex flex-col gap-1.5 rounded-lg border border-surface-border bg-surface p-3.5">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div className="flex flex-wrap items-center gap-2">
          <span className="text-body font-medium text-foreground">{label}</span>
          <GovernanceStatusPill tone={statusTone}>{status}</GovernanceStatusPill>
        </div>
        {rec.proposal_id && rec.proposal_issue_id ? (
          <AppLink
            href={paths.issueDetail(issueRouteRef({ id: rec.proposal_issue_id, identifier: null }))}
            className="inline-flex items-center gap-1 font-mono text-caption text-brand hover:underline"
          >
            {t(($) => $.reviews_tab.proposal, { id: rec.proposal_id.slice(0, 8) })}
            <ExternalLink aria-hidden="true" className="size-3" />
          </AppLink>
        ) : (
          rec.proposal_id && (
            <span className="font-mono text-caption text-muted-foreground">
              {t(($) => $.reviews_tab.proposal, { id: rec.proposal_id.slice(0, 8) })}
            </span>
          )
        )}
      </div>
      <p className="text-label leading-relaxed text-muted-foreground break-words">{rec.rationale}</p>
      {rec.refused ? (
        <p className="rounded-md bg-destructive/10 px-2.5 py-1.5 text-caption text-destructive break-words">
          {rec.refused}
        </p>
      ) : null}
    </li>
  );
}
