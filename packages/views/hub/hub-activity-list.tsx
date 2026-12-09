"use client";

import { useMemo } from "react";
import { useInfiniteQuery } from "@tanstack/react-query";
import {
  Activity,
  ArrowUpCircle,
  Clock,
  Download,
  FileText,
  GitBranch,
  Globe,
  Package,
  RefreshCw,
  Trash2,
} from "@delegora/ui/icons";
import { Button } from "@delegora/ui/components/ui/button";
import { Skeleton } from "@delegora/ui/components/ui/skeleton";
import { cn } from "@delegora/ui/lib/utils";
import { hubActivityInfiniteOptions, type HubActivityEntry, type HubActivityFilter } from "@delegora/core/hub";
import { useT, useTimeAgo } from "../i18n";
import { CollectionPageState } from "../layout/collection-page";
import {
  hubActivityActionKey,
  hubActivityFacts,
  type HubActivityActionKey,
  type HubActivityFact,
} from "./hub-activity-format";
import { HubCard } from "./hub-layout";

/**
 * Hub activity, newest first. The item page passes a filter; the Hub's Activity tab
 * passes none and shows which item each entry belongs to.
 */
export function HubActivityList({
  wsId,
  filter,
  showItem = false,
}: {
  wsId: string;
  filter?: HubActivityFilter;
  showItem?: boolean;
}) {
  const { t } = useT("hub");
  const query = useInfiniteQuery(hubActivityInfiniteOptions(wsId, filter));
  const entries = useMemo(
    () => query.data?.pages.flatMap((page) => page.entries) ?? [],
    [query.data],
  );

  if (query.isPending) {
    return (
      <HubCard className="overflow-hidden">
        <div
          className="divide-y divide-surface-border"
          aria-busy="true"
          aria-label={t(($) => $.activity.loading)}
        >
          {Array.from({ length: 4 }, (_, index) => (
            <div key={index} className="flex items-start gap-3 px-4 py-3.5">
              <Skeleton className="mt-0.5 size-8 shrink-0 rounded-lg" />
              <div className="flex min-w-0 flex-1 flex-col gap-2">
                <Skeleton className="h-4 w-48 max-w-full" />
                <Skeleton className="h-3.5 w-32 max-w-full" />
              </div>
            </div>
          ))}
        </div>
      </HubCard>
    );
  }
  if (query.isError) {
    return (
      <HubCard tone="dashed">
        <CollectionPageState
          icon={Activity}
          tone="destructive"
          title={t(($) => $.activity.load_error)}
          actions={
            <Button variant="outline" size="sm" onClick={() => void query.refetch()}>
              {t(($) => $.retry)}
            </Button>
          }
        />
      </HubCard>
    );
  }
  if (entries.length === 0) {
    return (
      <HubCard tone="dashed">
        <CollectionPageState icon={Activity} title={t(($) => $.activity.empty)} />
      </HubCard>
    );
  }

  return (
    <div className="flex flex-col gap-4">
      <HubCard className="overflow-hidden">
        <ul aria-label={t(($) => $.activity.list_label)} className="divide-y divide-surface-border">
          {entries.map((entry) => (
            <HubActivityRow key={entry.id} entry={entry} showItem={showItem} />
          ))}
        </ul>
      </HubCard>
      {query.hasNextPage ? (
        <div className="flex justify-center">
          <Button
            variant="outline"
            size="sm"
            disabled={query.isFetchingNextPage}
            aria-busy={query.isFetchingNextPage}
            onClick={() => void query.fetchNextPage()}
          >
            {t(($) => $.activity.load_more)}
          </Button>
        </div>
      ) : null}
    </div>
  );
}

