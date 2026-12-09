"use client";

import { useId, useState } from "react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { AlertTriangle, ExternalLink, GitBranch, Globe, Loader2 } from "@delegora/ui/icons";
import { Button } from "@delegora/ui/components/ui/button";
import { Skeleton } from "@delegora/ui/components/ui/skeleton";
import {
  hubItemMetaListOptions,
  hubUpdateCheckOptions,
  type HubItem,
  type HubItemMeta,
} from "@delegora/core/hub";
import { useT, useTimeAgo } from "../i18n";
import { safeSourceLink } from "./hub-source-meta";
import { formatHubSize } from "./hub-files";
import { HubForkDialog } from "./hub-fork-dialog";
import { HubCard, HubReadOnlyBanner, HubSection, HubStatusPill } from "./hub-layout";
import { UpdateAvailableBadge } from "./hub-update-banner";
import { HubUpdateDialog } from "./hub-update-dialog";

/**
 * The item's provenance and tracking state. Checking, updating and forking follow
 * who may edit the item; everyone else reads the state.
 */
export function HubItemSourceTab({
  wsId,
  item,
  meta,
  metaLoading,
  canEdit,
}: {
  wsId: string;
  item: HubItem;
  meta: HubItemMeta | undefined;
  metaLoading: boolean;
  canEdit: boolean;
}) {
  const { t } = useT("hub");
  const timeAgo = useTimeAgo();
  const qc = useQueryClient();
  const headingId = useId();
  // Checks run on demand. The query is never enabled automatically.
  const check = useQuery({ ...hubUpdateCheckOptions(wsId, item.kind, item.refId), enabled: false });
  const [reviewing, setReviewing] = useState(false);
  const [forking, setForking] = useState(false);

  if (metaLoading && !meta) {
    return (
      <div className="flex flex-col gap-5" aria-busy="true">
        <Skeleton className="h-44 w-full rounded-xl" />
        <Skeleton className="h-32 w-full rounded-xl" />
      </div>
    );
  }

  const sourceLabel = t(($) => $.source_types[item.source]);
  const link = item.sourceUrl ? safeSourceLink(item.sourceUrl) : null;
  const tracking = meta?.tracking ?? null;
  // A check run from this tab can find an update before the stored meta is refreshed.
  const updateAvailable = meta?.update_available === true || check.data?.update_available === true;

  const runCheck = async () => {
    await check.refetch();
    void qc.invalidateQueries({ queryKey: hubItemMetaListOptions(wsId).queryKey });
  };

  return (
    <div className="flex min-w-0 flex-col gap-6">
      <HubSection
        headingId={headingId}
        icon={Globe}
        title={t(($) => $.source_tab.provenance)}
      >
        <HubCard className="p-5">
          <dl className="grid grid-cols-1 gap-y-3 text-label sm:grid-cols-[11rem_minmax(0,1fr)] sm:gap-x-6 sm:gap-y-2.5">
            <dt className="text-muted-foreground">{t(($) => $.source_tab.source)}</dt>
            <dd className="min-w-0">
              {link ? (
                <a
                  href={link}
                  target="_blank"
                  rel="noreferrer noopener"
                  className="inline-flex max-w-full items-center gap-1.5 font-medium text-foreground outline-none transition-colors motion-reduce:transition-none hover:text-brand hover:underline focus-visible:outline-solid focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring"
                >
                  <span className="break-words">{sourceLabel}</span>
                  <ExternalLink className="size-3.5 shrink-0 text-faint-foreground" aria-hidden="true" />
                  <span className="sr-only">{t(($) => $.open_source)}</span>
                </a>
              ) : (
                <span className="font-medium text-foreground">{sourceLabel}</span>
              )}
            </dd>

            <dt className="text-muted-foreground">{t(($) => $.source_tab.source_ref)}</dt>
            <dd className="min-w-0 break-all font-mono text-caption text-foreground">
              {meta?.source_ref || t(($) => $.source_tab.no_source_ref)}
            </dd>

            <dt className="text-muted-foreground">{t(($) => $.source_tab.version)}</dt>
            <dd className="font-mono text-caption text-foreground">{meta?.latest_version || "—"}</dd>

            <dt className="text-muted-foreground">{t(($) => $.source_tab.digest)}</dt>
            <dd className="min-w-0">
              {meta?.bundle_digest ? (
                <code
                  className="rounded-sm border border-surface-border bg-muted/40 px-1.5 py-0.5 font-mono text-caption text-foreground"
                  title={meta.bundle_digest}
                >
                  {meta.bundle_digest.slice(0, 12)}
                </code>
              ) : (
                "—"
              )}
            </dd>

            <dt className="text-muted-foreground">{t(($) => $.source_tab.size)}</dt>
            <dd className="tabular-nums text-foreground">{meta ? formatHubSize(meta.size_bytes) : "—"}</dd>

            <dt className="text-muted-foreground">{t(($) => $.source_tab.files)}</dt>
            <dd className="tabular-nums text-foreground">{meta ? meta.file_count : "—"}</dd>

            <dt className="text-muted-foreground">{t(($) => $.source_tab.last_checked)}</dt>
            <dd className="tabular-nums text-foreground">
              {meta?.checked_at ? timeAgo(meta.checked_at) : t(($) => $.source_tab.never_checked)}
            </dd>
          </dl>
        </HubCard>
      </HubSection>

      <HubSection
        headingId={`${headingId}-updates`}
        icon={GitBranch}
        title={t(($) => $.source_tab.tracking)}
      >
        <HubCard className="flex flex-col gap-4 p-5">
          {tracking ? (
            <div className="flex flex-col gap-2">
              <HubStatusPill
                tone={tracking === "tracking" ? "brand" : "neutral"}
                dot={tracking === "tracking"}
                icon={tracking === "forked" ? GitBranch : undefined}
              >
                {t(($) => $.source_tab.tracking_state[tracking])}
              </HubStatusPill>
              <p className="min-w-0 break-words text-label leading-relaxed text-muted-foreground">
                {t(($) => $.source_tab.tracking_help[tracking], { source: sourceLabel })}
              </p>
            </div>
          ) : null}

          {tracking === "tracking" && meta ? (
            <>
              {meta.local_modified ? (
                <div className="flex items-start gap-2.5 rounded-xl border border-warning/40 bg-warning/15 px-3.5 py-2.5 text-caption text-foreground">
                  <AlertTriangle className="mt-0.5 size-4 shrink-0 text-warning" aria-hidden="true" />
                  <span className="min-w-0 flex-1 break-words leading-relaxed">
                    {t(($) => $.source_tab.local_edits_warning)}
                  </span>
                </div>
              ) : null}

              <div className="flex flex-wrap items-center gap-2">
                {updateAvailable ? (
                  <UpdateAvailableBadge />
                ) : (
                  <HubStatusPill tone={check.data || meta.checked_at ? "success" : "neutral"} dot>
                    {check.data || meta.checked_at
                      ? t(($) => $.source_tab.up_to_date)
                      : t(($) => $.source_tab.never_checked)}
                  </HubStatusPill>
                )}
                {canEdit ? (
                  <>
                    <Button
                      type="button"
                      variant="outline"
                      size="sm"
                      disabled={check.isFetching}
                      aria-busy={check.isFetching}
                      onClick={() => void runCheck()}
                    >
                      {check.isFetching ? <Loader2 className="animate-spin" aria-hidden="true" /> : null}
                      {check.isFetching ? t(($) => $.source_tab.checking) : t(($) => $.source_tab.check)}
                    </Button>
                    {updateAvailable ? (
                      <Button type="button" size="sm" onClick={() => setReviewing(true)}>
                        {t(($) => $.update.review)}
                      </Button>
                    ) : null}
                    <Button type="button" variant="outline" size="sm" onClick={() => setForking(true)}>
                      {t(($) => $.fork.action)}
                    </Button>
                  </>
                ) : null}
              </div>

              {/* The badge or the "up to date" text carries the result; this line only reports a failed check. */}
              <p role="status" className="text-caption text-destructive empty:hidden">
                {check.isError ? t(($) => $.update.check_failed) : null}
              </p>

              {canEdit ? null : (
                <HubReadOnlyBanner>{t(($) => $.source_tab.read_only)}</HubReadOnlyBanner>
              )}

              {canEdit ? (
                <>
                  <HubUpdateDialog
                    wsId={wsId}
                    kind={item.kind}
                    refId={item.refId}
                    name={item.name}
                    open={reviewing}
                    onClose={() => setReviewing(false)}
                  />
                  <HubForkDialog
                    wsId={wsId}
                    kind={item.kind}
                    refId={item.refId}
                    name={item.name}
                    sourceName={sourceLabel}
                    open={forking}
                    onClose={() => setForking(false)}
                  />
                </>
              ) : null}
            </>
          ) : null}
        </HubCard>
      </HubSection>
    </div>
  );
}
