"use client";

import { useMemo, useRef, useState, type CSSProperties, type ReactNode } from "react";
import { useQuery } from "@tanstack/react-query";
import { useVirtualizer } from "@tanstack/react-virtual";
import {
  AlertTriangle,
  ArrowDown,
  ArrowUp,
  ArrowUpCircle,
  ArrowUpDown,
  Clock,
  Filter,
  GitBranch,
  LayoutGrid,
  List,
  Package,
  Search,
  Tag,
  X,
} from "@delegora/ui/icons";
import { Button } from "@delegora/ui/components/ui/button";
import {
  DropdownMenu,
  DropdownMenuCheckboxItem,
  DropdownMenuContent,
  DropdownMenuGroup,
  DropdownMenuLabel,
  DropdownMenuRadioGroup,
  DropdownMenuRadioItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from "@delegora/ui/components/ui/dropdown-menu";
import {
  InputGroup,
  InputGroupAddon,
  InputGroupButton,
  InputGroupInput,
} from "@delegora/ui/components/ui/input-group";
import { Skeleton } from "@delegora/ui/components/ui/skeleton";
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@delegora/ui/components/ui/tabs";
import { cn } from "@delegora/ui/lib/utils";
import { useWorkspaceId } from "@delegora/core/hooks";
import { useWorkspacePaths } from "@delegora/core/paths";
import { useCurrentMember } from "@delegora/core/permissions";
import { agentListOptions, selectSkillAssignments, skillListOptions } from "@delegora/core/workspace/queries";
import { pluginInstallationsOptions, pluginPackagesOptions } from "@delegora/core/plugins";
import {
  activeHubFilterCount,
  buildHubItems,
  buildHubListRows,
  buildHubUsage,
  filterHubListRows,
  hubItemMetaListOptions,
  hubListLabels,
  sortHubListRows,
  useHubViewStore,
  type HubItemKind,
  type HubListFilters,
  type HubListRow,
  type HubListSortField,
  type HubSourceType,
  type HubStatusFilter,
  type HubUsageFilter,
  type HubViewMode,
} from "@delegora/core/hub";
import { SegmentedToggle } from "../common/segmented-toggle";
import { CreateSkillDialog } from "../skills/components/create-skill-dialog";
import { AppLink, useNavigation } from "../navigation";
import { useT, useTimeAgo } from "../i18n";
import {
  CollectionNoMatches,
  CollectionPageHeader,
  CollectionPageState,
} from "../layout/collection-page";
import { PAGE_GUTTER } from "../layout/page-header";
import { AddToHubDialog } from "./add-to-hub-dialog";
import { HubActivityList } from "./hub-activity-list";
import { HubExportAllButton } from "./hub-export-actions";
import {
  HUB_CONTAINER,
  HUB_TAB_TRIGGER_CLASS,
  HubCard,
  HubKindBadge,
  HubKindIconTile,
  HubSourceBadge,
  HubStatusPill,
  HubTabBody,
} from "./hub-layout";
import { HubQuotaMeter } from "./hub-quota-meter";
import { HubSourcesManager } from "./hub-sources-manager";
import { UpdateAvailableBadge } from "./hub-update-banner";
import { SeatOfferList } from "./seat-offer-list";
import { useReachEnabled } from "../durable/reach/use-reach-enabled";

type Tab = "items" | "sources" | "activity" | "seats";
type KindFilter = "all" | "skill" | "plugin";

/** Above this many rows the list renders only the rows in view. */
export const HUB_VIRTUALIZE_AFTER = 200;
const VIRTUAL_ROW_HEIGHT = 76;
const LIST_HEADER_GRID =
  "grid grid-cols-[minmax(0,1fr)_7.5rem_10.5rem_6rem_7.5rem] items-center gap-x-4";
const LIST_ROW_LAYOUT =
  "flex flex-wrap items-center gap-x-2.5 gap-y-2 md:grid md:grid-cols-[minmax(0,1fr)_7.5rem_10.5rem_6rem_7.5rem] md:gap-x-4 md:gap-y-0";

const SOURCE_ORDER: readonly HubSourceType[] = [
  "manual",
  "runtime_local",
  "github",
  "clawhub",
  "skills_sh",
  "url_zip",
  "registry",
  "upload",
  "plugin",
];
const STATUS_OPTIONS: readonly HubStatusFilter[] = [
  "update_available",
  "scan_warning",
  "tracking",
  "forked",
  "manual",
];
const USAGE_OPTIONS: readonly HubUsageFilter[] = ["used", "unused"];
const SORT_FIELDS: readonly HubListSortField[] = ["name", "updated", "created", "usedBy", "source"];

export function HubPage() {
  const { t } = useT("hub");
  const { t: tLayout } = useT("layout");
  const wsId = useWorkspaceId();
  const [tab, setTab] = useState<Tab>("items");
  const [blankOpen, setBlankOpen] = useState(false);
  const navigation = useNavigation();
  const p = useWorkspacePaths();
  const { role } = useCurrentMember(wsId);
  const canManageSources = role === "owner" || role === "admin";
  // Seat offers are on only while the durable open flag is on (durable spec 14.1).
  const seatOffersOn = useReachEnabled();

  // Preferences live in the persisted view store; the search text is session-only there.
  const view = useHubViewStore((state) => state.view);
  const setView = useHubViewStore((state) => state.setView);
  const filters = useHubViewStore((state) => state.filters);
  const setFilterValues = useHubViewStore((state) => state.setFilterValues);
  const toggleFilter = useHubViewStore((state) => state.toggleFilter);
  const clearFilters = useHubViewStore((state) => state.clearFilters);
  const query = useHubViewStore((state) => state.search);
  const setQuery = useHubViewStore((state) => state.setSearch);
  const sortField = useHubViewStore((state) => state.sortField);
  const sortDirection = useHubViewStore((state) => state.sortDirection);
  const setSortField = useHubViewStore((state) => state.setSortField);
  const setSortDirection = useHubViewStore((state) => state.setSortDirection);

  const skills = useQuery(skillListOptions(wsId));
  // The plugins backend sits behind a feature flag; its failure must not hide skills.
  const plugins = useQuery({ ...pluginPackagesOptions(wsId), retry: false });
  // Usage and install state refine the list; without them every item reads as unused.
  const agents = useQuery({ ...agentListOptions(wsId), retry: false });
  const installations = useQuery({ ...pluginInstallationsOptions(wsId), retry: false });
  // Meta is an overlay: a failure here leaves the list usable, just without update badges.
  const metaQuery = useQuery({ ...hubItemMetaListOptions(wsId), retry: false });

  const all = useMemo(
    () => buildHubItems(skills.data ?? [], plugins.data?.packages ?? []),
    [skills.data, plugins.data],
  );
  const rows = useMemo(
    () =>
      buildHubListRows(
        all,
        metaQuery.data ?? [],
        buildHubUsage(
          selectSkillAssignments(agents.data),
          plugins.data?.packages ?? [],
          installations.data?.plugins ?? [],
        ),
      ),
    [all, metaQuery.data, agents.data, plugins.data, installations.data],
  );
  const items = useMemo(
    () => sortHubListRows(filterHubListRows(rows, filters, query), sortField, sortDirection),
    [rows, filters, query, sortField, sortDirection],
  );
  const labels = useMemo(() => hubListLabels(rows), [rows]);
  const sources = useMemo(() => {
    const present = new Set(rows.map((row) => row.source));
    return SOURCE_ORDER.filter((source) => present.has(source) || filters.sources.includes(source));
  }, [rows, filters.sources]);

  const kindCounts = useMemo(() => {
    let skillCount = 0;
    let pluginCount = 0;
    let updateCount = 0;
    for (const row of rows) {
      if (row.kind === "skill") skillCount += 1;
      else if (row.kind === "plugin") pluginCount += 1;
      if (row.updateAvailable) updateCount += 1;
    }
    return { all: rows.length, skill: skillCount, plugin: pluginCount, updates: updateCount };
  }, [rows]);

  const activeCount = activeHubFilterCount(filters, query);
  const updatesOn = filters.statuses.includes("update_available");
  const loading = skills.isLoading;
  const failed = skills.isError;
  const isWorkspaceEmpty = !loading && !failed && all.length === 0;
  const selectedKind: KindFilter =
    filters.kinds.length === 1 && (filters.kinds[0] === "skill" || filters.kinds[0] === "plugin")
      ? filters.kinds[0]
      : "all";

  const resetAll = () => {
    clearFilters();
    setQuery("");
  };

  const kindOptions: ReadonlyArray<readonly [KindFilter, ReactNode]> = [
    [
      "all",
      <>
        <span>{t(($) => $.kinds.all)}</span>
        {!loading && !failed ? (
          <span aria-hidden="true" className="text-micro tabular-nums text-muted-foreground">
            {kindCounts.all}
          </span>
        ) : null}
      </>,
    ],
    [
      "skill",
      <>
        <span>{t(($) => $.kinds.skill)}</span>
        {!loading && !failed ? (
          <span aria-hidden="true" className="text-micro tabular-nums text-muted-foreground">
            {kindCounts.skill}
          </span>
        ) : null}
      </>,
    ],
    [
      "plugin",
      <>
        <span>{t(($) => $.kinds.plugin)}</span>
        {!loading && !failed ? (
          <span aria-hidden="true" className="text-micro tabular-nums text-muted-foreground">
            {kindCounts.plugin}
          </span>
        ) : null}
      </>,
    ],
  ];

  // Active chips for non-kind filters so active narrowing stays visible without opening the menu.
  const activeChips: Array<{ id: string; label: string; onRemove: () => void }> = [
    ...filters.sources.map((source) => ({
      id: `source:${source}`,
      label: t(($) => $.source_types[source]),
      onRemove: () => toggleFilter("sources", source),
    })),
    ...filters.labels.map((label) => ({
      id: `label:${label}`,
      label,
      onRemove: () => toggleFilter("labels", label),
    })),
    ...filters.statuses
      .filter((status) => status !== "update_available")
      .map((status) => ({
        id: `status:${status}`,
        label: t(($) => $.list.status[status]),
        onRemove: () => toggleFilter("statuses", status),
      })),
    ...filters.usage.map((usage) => ({
      id: `usage:${usage}`,
      label: t(($) => $.list.usage[usage]),
      onRemove: () => toggleFilter("usage", usage),
    })),
  ];

  let itemsBody: ReactNode;
  if (failed) {
    itemsBody = (
      <HubCard tone="dashed">
        <CollectionPageState
          icon={Package}
          tone="destructive"
          title={t(($) => $.load_error)}
          actions={
            <Button variant="outline" size="sm" onClick={() => void skills.refetch()}>
              {t(($) => $.retry)}
            </Button>
          }
        />
      </HubCard>
    );
  } else if (loading) {
    itemsBody = <ItemsLoading view={view} />;
  } else if (isWorkspaceEmpty) {
    itemsBody = (
      <HubCard tone="dashed">
        <CollectionPageState
          icon={Package}
          title={t(($) => $.empty_title)}
          actions={<AddToHubDialog onBlank={() => setBlankOpen(true)} />}
        />
      </HubCard>
    );
  } else if (items.length === 0) {
    itemsBody = (
      <HubCard tone="dashed">
        <CollectionNoMatches
          title={t(($) => $.no_matches)}
          hasSearch={query.trim() !== ""}
          hasFilters={activeCount > (query.trim() !== "" ? 1 : 0)}
          onReset={resetAll}
        />
      </HubCard>
    );
  } else if (view === "list") {
    itemsBody = <ItemList items={items} />;
  } else {
    itemsBody = <ItemCatalog items={items} />;
  }

  return (
    <div className="flex min-h-0 flex-1 flex-col bg-page-canvas">
      <CollectionPageHeader
        icon={Package}
        title={t(($) => $.title)}
        actions={
          <div className="flex items-center gap-2">
            {canManageSources ? <HubExportAllButton wsId={wsId} /> : null}
            {!(tab === "items" && isWorkspaceEmpty) ? (
              <AddToHubDialog onBlank={() => setBlankOpen(true)} />
            ) : null}
          </div>
        }
      />

      <Tabs
        value={tab}
        onValueChange={(next) => setTab(next as Tab)}
        className="min-h-0 flex-1 gap-0"
      >
        <div className="shrink-0 border-b border-surface-border bg-background">
          <div
            className={cn(
              PAGE_GUTTER,
              HUB_CONTAINER,
              "flex flex-col md:flex-row md:items-center md:justify-between md:gap-4",
            )}
          >
            <div className="min-w-0 overflow-x-auto scrollbar-slim">
              <TabsList
                variant="line"
                className="group-data-horizontal/tabs:h-10 w-max min-w-full justify-start gap-1 rounded-none p-0"
              >
                <TabsTrigger value="items" className={HUB_TAB_TRIGGER_CLASS}>
                  <span>{t(($) => $.tabs.items)}</span>
                  {!loading && !failed && rows.length > 0 ? (
                    <span
                      aria-hidden="true"
                      className="rounded-sm bg-muted px-1.5 py-0.5 text-micro tabular-nums text-muted-foreground"
                    >
                      {rows.length}
                    </span>
                  ) : null}
                </TabsTrigger>
                <TabsTrigger value="sources" className={HUB_TAB_TRIGGER_CLASS}>
                  {t(($) => $.tabs.sources)}
                </TabsTrigger>
                <TabsTrigger value="activity" className={HUB_TAB_TRIGGER_CLASS}>
                  {t(($) => $.activity.tab)}
                </TabsTrigger>
                {seatOffersOn ? (
                  <TabsTrigger value="seats" className={HUB_TAB_TRIGGER_CLASS}>
                    {t(($) => $.tabs.seat_offers)}
                  </TabsTrigger>
                ) : null}
              </TabsList>
            </div>
            <HubQuotaMeter
              wsId={wsId}
              className="border-t border-surface-border py-2 md:shrink-0 md:border-t-0 md:py-0"
            />
          </div>
        </div>

        <TabsContent value="items" className="min-h-0 flex-1 overflow-y-auto">
          <HubTabBody>
            {!failed && !isWorkspaceEmpty ? (
              <HubCard className="flex flex-col gap-3 p-3">
                <div className="flex flex-col gap-3 lg:flex-row lg:items-center lg:justify-between">
                  <div className="min-w-0 flex-1 lg:max-w-md">
                    <InputGroup className="h-9 bg-background">
                      <InputGroupAddon>
                        <Search aria-hidden="true" className="size-4 text-muted-foreground" />
                      </InputGroupAddon>
                      <InputGroupInput
                        value={query}
                        onChange={(event) => setQuery(event.target.value)}
                        placeholder={t(($) => $.search_placeholder)}
                        aria-label={t(($) => $.search_placeholder)}
                      />
                      {query ? (
                        <InputGroupAddon align="inline-end">
                          <InputGroupButton
                            size="icon-xs"
                            aria-label={tLayout(($) => $.collection.clear_search)}
                            onClick={() => setQuery("")}
                          >
                            <X aria-hidden="true" className="size-3.5" />
                          </InputGroupButton>
                        </InputGroupAddon>
                      ) : null}
                    </InputGroup>
                  </div>

                  <div className="flex min-w-0 flex-wrap items-center gap-2 lg:shrink-0">
                    <div className="min-w-0 flex-1 sm:flex-initial">
                      <SegmentedToggle<KindFilter>
                        value={selectedKind}
                        onChange={(next) =>
                          setFilterValues("kinds", next === "all" ? [] : [next as HubItemKind])
                        }
                        buttonClassName="px-3 py-1.5 text-label whitespace-nowrap"
                        options={kindOptions}
                      />
                    </div>
                    <ViewToggle view={view} onChange={setView} />
                  </div>
                </div>

                <div className="flex flex-wrap items-center justify-between gap-2 border-t border-surface-border/70 pt-2.5">
                  <div className="flex min-w-0 flex-wrap items-center gap-2">
                    <FilterMenu
                      filters={filters}
                      sources={sources}
                      labels={labels}
                      onToggle={toggleFilter}
                    />
                    <Button
                      type="button"
                      variant={updatesOn ? "brandSubtle" : "outline"}
                      size="sm"
                      aria-pressed={updatesOn}
                      onClick={() => toggleFilter("statuses", "update_available")}
                    >
                      <ArrowUpCircle aria-hidden="true" />
                      <span>{t(($) => $.update.filter)}</span>
                      {kindCounts.updates > 0 ? (
                        <span
                          aria-hidden="true"
                          className={cn(
                            "rounded-sm px-1 text-micro tabular-nums",
                            updatesOn ? "bg-brand/15 text-brand" : "bg-muted text-muted-foreground",
                          )}
                        >
                          {kindCounts.updates}
                        </span>
                      ) : null}
                    </Button>
                    {activeChips.map((chip) => (
                      <Button
                        key={chip.id}
                        type="button"
                        variant="secondary"
                        size="xs"
                        className="h-7 gap-1 border border-surface-border px-2 text-caption"
                        onClick={chip.onRemove}
                      >
                        <span className="max-w-36 truncate">{chip.label}</span>
                        <X aria-hidden="true" className="size-3 text-muted-foreground" />
                      </Button>
                    ))}
                    {activeCount > 0 ? (
                      <Button type="button" variant="ghost" size="sm" onClick={resetAll}>
                        {t(($) => $.list.clear)}
                      </Button>
                    ) : null}
                  </div>

                  <div className="flex flex-wrap items-center gap-2 sm:ml-auto">
                    {!loading && all.length > 0 ? (
                      <span
                        className="text-caption tabular-nums text-muted-foreground"
                        aria-live="polite"
                      >
                        {t(($) => $.list.count, { shown: items.length, total: rows.length })}
                      </span>
                    ) : null}
                    <div className="flex items-center gap-1">
                      <SortMenu
                        value={sortField}
                        onChange={setSortField}
                      />
                      <Button
                        type="button"
                        variant="outline"
                        size="icon-sm"
                        aria-label={t(($) => $.list.sort_direction)}
                        title={t(($) => $.list.sort_direction)}
                        onClick={() => setSortDirection(sortDirection === "asc" ? "desc" : "asc")}
                      >
                        {sortDirection === "asc" ? (
                          <ArrowUp aria-hidden="true" />
                        ) : (
                          <ArrowDown aria-hidden="true" />
                        )}
                      </Button>
                    </div>
                  </div>
                </div>
              </HubCard>
            ) : null}

            {itemsBody}
          </HubTabBody>
        </TabsContent>

        <TabsContent value="sources" className="min-h-0 flex-1 overflow-y-auto">
          <HubSourcesManager wsId={wsId} canManage={canManageSources} />
        </TabsContent>

        <TabsContent value="activity" className="min-h-0 flex-1 overflow-y-auto">
          <HubTabBody>
            <HubActivityList wsId={wsId} showItem />
          </HubTabBody>
        </TabsContent>

        {seatOffersOn ? (
          <TabsContent value="seats" className="min-h-0 flex-1 overflow-y-auto">
            <HubTabBody>
              <SeatOfferList wsId={wsId} canManage={canManageSources} />
            </HubTabBody>
          </TabsContent>
        ) : null}
      </Tabs>

      {blankOpen ? (
        <CreateSkillDialog
          method="manual"
          onClose={() => setBlankOpen(false)}
          onCreated={(skill) => navigation.push(p.hubItem("skill", skill.id))}
        />
      ) : null}
    </div>
  );
}

function ItemsLoading({ view }: { view: HubViewMode }) {
  if (view === "catalog") {
    return (
      <div aria-busy="true" className="grid grid-cols-1 gap-4 @3xl:grid-cols-2">
        {Array.from({ length: 4 }, (_, index) => (
          <Skeleton key={index} className="h-44 w-full rounded-xl" />
        ))}
      </div>
    );
  }
  return (
    <HubCard className="overflow-hidden">
      <div aria-busy="true" className="divide-y divide-surface-border">
        {Array.from({ length: 5 }, (_, index) => (
          <div key={index} className="flex items-center gap-3 px-4 py-3.5">
            <Skeleton className="size-8 shrink-0 rounded-lg" />
            <div className="flex min-w-0 flex-1 flex-col gap-2">
              <Skeleton className="h-4 w-48 max-w-full" />
              <Skeleton className="h-3.5 w-72 max-w-full" />
            </div>
            <Skeleton className="hidden h-5 w-16 rounded-md md:block" />
            <Skeleton className="hidden h-5 w-24 rounded-md md:block" />
          </div>
        ))}
      </div>
    </HubCard>
  );
}

function ViewToggle({ view, onChange }: { view: HubViewMode; onChange: (view: HubViewMode) => void }) {
  const { t } = useT("hub");
  return (
    <div
      role="group"
      aria-label={t(($) => $.view_label)}
      className="flex shrink-0 items-center gap-0.5 rounded-lg border border-surface-border bg-muted/50 p-0.5"
    >
      <Button
        type="button"
        variant="ghost"
        size="icon-sm"
        aria-label={t(($) => $.view.list)}
        aria-pressed={view === "list"}
        title={t(($) => $.view.list)}
        onClick={() => onChange("list")}
        className={cn(
          view === "list"
            ? "bg-background text-foreground shadow-xs hover:bg-background hover:text-foreground"
            : "text-muted-foreground hover:text-foreground",
        )}
      >
        <List aria-hidden="true" />
      </Button>
      <Button
        type="button"
        variant="ghost"
        size="icon-sm"
        aria-label={t(($) => $.view.catalog)}
        aria-pressed={view === "catalog"}
        title={t(($) => $.view.catalog)}
        onClick={() => onChange("catalog")}
        className={cn(
          view === "catalog"
            ? "bg-background text-foreground shadow-xs hover:bg-background hover:text-foreground"
            : "text-muted-foreground hover:text-foreground",
        )}
      >
        <LayoutGrid aria-hidden="true" />
      </Button>
    </div>
  );
}

function SortMenu({
  value,
  onChange,
}: {
  value: HubListSortField;
  onChange: (value: HubListSortField) => void;
}) {
  const { t } = useT("hub");
  return (
    <DropdownMenu>
      <DropdownMenuTrigger render={<Button type="button" variant="outline" size="sm" />}>
        <ArrowUpDown aria-hidden="true" className="text-muted-foreground" />
        <span>
          {t(($) => $.sort.label)}: {t(($) => $.sort[value])}
        </span>
      </DropdownMenuTrigger>
      <DropdownMenuContent align="end">
        <DropdownMenuRadioGroup value={value} onValueChange={(next) => onChange(next as HubListSortField)}>
          {SORT_FIELDS.map((field) => (
            <DropdownMenuRadioItem key={field} value={field}>
              {t(($) => $.sort[field])}
            </DropdownMenuRadioItem>
          ))}
        </DropdownMenuRadioGroup>
      </DropdownMenuContent>
    </DropdownMenu>
  );
}

/**
 * Multi-select filters for source, label, status and usage. Each choice toggles one value
 * in its dimension, and the list keeps the menu open so several can be set in one visit.
 */
function FilterMenu({
  filters,
  sources,
  labels,
  onToggle,
}: {
  filters: HubListFilters;
  sources: readonly HubSourceType[];
  labels: readonly string[];
  onToggle: (key: keyof HubListFilters, value: string) => void;
}) {
  const { t } = useT("hub");
  const count =
    filters.sources.length + filters.labels.length + filters.statuses.length + filters.usage.length;
  return (
    <DropdownMenu>
      <DropdownMenuTrigger
        render={
          <Button type="button" variant={count > 0 ? "brandSubtle" : "outline"} size="sm" />
        }
      >
        <Filter aria-hidden="true" />
        <span>{t(($) => $.list.filters)}</span>
        {count > 0 ? (
          <span className="rounded-sm bg-brand/15 px-1 text-micro tabular-nums text-brand">
            {count}
          </span>
        ) : null}
      </DropdownMenuTrigger>
      <DropdownMenuContent align="start" className="max-h-96 overflow-y-auto">
        <FilterSection label={t(($) => $.list.filter_source)}>
          {sources.map((source) => (
            <DropdownMenuCheckboxItem
              key={source}
              checked={filters.sources.includes(source)}
              onCheckedChange={() => onToggle("sources", source)}
            >
              {t(($) => $.source_types[source])}
            </DropdownMenuCheckboxItem>
          ))}
        </FilterSection>
        {labels.length > 0 ? (
          <>
            <DropdownMenuSeparator />
            <FilterSection label={t(($) => $.list.filter_label)}>
              {labels.map((label) => (
                <DropdownMenuCheckboxItem
                  key={label}
                  checked={filters.labels.includes(label)}
                  onCheckedChange={() => onToggle("labels", label)}
                >
                  {label}
                </DropdownMenuCheckboxItem>
              ))}
            </FilterSection>
          </>
        ) : null}
        <DropdownMenuSeparator />
        <FilterSection label={t(($) => $.list.filter_status)}>
          {STATUS_OPTIONS.map((status) => (
            <DropdownMenuCheckboxItem
              key={status}
              checked={filters.statuses.includes(status)}
              onCheckedChange={() => onToggle("statuses", status)}
            >
              {t(($) => $.list.status[status])}
            </DropdownMenuCheckboxItem>
          ))}
        </FilterSection>
        <DropdownMenuSeparator />
        <FilterSection label={t(($) => $.list.filter_usage)}>
          {USAGE_OPTIONS.map((usage) => (
            <DropdownMenuCheckboxItem
              key={usage}
              checked={filters.usage.includes(usage)}
              onCheckedChange={() => onToggle("usage", usage)}
            >
              {t(($) => $.list.usage[usage])}
            </DropdownMenuCheckboxItem>
          ))}
        </FilterSection>
      </DropdownMenuContent>
    </DropdownMenu>
  );
}

function FilterSection({ label, children }: { label: string; children: ReactNode }) {
  return (
    <DropdownMenuGroup>
      <DropdownMenuLabel>{label}</DropdownMenuLabel>
      {children}
    </DropdownMenuGroup>
  );
}

function useItemHref() {
  const p = useWorkspacePaths();
  // Skills keep their existing detail page; plugins open the Hub item page.
  return (item: HubListRow) =>
    item.kind === "skill" ? p.skillDetail(item.refId) : p.hubItem("plugin", item.refId);
}

function ItemName({ item, className }: { item: HubListRow; className?: string }) {
  const href = useItemHref()(item);
  const baseClass = cn(
    "min-w-0 break-words font-semibold text-foreground outline-none transition-colors motion-reduce:transition-none",
    className,
  );
  return href ? (
    <AppLink
      href={href}
      className={cn(
        baseClass,
        "hover:text-brand hover:underline focus-visible:rounded-xs focus-visible:outline-solid focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring",
      )}
    >
      {item.name}
    </AppLink>
  ) : (
    <span className={baseClass}>{item.name}</span>
  );
}

function ItemStatusBadges({ item }: { item: HubListRow }) {
  const { t } = useT("hub");
  return (
    <>
      {item.updateAvailable ? <UpdateAvailableBadge /> : null}
      {item.scanWarning ? (
        <HubStatusPill tone="warning" icon={AlertTriangle}>
          {t(($) => $.list.status.scan_warning)}
        </HubStatusPill>
      ) : null}
      {item.tracking === "forked" ? (
        <HubStatusPill tone="neutral" icon={GitBranch}>
          {t(($) => $.list.status.forked)}
        </HubStatusPill>
      ) : null}
    </>
  );
}

function ItemLabelsRow({ labels }: { labels: readonly string[] }) {
  if (labels.length === 0) return null;
  return (
    <div className="flex min-w-0 flex-wrap items-center gap-1.5">
      <Tag aria-hidden="true" className="size-3 shrink-0 text-faint-foreground" />
      {labels.map((label) => (
        <span
          key={label}
          className="inline-flex max-w-full items-center rounded-md border border-surface-border bg-muted/35 px-2 py-0.5 text-caption text-muted-foreground break-words"
        >
          {label}
        </span>
      ))}
    </div>
  );
}

/**
 * The list is a structured table inside a bounded card. For normal workspaces,
 * rows flow naturally so long titles and descriptions wrap cleanly without
 * clipping. Past HUB_VIRTUALIZE_AFTER rows only the rows in view are mounted.
 */
function ItemList({ items }: { items: HubListRow[] }) {
  const { t } = useT("hub");
  const virtual = items.length > HUB_VIRTUALIZE_AFTER;

  return (
    <HubCard className="overflow-hidden">
      <div role="table" aria-label={t(($) => $.list.table_label)} className="flex min-w-0 flex-col text-label">
        <div
          role="rowgroup"
          className="hidden border-b border-surface-border bg-muted/35 text-left text-caption text-muted-foreground md:block"
        >
          <div role="row" className={cn(LIST_HEADER_GRID, "px-4 py-2.5")}>
            <div role="columnheader" className="min-w-0 font-medium">{t(($) => $.columns.name)}</div>
            <div role="columnheader" className="font-medium">{t(($) => $.columns.kind)}</div>
            <div role="columnheader" className="font-medium">{t(($) => $.columns.source)}</div>
            <div role="columnheader" className="font-medium">{t(($) => $.columns.version)}</div>
            <div role="columnheader" className="text-right font-medium">{t(($) => $.columns.updated)}</div>
          </div>
        </div>
        {virtual ? <VirtualizedListBody items={items} /> : <FlowListBody items={items} />}
      </div>
    </HubCard>
  );
}

function FlowListBody({ items }: { items: HubListRow[] }) {
  return (
    <div role="rowgroup" className="divide-y divide-surface-border">
      {items.map((item, index) => (
        <ItemListRow key={item.key} item={item} rowIndex={index + 2} />
      ))}
    </div>
  );
}

function VirtualizedListBody({ items }: { items: HubListRow[] }) {
  const scrollRef = useRef<HTMLDivElement>(null);
  const virtualizer = useVirtualizer({
    count: items.length,
    getScrollElement: () => scrollRef.current,
    estimateSize: () => VIRTUAL_ROW_HEIGHT,
    overscan: 10,
  });

  return (
    <div ref={scrollRef} className="max-h-[70vh] min-h-[24rem] overflow-y-auto">
      <div role="rowgroup" className="relative w-full" style={{ height: virtualizer.getTotalSize() }}>
        {virtualizer.getVirtualItems().map((virtualRow) => {
          const item = items[virtualRow.index]!;
          const style: CSSProperties = {
            position: "absolute",
            top: 0,
            left: 0,
            right: 0,
            minHeight: VIRTUAL_ROW_HEIGHT,
            transform: `translateY(${virtualRow.start}px)`,
          };
          return (
            <ItemListRow
              key={item.key}
              item={item}
              rowIndex={virtualRow.index + 2}
              style={style}
              compact
              className="border-b border-surface-border"
            />
          );
        })}
      </div>
    </div>
  );
}

function ItemListRow({
  item,
  rowIndex,
  style,
  compact = false,
  className,
}: {
  item: HubListRow;
  rowIndex: number;
  style?: CSSProperties;
  compact?: boolean;
  className?: string;
}) {
  const { t } = useT("hub");
  const timeAgo = useTimeAgo();
  const description = item.description.trim();

  return (
    <div
      role="row"
      aria-rowindex={rowIndex}
      style={style}
      className={cn(
        LIST_ROW_LAYOUT,
        "group px-4 py-3.5 transition-colors motion-reduce:transition-none hover:bg-surface-hover/40",
        className,
      )}
    >
      <div role="cell" className="flex w-full min-w-0 items-start gap-3 md:w-auto">
        <HubKindIconTile kind={item.kind} size="sm" className="mt-0.5" />
        <div className="flex min-w-0 flex-1 flex-col gap-1.5">
          <div className="flex min-w-0 flex-wrap items-center gap-2">
            <ItemName item={item} className="text-body leading-snug" />
            <ItemStatusBadges item={item} />
          </div>
          {description ? (
            <p
              className={cn(
                "min-w-0 text-label leading-relaxed text-muted-foreground",
                compact ? "truncate" : "break-words",
              )}
            >
              {description}
            </p>
          ) : null}
          {!compact ? <ItemLabelsRow labels={item.labels} /> : null}
        </div>
      </div>

      <div role="cell" className="flex items-center max-md:pl-11">
        <HubKindBadge kind={item.kind} />
      </div>

      <div role="cell" className="flex min-w-0 items-center">
        <HubSourceBadge source={item.source} sourceUrl={item.sourceUrl} />
      </div>

      <div
        role="cell"
        className={cn("flex items-center", !item.version && "max-md:hidden")}
      >
        {item.version ? (
          <span className="inline-flex items-center rounded-md border border-surface-border bg-muted/40 px-2 py-0.5 font-mono text-caption font-medium text-foreground">
            {t(($) => $.item.version, { version: item.version })}
          </span>
        ) : (
          <span aria-hidden="true" className="text-caption text-faint-foreground">—</span>
        )}
      </div>

      <div role="cell" className="flex items-center max-md:ml-auto md:justify-end">
        <span className="inline-flex items-center gap-1.5 text-caption tabular-nums text-muted-foreground">
          <Clock aria-hidden="true" className="size-3.5 shrink-0 text-faint-foreground" />
          <span>{timeAgo(item.updatedAt)}</span>
        </span>
      </div>
    </div>
  );
}

function ItemCatalog({ items }: { items: HubListRow[] }) {
  const { t } = useT("hub");
  const timeAgo = useTimeAgo();

  return (
    <ul className="grid grid-cols-1 gap-4 @3xl:grid-cols-2">
      {items.map((item) => {
        const description = item.description.trim();
        return (
          <li
            key={item.key}
            className="group flex h-full min-w-0 flex-col overflow-hidden rounded-xl border border-surface-border bg-surface text-surface-foreground shadow-[var(--surface-shadow)] transition-colors motion-reduce:transition-none hover:border-foreground/15 hover:bg-surface-hover/40"
          >
            <div className="flex min-w-0 flex-1 flex-col gap-3 p-4 sm:p-5">
              <div className="flex min-w-0 items-start gap-3">
                <HubKindIconTile kind={item.kind} size="md" className="mt-0.5" />
                <div className="flex min-w-0 flex-1 flex-col gap-1.5">
                  <h2 className="min-w-0 text-body-lg leading-snug">
                    <ItemName item={item} />
                  </h2>
                  <div className="flex flex-wrap items-center gap-1.5">
                    <HubKindBadge kind={item.kind} />
                    <ItemStatusBadges item={item} />
                  </div>
                </div>
              </div>

              {description ? (
                <p className="min-w-0 break-words text-label leading-relaxed text-muted-foreground">
                  {description}
                </p>
              ) : null}

              <ItemLabelsRow labels={item.labels} />
            </div>

            <div className="flex flex-wrap items-center justify-between gap-x-4 gap-y-2 border-t border-surface-border bg-muted/20 px-4 py-2.5 text-caption text-muted-foreground sm:px-5">
              <div className="flex min-w-0 flex-wrap items-center gap-x-2.5 gap-y-1.5">
                <HubSourceBadge source={item.source} sourceUrl={item.sourceUrl} />
                {item.version ? (
                  <>
                    <span aria-hidden="true" className="h-3 w-px shrink-0 bg-surface-border" />
                    <span className="font-mono font-medium text-foreground">
                      {t(($) => $.item.version, { version: item.version })}
                    </span>
                  </>
                ) : null}
              </div>

              <span className="inline-flex shrink-0 items-center gap-1.5 tabular-nums text-muted-foreground">
                <Clock aria-hidden="true" className="size-3.5 shrink-0 text-faint-foreground" />
                <span>{timeAgo(item.updatedAt)}</span>
              </span>
            </div>
          </li>
        );
      })}
    </ul>
  );
}
