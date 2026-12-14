"use client";

import { parseGovernanceTab, type GovernanceTab } from "@delegora/core/paths";
import { Button } from "@delegora/ui/components/ui/button";
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@delegora/ui/components/ui/tabs";
import { Shield } from "@delegora/ui/icons";
import { cn } from "@delegora/ui/lib/utils";
import { CollectionPageHeader } from "../layout/collection-page";
import { PAGE_GUTTER } from "../layout/page-header";
import { useT } from "../i18n";
import { useNavigation } from "../navigation";
import { GovernanceAutonomyTab } from "./governance-autonomy-tab";
import { GovernanceBudgetsTab } from "./governance-budgets-tab";
import { GovernanceControlsTab } from "./governance-controls-tab";
import { GovernanceGoalsTab } from "./governance-goals-tab";
import { GOVERNANCE_CONTAINER, GOVERNANCE_TAB_TRIGGER_CLASS } from "./governance-layout";
import { GovernanceLogTab } from "./governance-log-tab";
import { GovernanceReviewsTab } from "./governance-reviews-tab";
import { GovernanceGuide } from "./governance-guide";
import { ADVANCED_GOVERNANCE_TABS, useShowAdvancedTabs } from "./governance-preferences";
import { useDurableGovernanceTabs } from "../durable/governance-durable-tabs";
import { useReachGovernanceTab } from "../durable/reach/governance-reach-tab";
import { useEffectsEnabled } from "../durable/effects/use-effects-enabled";
import { useOutcomesEnabled } from "../durable/outcomes/use-outcomes-enabled";

/**
 * Governance: how the company is steered. Tabs are selected by the URL's `tab`
 * query so a tab can be linked and survives a reload. Goals is the default.
 */
export function GovernancePage() {
  const { t } = useT("governance");
  const { pathname, searchParams, replace } = useNavigation();
  const tab = parseGovernanceTab(searchParams.get("tab"));
  const [showAdvanced, setShowAdvanced] = useShowAdvancedTabs();
  // An advanced tab stays visible while it is the open one, so a linked URL still shows its tab.
  const isVisible = (value: string) =>
    showAdvanced || tab === value || !ADVANCED_GOVERNANCE_TABS.includes(value);
  const durableTabs = useDurableGovernanceTabs(isVisible);
  const reachTab = useReachGovernanceTab(isVisible);
  const outcomesOn = useOutcomesEnabled();
  const effectsOn = useEffectsEnabled();

  const selectTab = (next: GovernanceTab) => {
    const params = new URLSearchParams(searchParams);
    params.set("tab", next);
    replace(`${pathname}?${params.toString()}`);
  };

  return (
    <div className="flex min-h-0 flex-1 flex-col bg-page-canvas">
      <CollectionPageHeader icon={Shield} title={t(($) => $.title)} />
      <GovernanceGuide outcomesOn={outcomesOn} effectsOn={effectsOn} />
      <Tabs
        value={tab}
        onValueChange={(value) => selectTab(parseGovernanceTab(String(value)))}
        className="min-h-0 flex-1 gap-0"
      >
        <div className="shrink-0 border-b border-surface-border bg-background">
          <div className={cn(PAGE_GUTTER, GOVERNANCE_CONTAINER, "overflow-x-auto scrollbar-slim")}>
            <TabsList
              variant="line"
              className="group-data-horizontal/tabs:h-10 w-max min-w-full justify-start gap-1 rounded-none p-0"
            >
              <TabsTrigger value="goals" className={GOVERNANCE_TAB_TRIGGER_CLASS}>
                {t(($) => $.tabs.goals)}
              </TabsTrigger>
              {isVisible("budgets") ? (
                <TabsTrigger value="budgets" className={GOVERNANCE_TAB_TRIGGER_CLASS}>
                  {t(($) => $.tabs.budgets)}
                </TabsTrigger>
              ) : null}
              {isVisible("autonomy") ? (
                <TabsTrigger value="autonomy" className={GOVERNANCE_TAB_TRIGGER_CLASS}>
                  {t(($) => $.tabs.autonomy)}
                </TabsTrigger>
              ) : null}
              {isVisible("reviews") ? (
                <TabsTrigger value="reviews" className={GOVERNANCE_TAB_TRIGGER_CLASS}>
                  {t(($) => $.tabs.reviews)}
                </TabsTrigger>
              ) : null}
              <TabsTrigger value="log" className={GOVERNANCE_TAB_TRIGGER_CLASS}>
                {t(($) => $.tabs.log)}
              </TabsTrigger>
              {isVisible("controls") ? (
                <TabsTrigger value="controls" className={GOVERNANCE_TAB_TRIGGER_CLASS}>
                  {t(($) => $.tabs.controls)}
                </TabsTrigger>
              ) : null}
              {durableTabs.triggers}
              {reachTab.triggers}
            </TabsList>
          </div>
          <div className={cn(PAGE_GUTTER, GOVERNANCE_CONTAINER, "flex justify-end pb-2")}>
            <Button
              variant="ghost"
              size="sm"
              aria-expanded={showAdvanced}
              onClick={() => setShowAdvanced(!showAdvanced)}
            >
              {showAdvanced ? t(($) => $.advanced.hide) : t(($) => $.advanced.show)}
            </Button>
          </div>
        </div>
        <TabsContent value="goals" className="min-h-0 flex-1 overflow-y-auto">
          <GovernanceGoalsTab />
        </TabsContent>
        <TabsContent value="budgets" className="min-h-0 flex-1 overflow-y-auto">
          <GovernanceBudgetsTab />
        </TabsContent>
        <TabsContent value="autonomy" className="min-h-0 flex-1 overflow-y-auto">
          <GovernanceAutonomyTab />
        </TabsContent>
        <TabsContent value="reviews" className="min-h-0 flex-1 overflow-y-auto">
          <GovernanceReviewsTab />
        </TabsContent>
        <TabsContent value="log" className="min-h-0 flex-1 overflow-y-auto">
          <GovernanceLogTab />
        </TabsContent>
        <TabsContent value="controls" className="min-h-0 flex-1 overflow-y-auto">
          <GovernanceControlsTab />
        </TabsContent>
        {durableTabs.contents}
        {reachTab.contents}
      </Tabs>
    </div>
  );
}