function activityIconMeta(actionKey: HubActivityActionKey) {
  switch (actionKey) {
    case "file_saved":
      return { Icon: FileText, toneClass: "border-surface-border bg-muted/40 text-muted-foreground" };
    case "plugin_published":
      return { Icon: Package, toneClass: "border-success/30 bg-success/10 text-success" };
    case "source_synced":
      return { Icon: RefreshCw, toneClass: "border-brand/25 bg-brand/10 text-brand" };
    case "source_created":
    case "source_updated":
      return { Icon: Globe, toneClass: "border-surface-border bg-muted/40 text-muted-foreground" };
    case "source_deleted":
      return { Icon: Trash2, toneClass: "border-destructive/30 bg-destructive/10 text-destructive" };
    case "import_committed":
      return { Icon: Download, toneClass: "border-brand/25 bg-brand/10 text-brand" };
    case "item_exported":
      return { Icon: Download, toneClass: "border-surface-border bg-muted/40 text-muted-foreground" };
    case "item_forked":
      return { Icon: GitBranch, toneClass: "border-surface-border bg-muted/40 text-muted-foreground" };
    case "update_applied":
      return { Icon: ArrowUpCircle, toneClass: "border-info/30 bg-info/10 text-info" };
    default:
      return { Icon: Activity, toneClass: "border-surface-border bg-muted/40 text-muted-foreground" };
  }
}

function HubActivityRow({ entry, showItem }: { entry: HubActivityEntry; showItem: boolean }) {
  const { t } = useT("hub");
  const timeAgo = useTimeAgo();
  const factLabel = useFactLabel();
  const actionKey = hubActivityActionKey(entry.action);
  const { Icon, toneClass } = activityIconMeta(actionKey);
  const facts = hubActivityFacts(entry).map(factLabel);
  const name = entry.actor_name.trim();
  const actor =
    name !== ""
      ? name
      : entry.actor_type === "system"
        ? t(($) => $.activity.actor.system)
        : t(($) => $.activity.actor.unknown);
  const item = entry.item_name.trim();

  return (
    <li className="flex min-w-0 items-start gap-3 px-4 py-3.5 transition-colors motion-reduce:transition-none hover:bg-surface-hover/40">
      <div
        className={cn(
          "mt-0.5 flex size-8 shrink-0 items-center justify-center rounded-lg border",
          toneClass,
        )}
      >
        <Icon className="size-4" aria-hidden="true" />
      </div>
      <div className="flex min-w-0 flex-1 flex-col gap-1 sm:flex-row sm:items-start sm:justify-between sm:gap-4">
        <div className="flex min-w-0 flex-1 flex-col gap-1">
          <div className="flex min-w-0 flex-wrap items-center gap-2">
            <span className="break-words text-body font-medium text-foreground">
              {t(($) => $.activity.actions[actionKey])}
            </span>
            {showItem && item !== "" ? (
              <span className="inline-flex max-w-full items-center rounded-md border border-surface-border bg-muted/40 px-2 py-0.5 text-caption font-medium text-foreground break-words">
                {item}
              </span>
            ) : null}
          </div>
          {facts.length > 0 ? (
            <p className="min-w-0 break-words text-label leading-relaxed text-muted-foreground">
              {facts.join(" · ")}
            </p>
          ) : null}
        </div>
        <div className="flex shrink-0 flex-wrap items-center gap-x-2 gap-y-1 text-caption text-muted-foreground sm:pt-0.5">
          <span className="break-words font-medium text-foreground/85">{actor}</span>
          <span aria-hidden="true" className="text-faint-foreground">·</span>
          <span className="inline-flex items-center gap-1 tabular-nums">
            <Clock className="size-3 shrink-0 text-faint-foreground" aria-hidden="true" />
            <time dateTime={entry.created_at} title={new Date(entry.created_at).toLocaleString()}>
              {timeAgo(entry.created_at)}
            </time>
          </span>
        </div>
      </div>
    </li>
  );
}

/** Localized text for one fact. Each fact has its own key, so plurals follow the locale's rules. */
function useFactLabel() {
  const { t } = useT("hub");
  return (fact: HubActivityFact): string => {
    switch (fact.kind) {
      case "version":
        return t(($) => $.activity.detail.version, { version: fact.version });
      case "items":
        return t(($) => $.activity.detail.items, { count: fact.count });
      case "files":
        return t(($) => $.activity.detail.files, { count: fact.count });
      case "checked":
        return t(($) => $.activity.detail.checked, { count: fact.count });
      case "updates":
        return t(($) => $.activity.detail.updates, { count: fact.count });
      case "path":
        return t(($) => $.activity.detail.path, { path: fact.path });
      case "size":
        return t(($) => $.activity.detail.size, { size: fact.size });
    }
  };
}
