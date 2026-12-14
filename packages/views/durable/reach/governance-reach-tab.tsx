"use client";

import { useMemo, useState, type ReactNode } from "react";
import { useQueryClient } from "@tanstack/react-query";
import { toast } from "sonner";
import { errorCode } from "@delegora/core/api";
import {
  REACH_STATES,
  reachSurfaceKind,
  reachSurfaceLabel,
  useCloseReachGap,
  useReachMap,
  type ReachState,
  type ReachSurface,
} from "@delegora/core/durable/reach";
import { canGovern } from "@delegora/core/governance";
import { useWorkspaceId } from "@delegora/core/hooks";
import { cachedIssueRouteRef } from "@delegora/core/issues/canonical-id";
import { paths, useWorkspaceSlug } from "@delegora/core/paths";
import { useCurrentMember } from "@delegora/core/permissions";
import { Button } from "@delegora/ui/components/ui/button";
import { TabsContent, TabsTrigger } from "@delegora/ui/components/ui/tabs";
import { AlertCircle, Compass, LayoutGrid, Loader2, SignalHigh } from "@delegora/ui/icons";
import { cn } from "@delegora/ui/lib/utils";
import {
  GOVERNANCE_TAB_TRIGGER_CLASS,
  GovernanceCard,
  GovernanceCountBadge,
  GovernanceSection,
  GovernanceStatusPill,
  GovernanceTabBody,
  type GovernanceTone,
} from "../../governance/governance-layout";
import { GovernancePlaceholder } from "../../governance/governance-placeholder";
import { useT } from "../../i18n";
import { PanelDisclosure } from "../../layout/panel-nav";
import { useNavigation } from "../../navigation";
import { ReachSurfaceDetail } from "./reach-surface-detail";
import { useReachEnabled } from "./use-reach-enabled";

const EMPTY_SURFACES: ReachSurface[] = [];

const STATE_TILE_CLASS: Record<ReachState, string> = {
  agent_operable: "bg-success/12 border-success/35 hover:bg-success/18",
  agent_with_confirm: "bg-info/12 border-info/35 hover:bg-info/18",
  declared_only: "bg-warning/15 border-warning/40 hover:bg-warning/20",
  human_only: "bg-destructive/12 border-destructive/35 hover:bg-destructive/18",
  unknown: "bg-muted/70 border-surface-border hover:bg-surface-hover",
};

const STATE_TONE: Record<ReachState, GovernanceTone> = {
  agent_operable: "success",
  agent_with_confirm: "info",
  declared_only: "warning",
  human_only: "destructive",
  unknown: "neutral",
};

const STATE_SWATCH_CLASS: Record<ReachState, string> = {
  agent_operable: "bg-success",
  agent_with_confirm: "bg-info",
  declared_only: "bg-warning",
  human_only: "bg-destructive",
  unknown: "bg-muted-foreground",
};

function formatPercent(value: number): string {
  const rounded = Math.round(value * 10) / 10;
  return `${Number.isInteger(rounded) ? rounded : rounded.toFixed(1)}%`;
}

function formatMinutes(minutes: number): string {
  const rounded = Math.round(minutes * 10) / 10;
  return Number.isInteger(rounded) ? String(rounded) : rounded.toFixed(1);
}

function tileDimensions(minutes: number, maxMinutes: number): {
  minHeight: string;
  flexBasis: string;
  flexGrow: number;
} {
  const ratio = maxMinutes > 0 ? Math.min(1, Math.max(0, minutes / maxMinutes)) : 0;
  return {
    minHeight: `${Math.round(88 + ratio * 96)}px`,
    flexBasis: `${Math.round(168 + ratio * 152)}px`,
    flexGrow: Math.max(1, Math.round(1 + ratio * 3)),
  };
}

/**
 * Governance → Reach tab hook, matching useDurableGovernanceTabs(). Shows only while
 * durable_open is on.
 */
