"use client";

import { useState, type ReactNode } from "react";
import { useQuery } from "@tanstack/react-query";
import { squadListOptions } from "@delegora/core/workspace/queries";
import { runtimeDisplayLabel, runtimeListOptions } from "@delegora/core/runtimes";
import { useSeatOfferList, type SeatOffer } from "@delegora/core/durable/seat-offers";
import { Plus, RefreshCw } from "@delegora/ui/icons";
import { Badge } from "@delegora/ui/components/ui/badge";
import { Button } from "@delegora/ui/components/ui/button";
import { cn } from "@delegora/ui/lib/utils";
import { useT, useTimeAgo } from "../i18n";
import { useReachEnabled } from "../durable/reach/use-reach-enabled";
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
    body = <p className="py-6 text-caption text-muted-foreground">{t(($) => $.seat_offers.loading)}</p>;
  } else if (offers.isError) {
    body = (
      <div role="alert" className="flex items-center gap-3 py-6 text-caption text-destructive">
        <span>{t(($) => $.seat_offers.load_error)}</span>
        <Button variant="outline" size="sm" onClick={() => void offers.refetch()}>
          <RefreshCw aria-hidden="true" />
          {t(($) => $.seat_offers.retry)}
        </Button>
      </div>
    );
  } else if (offers.data.length === 0) {
    body = <p className="py-6 text-caption text-muted-foreground">{t(($) => $.seat_offers.empty)}</p>;
  } else {
    body = (
      <ul className="divide-y" aria-label={t(($) => $.seat_offers.list_label)}>
        {offers.data.map((offer) => {
          const squad = squadName(offer.squad_id);
          const meta = [offer.role, offer.work_class, squad, runtimeName(offer.runtime_id)].filter(Boolean);
          return (
            <li key={offer.id} className="flex flex-wrap items-center gap-x-4 gap-y-2 py-3">
              <div className="min-w-0 flex-1">
                <div className="flex flex-wrap items-center gap-2">
                  <span className="truncate font-medium text-label">{offer.name}</span>
                  <Badge
                    variant="outline"
                    data-status={offer.status}
                    className={cn(offer.status === "open" ? "text-success" : "text-muted-foreground")}
                  >
                    {offer.status === "open"
                      ? t(($) => $.seat_offers.status.open)
                      : t(($) => $.seat_offers.status.closed)}
                  </Badge>
                </div>
                <p className="mt-0.5 truncate text-caption text-muted-foreground">
                  {meta.join(" · ")}
                  {offer.created_at ? ` · ${t(($) => $.seat_offers.posted, { time: timeAgo(offer.created_at) })}` : ""}
                </p>
              </div>
              {offer.status === "open" ? (
                <div className="flex items-center gap-2">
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
    );
  }

  return (
    <section className="flex flex-col gap-3" aria-labelledby="seat-offers-title">
      <header className="flex flex-wrap items-start justify-between gap-3">
        <div className="min-w-0">
          <h2 id="seat-offers-title" className="font-medium text-label">
            {t(($) => $.seat_offers.title)}
          </h2>
          <p className="text-caption text-muted-foreground">{t(($) => $.seat_offers.description)}</p>
        </div>
        {canManage ? (
          <Button size="sm" onClick={() => setPosting(true)}>
            <Plus aria-hidden="true" />
            {t(($) => $.seat_offers.post)}
          </Button>
        ) : null}
      </header>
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
    </section>
  );
}
