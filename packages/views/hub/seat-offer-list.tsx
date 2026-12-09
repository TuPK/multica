"use client";

import { useState, type ReactNode } from "react";
import { useQuery } from "@tanstack/react-query";
import { squadListOptions } from "@delegora/core/workspace/queries";
import { runtimeDisplayLabel, runtimeListOptions } from "@delegora/core/runtimes";
import { useSeatOfferList, type SeatOffer } from "@delegora/core/durable/seat-offers";
import { AlertCircle, Briefcase, Plus, RefreshCw } from "@delegora/ui/icons";
import { Button } from "@delegora/ui/components/ui/button";
import { Skeleton } from "@delegora/ui/components/ui/skeleton";
import { useT, useTimeAgo } from "../i18n";
import { CollectionPageState } from "../layout/collection-page";
import { useReachEnabled } from "../durable/reach/use-reach-enabled";
import { HubCard, HubSection, HubStatusPill } from "./hub-layout";
import { ApplySeatOfferDialog } from "./seat-offer-apply-dialog";
import { PostSeatOfferDialog } from "./seat-offer-post-dialog";

/**
 * Seat offers of this Hub org (durable spec 13.3). Owners and admins post offers and hire from an
 * open one; any member can apply to it. Both file a hire proposal for a person to decide.
 */
export function SeatOfferList({ wsId, canManage }: { wsId: string; canManage: boolean }) {
  const { t } = useT("durable");
  const timeAgo = useTimeAgo();
  const enabled = useReachEnabled();
  const offers = useSeatOfferList(wsId, "", enabled);
  const squads = useQuery(squadListOptions(wsId));
  const runtimes = useQuery(runtimeListOptions(wsId));
  const [posting, setPosting] = useState(false);
  const [filing, setFiling] = useState<{ offer: SeatOffer; mode: "apply" | "hire" } | null>(null);

  if (!enabled) return null;

  const squadName = (id: string) => squads.data?.find((s) => s.id === id)?.name ?? "";
  const runtimeName = (id: string | null) => {
    if (!id) return t(($) => $.seat_offers.runtime_unset);
    const rt = runtimes.data?.find((r) => r.id === id);
    return rt ? runtimeDisplayLabel(rt) : "";
  };

  let body: ReactNode;
  if (offers.isPending) {
    body = (
      <HubCard className="divide-y divide-surface-border">
        <div
          className="divide-y divide-surface-border"
          aria-busy="true"
          aria-label={t(($) => $.seat_offers.loading)}
        >
          {Array.from({ length: 3 }, (_, index) => (
            <div key={index} className="flex flex-col gap-2 px-4 py-4">
              <Skeleton className="h-4 w-52 max-w-full" />
              <Skeleton className="h-3.5 w-72 max-w-full" />
            </div>
          ))}
        </div>
      </HubCard>
    );
  } else if (offers.isError) {
    body = (
      <HubCard tone="dashed">
        <div
          role="alert"
          className="flex flex-col items-center justify-center gap-3 px-6 py-12 text-center"
        >
          <div className="flex size-10 items-center justify-center rounded-full bg-destructive/10 text-destructive">
            <AlertCircle className="size-5" aria-hidden="true" />
          </div>
          <p className="text-body font-medium text-foreground">{t(($) => $.seat_offers.load_error)}</p>
          <Button variant="outline" size="sm" onClick={() => void offers.refetch()}>
            <RefreshCw aria-hidden="true" />
            {t(($) => $.seat_offers.retry)}
          </Button>
        </div>
      </HubCard>
    );
  } else if (offers.data.length === 0) {
    body = (
      <HubCard tone="dashed">
        <CollectionPageState icon={Briefcase} title={t(($) => $.seat_offers.empty)} />
      </HubCard>
    );
  } else {
    body = (
      <HubCard className="overflow-hidden">
        <ul className="divide-y divide-surface-border" aria-label={t(($) => $.seat_offers.list_label)}>
          {offers.data.map((offer) => {
            const squad = squadName(offer.squad_id);
            const meta = [offer.role, offer.work_class, squad, runtimeName(offer.runtime_id)].filter(Boolean);
            const isOpen = offer.status === "open";
            return (
              <li
                key={offer.id}
                className="flex flex-col gap-3 px-4 py-4 transition-colors motion-reduce:transition-none hover:bg-surface-hover/40 sm:flex-row sm:items-center sm:justify-between sm:gap-4"
              >
                <div className="flex min-w-0 flex-1 flex-col gap-1.5">
                  <div className="flex flex-wrap items-center gap-2">
                    <span className="min-w-0 break-words text-body font-semibold text-foreground">
                      {offer.name}
                    </span>
                    <HubStatusPill
                      tone={isOpen ? "success" : "neutral"}
                      dot
                      data-status={offer.status}
                    >
                      {isOpen
                        ? t(($) => $.seat_offers.status.open)
                        : t(($) => $.seat_offers.status.closed)}
                    </HubStatusPill>
                  </div>
                  <p className="min-w-0 break-words text-label leading-relaxed text-muted-foreground">
                    {meta.join(" · ")}
                    {offer.created_at ? ` · ${t(($) => $.seat_offers.posted, { time: timeAgo(offer.created_at) })}` : ""}
                  </p>
                </div>
                {isOpen ? (
                  <div className="flex shrink-0 flex-wrap items-center gap-2">
                    <Button variant="outline" size="sm" onClick={() => setFiling({ offer, mode: "apply" })}>
                      {t(($) => $.seat_offers.apply.action)}
                    </Button>
                    {canManage ? (
                      <Button size="sm" onClick={() => setFiling({ offer, mode: "hire" })}>
                        {t(($) => $.seat_offers.hire.action)}
                      </Button>
                    ) : null}
                  </div>
                ) : null}
              </li>
            );
          })}
        </ul>
      </HubCard>
    );
  }

  return (
    <HubSection
      headingId="seat-offers-title"
      icon={Briefcase}
      title={t(($) => $.seat_offers.title)}
      description={t(($) => $.seat_offers.description)}
      count={offers.data ? offers.data.length : undefined}
      action={
        canManage ? (
          <Button size="sm" onClick={() => setPosting(true)}>
            <Plus aria-hidden="true" />
            {t(($) => $.seat_offers.post)}
          </Button>
        ) : undefined
      }
    >
      {body}
      {canManage ? (
        <PostSeatOfferDialog open={posting} onOpenChange={setPosting} wsId={wsId} />
      ) : null}
      {filing ? (
        <ApplySeatOfferDialog
          offer={filing.offer}
          mode={filing.mode}
          wsId={wsId}
          onOpenChange={(open) => {
            if (!open) setFiling(null);
          }}
        />
      ) : null}
    </HubSection>
  );
}