export function useReachGovernanceTab(
  isVisible: (tab: string) => boolean = () => true,
): { triggers: ReactNode; contents: ReactNode } {
  const { t } = useT("durable");
  const reachOn = useReachEnabled();
  if (!reachOn) {
    return { triggers: null, contents: null };
  }
  return {
    triggers: isVisible("reach") ? (
      <TabsTrigger value="reach" className={GOVERNANCE_TAB_TRIGGER_CLASS}>
        {t(($) => $.reach.tab_title)}
      </TabsTrigger>
    ) : null,
    contents: (
      <TabsContent value="reach" className="min-h-0 flex-1 overflow-y-auto">
        <GovernanceReachTab />
      </TabsContent>
    ),
  };
}

/**
 * Governance → Reach (durable spec 11.4, F10): headline agent share of effects (30d),
 * surface grid colored by state and sized by human minutes, surface detail disclosure,
 * and gap list ranked by human minutes descending.
 */
export function GovernanceReachTab() {
  const enabled = useReachEnabled();
  if (!enabled) return null;
  return <GovernanceReachTabContent />;
}

function GovernanceReachTabContent() {
  const { t } = useT("durable");
  const wsId = useWorkspaceId();
  const slug = useWorkspaceSlug();
  const qc = useQueryClient();
  const { push } = useNavigation();
  const { role } = useCurrentMember(wsId);
  const editable = canGovern(role);

  const reachQuery = useReachMap(wsId);
  const closeGap = useCloseReachGap(wsId);
  const [selectedSurfaceName, setSelectedSurfaceName] = useState<string | null>(null);
  const [closingSurface, setClosingSurface] = useState<string | null>(null);

  const surfaces = reachQuery.data?.surfaces ?? EMPTY_SURFACES;
  const rankedSurfaces = useMemo(
    () =>
      [...surfaces].sort(
        (a, b) =>
          b.human_minutes_30d - a.human_minutes_30d || a.surface.localeCompare(b.surface),
      ),
    [surfaces],
  );
  const maxMinutes = useMemo(
    () => surfaces.reduce((max, item) => Math.max(max, item.human_minutes_30d), 0),
    [surfaces],
  );
  const selectedSurface: ReachSurface | null = useMemo(
    () => surfaces.find((item) => item.surface === selectedSurfaceName) ?? null,
    [surfaces, selectedSurfaceName],
  );
  const stateCounts = useMemo(() => {
    const counts = new Map<ReachState, number>();
    for (const surface of surfaces) {
      counts.set(surface.state, (counts.get(surface.state) ?? 0) + 1);
    }
    return counts;
  }, [surfaces]);

  const handleCloseGap = (surfaceName: string) => {
    setClosingSurface(surfaceName);
    closeGap
      .mutateAsync({ surface: surfaceName })
      .then(
        (res) => {
          if (!res?.issue_id) {
            toast.error(t(($) => $.reach.close_gap_failed));
            return;
          }
          toast.success(t(($) => $.reach.close_gap_opened));
          if (slug) {
            const ref = cachedIssueRouteRef(qc, wsId, res.issue_id);
            push(paths.workspace(slug).issueDetail(ref));
          }
        },
        (err: unknown) => {
          toast.error(
            errorCode(err) === "reach_no_squad"
              ? t(($) => $.reach.close_gap_no_squad)
              : t(($) => $.reach.close_gap_failed),
          );
        },
      )
      .finally(() => {
        setClosingSurface((current) => (current === surfaceName ? null : current));
      });
  };

  if (reachQuery.isPending) {
    return (
      <GovernanceTabBody>
        <div className="flex items-center justify-center py-12">
          <Loader2 className="size-4 animate-spin text-muted-foreground motion-reduce:animate-none" aria-hidden="true" />
        </div>
      </GovernanceTabBody>
    );
  }

  if (reachQuery.isError) {
    return (
      <GovernanceTabBody>
        <GovernanceCard className="flex items-center gap-2.5 px-4 py-3.5 text-caption text-destructive">
          <AlertCircle aria-hidden="true" className="size-4 shrink-0" />
          <p role="alert">{t(($) => $.reach.load_failed)}</p>
        </GovernanceCard>
      </GovernanceTabBody>
    );
  }

  const data = reachQuery.data;
  const isEmpty = !data || (!data.snapshot_date && surfaces.length === 0);

  if (isEmpty) {
    return (
      <GovernanceTabBody>
        <GovernancePlaceholder icon={Compass} title={t(($) => $.reach.empty)} />
      </GovernanceTabBody>
    );
  }

  return (
    <GovernanceTabBody className="gap-8">
      <section aria-label={t(($) => $.reach.title)}>
        <GovernanceCard className="flex flex-col gap-4 p-5">
          <div className="flex flex-wrap items-center justify-between gap-2">
            <div className="flex items-center gap-2">
              <SignalHigh aria-hidden="true" className="size-4 shrink-0 text-muted-foreground" />
              <h2 className="text-title-sm font-semibold text-foreground">
                {t(($) => $.reach.agent_share_title)}
              </h2>
            </div>
            {data.snapshot_date ? (
              <span className="rounded-md bg-muted px-2 py-0.5 text-caption tabular-nums text-muted-foreground">
                {t(($) => $.reach.snapshot_date, { date: data.snapshot_date })}
              </span>
            ) : null}
          </div>

          <p className="text-display font-semibold tabular-nums tracking-tight text-foreground">
            {formatPercent(data.agent_share_30d)}
          </p>

          {surfaces.length > 0 ? (
            <div className="flex h-2 w-full overflow-hidden rounded-full bg-muted" aria-hidden="true">
              {REACH_STATES.map((state) => {
                const count = stateCounts.get(state) ?? 0;
                if (count === 0) return null;
                return (
                  <div
                    key={state}
                    className={cn("h-full", STATE_SWATCH_CLASS[state])}
                    style={{ width: `${(count / surfaces.length) * 100}%` }}
                  />
                );
              })}
            </div>
          ) : null}
        </GovernanceCard>
      </section>

      <GovernanceSection
        icon={LayoutGrid}
        ariaLabel={t(($) => $.reach.grid_heading)}
        title={t(($) => $.reach.grid_heading)}
        badge={<GovernanceCountBadge count={surfaces.length} />}
        action={
          <ul className="flex min-w-0 max-w-full flex-wrap items-center gap-x-3.5 gap-y-1.5 text-caption text-muted-foreground">
            {REACH_STATES.map((state) => (
              <li key={state} className="flex items-center gap-1.5">
                <span
                  aria-hidden="true"
                  className={cn("inline-block size-2.5 rounded-xs", STATE_SWATCH_CLASS[state])}
                />
                <span>{t(($) => $.reach.state[state])}</span>
              </li>
            ))}
          </ul>
        }
      >
        {surfaces.length === 0 ? (
          <GovernanceCard tone="muted" className="px-4 py-4">
            <p className="text-label text-muted-foreground">{t(($) => $.reach.gaps_empty)}</p>
          </GovernanceCard>
        ) : (
          <GovernanceCard className="p-4">
            <div className="flex flex-wrap gap-3">
              {rankedSurfaces.map((item) => {
                const isSelected = selectedSurface?.surface === item.surface;
                const kind = reachSurfaceKind(item.surface);
                const label = reachSurfaceLabel(item.surface);
                const dims = tileDimensions(item.human_minutes_30d, maxMinutes);
                return (
                  <button
                    key={item.surface}
                    type="button"
                    data-state={item.state}
                    data-surface={item.surface}
                    aria-pressed={isSelected}
                    style={dims}
                    onClick={() =>
                      setSelectedSurfaceName((current) =>
                        current === item.surface ? null : item.surface,
                      )
                    }
                    className={cn(
                      "flex max-w-full flex-col justify-between gap-2 rounded-lg border p-3.5 text-left transition-colors motion-reduce:transition-none",
                      "outline-none focus-visible:outline-solid focus-visible:outline-2 focus-visible:outline-ring",
                      STATE_TILE_CLASS[item.state],
                      isSelected && "ring-2 ring-ring ring-offset-1 ring-offset-background",
                    )}
                  >
                    <div className="flex items-start justify-between gap-2">
                      <span className="min-w-0 truncate text-body font-semibold text-foreground">
                        {label}
                      </span>
                      <span className="shrink-0 rounded-sm bg-background/70 px-1.5 py-0.5 text-micro text-muted-foreground">
                        {t(($) => $.reach.kind[kind])}
                      </span>
                    </div>
                    <div className="flex flex-wrap items-end justify-between gap-2">
                      <span className="inline-flex items-center gap-1.5 text-caption font-medium text-foreground">
                        <span
                          aria-hidden="true"
                          className={cn("size-1.5 shrink-0 rounded-full", STATE_SWATCH_CLASS[item.state])}
                        />
                        {t(($) => $.reach.state[item.state])}
                      </span>
                      <span className="text-caption font-medium tabular-nums text-muted-foreground">
                        {t(($) => $.reach.minutes_short, {
                          minutes: formatMinutes(item.human_minutes_30d),
                        })}
                      </span>
                    </div>
                  </button>
                );
              })}
            </div>
          </GovernanceCard>
        )}

        <PanelDisclosure open={Boolean(selectedSurface)}>
          {selectedSurface ? (
            <div className="pt-1">
              <ReachSurfaceDetail
                wsId={wsId}
                surface={selectedSurface}
                canCloseGap={editable}
                closing={closingSurface === selectedSurface.surface}
                onCloseGap={handleCloseGap}
                onDismiss={() => setSelectedSurfaceName(null)}
              />
            </div>
          ) : null}
        </PanelDisclosure>
      </GovernanceSection>

      <GovernanceSection
        icon={Compass}
        ariaLabel={t(($) => $.reach.gaps_heading)}
        title={t(($) => $.reach.gaps_heading)}
        badge={<GovernanceCountBadge count={rankedSurfaces.length} />}
      >
        {rankedSurfaces.length === 0 ? (
          <GovernanceCard tone="muted" className="px-4 py-4">
            <p className="text-label text-muted-foreground">{t(($) => $.reach.gaps_empty)}</p>
          </GovernanceCard>
        ) : (
          <GovernanceCard className="overflow-hidden">
            <ul className="flex flex-col divide-y divide-surface-border">
              {rankedSurfaces.map((item) => {
                const isSelected = selectedSurface?.surface === item.surface;
                const isClosing = closingSurface === item.surface;
                return (
                  <li
                    key={item.surface}
                    data-surface={item.surface}
                    className={cn(
                      "flex flex-wrap items-center justify-between gap-3 border-l-2 border-l-transparent px-4 py-3.5 transition-colors motion-reduce:transition-none sm:px-5",
                      isSelected
                        ? "border-l-brand bg-surface-selected text-surface-selected-foreground hover:bg-surface-selected"
                        : "hover:bg-surface-hover",
                    )}
                  >
                    <button
                      type="button"
                      onClick={() => setSelectedSurfaceName(item.surface)}
                      className="flex min-w-0 flex-1 flex-col gap-1 rounded-md text-left outline-none focus-visible:outline-solid focus-visible:outline-2 focus-visible:outline-ring"
                    >
                      <div className="flex flex-wrap items-center gap-2">
                        <span className="truncate text-body font-medium text-foreground">
                          {reachSurfaceLabel(item.surface)}
                        </span>
                        <GovernanceStatusPill tone={STATE_TONE[item.state]} dot>
                          {t(($) => $.reach.state[item.state])}
                        </GovernanceStatusPill>
                      </div>
                      <div className="flex flex-wrap items-center gap-x-3 gap-y-0.5 text-caption tabular-nums text-muted-foreground">
                        <span>
                          {t(($) => $.reach.minutes_short, {
                            minutes: formatMinutes(item.human_minutes_30d),
                          })}
                        </span>
                        <span>
                          {t(($) => $.reach.effects_short, { count: item.effects_30d })}
                        </span>
                        <span>
                          {t(($) => $.reach.gap_asks_short, { count: item.gap_asks_30d })}
                        </span>
                      </div>
                    </button>
                    {editable ? (
                      <Button
                        type="button"
                        variant="outline"
                        size="sm"
                        disabled={isClosing}
                        aria-busy={isClosing || undefined}
                        onClick={() => handleCloseGap(item.surface)}
                      >
                        {isClosing ? (
                          <Loader2 className="size-3.5 animate-spin motion-reduce:animate-none" aria-hidden="true" />
                        ) : null}
                        {t(($) => $.reach.close_gap)}
                      </Button>
                    ) : null}
                  </li>
                );
              })}
            </ul>
          </GovernanceCard>
        )}
      </GovernanceSection>
    </GovernanceTabBody>
  );
}
