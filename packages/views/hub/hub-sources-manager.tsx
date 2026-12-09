"use client";

import { useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { toast } from "sonner";
import { ExternalLink, Globe, Pencil, Plus, Trash2 } from "@delegora/ui/icons";
import { Button } from "@delegora/ui/components/ui/button";
import { Skeleton } from "@delegora/ui/components/ui/skeleton";
import { Switch } from "@delegora/ui/components/ui/switch";
import { cn } from "@delegora/ui/lib/utils";
import { hubSourcesOptions, useUpdateHubSource, type HubSource } from "@delegora/core/hub";
import { useT, useTimeAgo } from "../i18n";
import { CollectionPageState } from "../layout/collection-page";
import { errorMessage } from "./hub-import-request";
import {
  HubCard,
  HubReadOnlyBanner,
  HubSection,
  HubStatusPill,
  HubTabBody,
  type HubTone,
} from "./hub-layout";
import { HubSourceDeleteDialog, HubSourceFormDialog } from "./hub-source-dialogs";
import { isKnownSourceType, safeSourceLink, syncStatusKind, type SyncStatusKind } from "./hub-source-meta";
import { SyncSourceButton } from "./hub-source-sync-button";
import { useAutoSyncLabel } from "./hub-source-sync";

function syncTone(status: SyncStatusKind): HubTone {
  switch (status) {
    case "ok":
      return "success";
    case "syncing":
      return "warning";
    case "error":
      return "destructive";
    default:
      return "neutral";
  }
}

/** Sources table on the Hub's Sources tab. Only admins and owners can change anything. */
export function HubSourcesManager({ wsId, canManage }: { wsId: string; canManage: boolean }) {
  const { t } = useT("hub");
  const query = useQuery(hubSourcesOptions(wsId));
  // null: closed; "new": add; a source: edit.
  const [editing, setEditing] = useState<HubSource | "new" | null>(null);
  const [removing, setRemoving] = useState<HubSource | null>(null);

  if (query.isError) {
    return (
      <HubTabBody>
        <HubCard tone="dashed">
          <CollectionPageState
            icon={Globe}
            tone="destructive"
            title={t(($) => $.sources.load_error)}
            actions={
              <Button variant="outline" size="sm" onClick={() => void query.refetch()}>
                {t(($) => $.retry)}
              </Button>
            }
          />
        </HubCard>
      </HubTabBody>
    );
  }

  if (query.isLoading) {
    return (
      <HubTabBody>
        <HubCard className="overflow-hidden">
          <div
            className="divide-y divide-surface-border"
            aria-busy="true"
            aria-label={t(($) => $.sources.loading)}
          >
            {Array.from({ length: 3 }, (_, index) => (
              <div key={index} className="flex items-center justify-between gap-4 px-4 py-3.5">
                <div className="flex min-w-0 flex-1 flex-col gap-2">
                  <Skeleton className="h-4 w-44 max-w-full" />
                  <Skeleton className="h-3.5 w-64 max-w-full" />
                </div>
                <Skeleton className="h-6 w-20 shrink-0 rounded-md" />
              </div>
            ))}
          </div>
        </HubCard>
      </HubTabBody>
    );
  }

  const rows = query.data ?? [];
  const addButton = canManage ? (
    <Button size="sm" onClick={() => setEditing("new")}>
      <Plus aria-hidden="true" />
      {t(($) => $.sources.add)}
    </Button>
  ) : null;

  return (
    <HubTabBody>
      {!canManage ? (
        <HubReadOnlyBanner>{t(($) => $.sources.read_only)}</HubReadOnlyBanner>
      ) : null}

      {rows.length === 0 ? (
        <HubCard tone="dashed">
          <CollectionPageState
            icon={Globe}
            title={t(($) => $.sources.empty_title)}
            actions={addButton ?? undefined}
          />
        </HubCard>
      ) : (
        <HubSection
          icon={Globe}
          title={t(($) => $.tabs.sources)}
          count={rows.length}
          action={addButton ?? undefined}
        >
          <HubCard className="overflow-hidden">
            <table className="w-full text-label max-md:block">
              <thead className="border-b border-surface-border bg-muted/35 text-left text-caption text-muted-foreground max-md:hidden">
                <tr>
                  <th className="py-2.5 pl-4 pr-3 font-medium">{t(($) => $.sources.columns.name)}</th>
                  <th className="w-32 py-2.5 pr-3 font-medium">{t(($) => $.sources.columns.type)}</th>
                  <th className="w-20 py-2.5 pr-3 text-right font-medium">{t(($) => $.sources.columns.items)}</th>
                  <th className="w-64 py-2.5 pr-3 font-medium">{t(($) => $.sources.columns.last_sync)}</th>
                  <th className="w-24 py-2.5 pr-3 font-medium">{t(($) => $.sources.columns.enabled)}</th>
                  {canManage ? (
                    <th className="w-28 py-2.5 pr-4 font-medium" aria-label={t(($) => $.sources.columns.actions)} />
                  ) : null}
                </tr>
              </thead>
              <tbody className="divide-y divide-surface-border max-md:block">
                {rows.map((source) => (
                  <SourceRow
                    key={source.id}
                    wsId={wsId}
                    source={source}
                    canManage={canManage}
                    onEdit={() => setEditing(source)}
                    onRemove={() => setRemoving(source)}
                  />
                ))}
              </tbody>
            </table>
          </HubCard>
        </HubSection>
      )}

      <HubSourceFormDialog
        wsId={wsId}
        source={editing === "new" || editing === null ? null : editing}
        open={editing !== null}
        onClose={() => setEditing(null)}
      />
      <HubSourceDeleteDialog wsId={wsId} source={removing} onClose={() => setRemoving(null)} />
    </HubTabBody>
  );
}

function SourceRow({
  wsId,
  source,
  canManage,
  onEdit,
  onRemove,
}: {
  wsId: string;
  source: HubSource;
  canManage: boolean;
  onEdit: () => void;
  onRemove: () => void;
}) {
  const { t } = useT("hub");
  const timeAgo = useTimeAgo();
  const update = useUpdateHubSource();
  const scheduleLabel = useAutoSyncLabel();
  const typeLabel = isKnownSourceType(source.type)
    ? t(($) => $.source_types[source.type])
    : source.type;
  const link = source.url ? safeSourceLink(source.url) : null;
  const status = syncStatusKind(source);
  // The scheduler only runs enabled sources, so a disabled one says it is paused.
  const schedule =
    source.auto_sync_interval_sec === 0 || source.enabled
      ? t(($) => $.sync.auto, { interval: scheduleLabel(source.auto_sync_interval_sec) })
      : t(($) => $.sync.auto_paused, { interval: scheduleLabel(source.auto_sync_interval_sec) });

  const toggle = async (enabled: boolean) => {
    try {
      await update.mutateAsync({ wsId, id: source.id, enabled });
    } catch (err) {
      toast.error(errorMessage(err, t(($) => $.sources.toggle_failed)));
    }
  };

  return (
    <tr
      role="row"
      className="align-top transition-colors motion-reduce:transition-none hover:bg-surface-hover/40 max-md:flex max-md:flex-col max-md:gap-2.5 max-md:p-4"
    >
      <td className="min-w-0 py-3.5 pl-4 pr-3 max-md:block max-md:p-0">
        <div className="flex min-w-0 flex-col gap-1">
          <span className="break-words text-body font-medium text-foreground">{source.name}</span>
          {link ? (
            <a
              href={link}
              target="_blank"
              rel="noreferrer noopener"
              className="inline-flex max-w-full items-center gap-1 break-all text-caption text-muted-foreground outline-none transition-colors motion-reduce:transition-none hover:text-foreground hover:underline focus-visible:outline-solid focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring"
            >
              <span>{source.url}</span>
              <ExternalLink className="size-3 shrink-0 text-faint-foreground" aria-hidden="true" />
              <span className="sr-only">{t(($) => $.open_source)}</span>
            </a>
          ) : (
            <span className="break-all text-caption text-muted-foreground">
              {source.url || t(($) => $.sources.no_url)}
            </span>
          )}
        </div>
      </td>

      <td className="py-3.5 pr-3 max-md:block max-md:p-0">
        <HubStatusPill tone="neutral">{typeLabel}</HubStatusPill>
      </td>

      <td className="py-3.5 pr-3 text-right tabular-nums max-md:flex max-md:items-center max-md:gap-1.5 max-md:p-0 max-md:text-left">
        <span className="text-caption text-muted-foreground md:hidden">
          {t(($) => $.sources.columns.items)}
        </span>
        <span className="font-medium text-foreground">{source.item_count}</span>
      </td>

      <td className="min-w-0 py-3.5 pr-3 max-md:block max-md:p-0">
        <div className="flex min-w-0 flex-col gap-1">
          <div className="flex flex-wrap items-center gap-1.5">
            <HubStatusPill
              tone={syncTone(status)}
              dot
              className={cn(status === "syncing" && "[&>span:first-child]:animate-pulse [&>span:first-child]:motion-reduce:animate-none")}
            >
              {t(($) => $.sources.sync[status])}
            </HubStatusPill>
            {source.last_sync_at ? (
              <span className="text-caption tabular-nums text-muted-foreground">
                {timeAgo(source.last_sync_at)}
              </span>
            ) : null}
          </div>
          {status === "error" && source.last_sync_error ? (
            <p className="min-w-0 break-words text-caption text-destructive">
              {source.last_sync_error}
            </p>
          ) : null}
          <p className="min-w-0 break-words text-caption text-muted-foreground">{schedule}</p>
        </div>
      </td>

      <td className="py-3.5 pr-3 max-md:flex max-md:items-center max-md:justify-between max-md:border-t max-md:border-surface-border max-md:p-0 max-md:pt-2.5">
        {canManage ? (
          <>
            <span className="text-caption font-medium text-muted-foreground md:hidden">
              {t(($) => $.sources.columns.enabled)}
            </span>
            <Switch
              checked={source.enabled}
              disabled={update.isPending}
              onCheckedChange={(checked) => void toggle(checked)}
              aria-label={t(($) => $.sources.toggle_aria, { name: source.name })}
            />
          </>
        ) : (
          <HubStatusPill tone={source.enabled ? "success" : "neutral"} dot>
            {source.enabled ? t(($) => $.sources.enabled) : t(($) => $.sources.disabled)}
          </HubStatusPill>
        )}
      </td>

      {canManage ? (
        <td className="py-3.5 pr-4 max-md:flex max-md:items-center max-md:justify-end max-md:p-0">
          <div className="flex items-center justify-end gap-1">
            <SyncSourceButton wsId={wsId} source={source} />
            <Button
              variant="ghost"
              size="icon-xs"
              aria-label={t(($) => $.sources.edit_aria, { name: source.name })}
              onClick={onEdit}
            >
              <Pencil aria-hidden="true" />
            </Button>
            <Button
              variant="ghost"
              size="icon-xs"
              aria-label={t(($) => $.sources.remove_aria, { name: source.name })}
              onClick={onRemove}
            >
              <Trash2 aria-hidden="true" />
            </Button>
          </div>
        </td>
      ) : null}
    </tr>
  );
}
