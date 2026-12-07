"use client";

import { useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { canGovern, goalsOptions, type Goal, type GoalScopeType } from "@delegora/core/governance";
import { companyFloorsOptions } from "@delegora/core/company";
import { squadListOptions } from "@delegora/core/workspace";
import { initiativeListOptions } from "@delegora/core/pipeline";
import { useWorkspaceId } from "@delegora/core/hooks";
import { useCurrentMember } from "@delegora/core/permissions";
import { Button } from "@delegora/ui/components/ui/button";
import { Progress } from "@delegora/ui/components/ui/progress";
import { Skeleton } from "@delegora/ui/components/ui/skeleton";
import {
  AlertCircle,
  Building2,
  Calendar,
  ChevronRight,
  Layers,
  Plus,
  Rocket,
  Target,
  Users,
  type IconComponent,
} from "@delegora/ui/icons";
import { cn } from "@delegora/ui/lib/utils";
import { useT } from "../i18n";
import { useNavigation } from "../navigation";
import { GoalConfidenceChip, GoalStatusBadge } from "./goal-badges";
import { GovernanceGoalCreateDialog } from "./governance-goal-create-dialog";
import { GovernanceGoalDetail } from "./governance-goal-detail";
import {
  GovernanceCard,
  GovernanceCountBadge,
  GovernanceTabBody,
} from "./governance-layout";
import { GovernancePlaceholder } from "./governance-placeholder";
import { buildGoalTree, progressPercent, type GoalTreeSection } from "./goals-tree";

const SCOPE_ICON: Record<GoalScopeType, IconComponent> = {
  company: Building2,
  floor: Layers,
  squad: Users,
  initiative: Rocket,
};

/**
 * The Goals tab (spec 4.1): the company's goals as a tree (company, floors,
 * squads, initiatives), each with its progress and confidence. The goal in the URL
 * (`goal`) opens beside the tree on desktop (below on narrow screens) with its
 * key results, readings and actions.
 */
export function GovernanceGoalsTab() {
  const { t } = useT("governance");
  const wsId = useWorkspaceId();
  const { role } = useCurrentMember(wsId);
  const editable = canGovern(role);
  const [creating, setCreating] = useState(false);
  const { pathname, searchParams, replace } = useNavigation();
  const selected = searchParams.get("goal") ?? "";
  const goals = useQuery(goalsOptions(wsId));
  const floors = useQuery(companyFloorsOptions(wsId));
  const squads = useQuery(squadListOptions(wsId));
  const initiatives = useQuery(initiativeListOptions(wsId));

  const select = (id: string) => {
    const next = new URLSearchParams(searchParams);
    if (id === selected) next.delete("goal");
    else next.set("goal", id);
    const search = next.toString();
    replace(`${pathname}${search ? `?${search}` : ""}`);
  };

  if (goals.isPending) {
    return (
      <GovernanceTabBody>
        <div className="flex flex-col gap-4" aria-busy="true">
          <Skeleton className="h-24 w-full rounded-xl" />
          <Skeleton className="h-24 w-full rounded-xl" />
        </div>
      </GovernanceTabBody>
    );
  }
  if (goals.isError) {
    return (
      <GovernanceTabBody>
        <GovernanceCard className="flex items-center gap-2.5 px-4 py-3.5 text-body text-destructive">
          <AlertCircle aria-hidden="true" className="size-4 shrink-0" />
          <p role="alert">{t(($) => $.goals.load_failed)}</p>
        </GovernanceCard>
      </GovernanceTabBody>
    );
  }

  const list = goals.data ?? [];
  const createButton = editable ? (
    <Button type="button" size="sm" onClick={() => setCreating(true)}>
      <Plus aria-hidden="true" />
      {t(($) => $.goals.create.button)}
    </Button>
  ) : null;

  if (list.length === 0) {
    return (
      <GovernanceTabBody>
        <GovernancePlaceholder icon={Target} action={createButton} />
        {editable ? <GovernanceGoalCreateDialog open={creating} onOpenChange={setCreating} /> : null}
      </GovernanceTabBody>
    );
  }

  const tree = buildGoalTree(list, {
    floors: (floors.data ?? []).map((f) => ({ id: f.id, name: f.name })),
    squads: (squads.data ?? []).map((s) => ({ id: s.id, name: s.name })),
    initiatives: (initiatives.data ?? []).map((i) => ({ id: i.id, identifier: i.identifier, title: i.title })),
  });

  return (
    <GovernanceTabBody>
      {editable ? (
        <div className="flex flex-wrap items-center justify-end gap-2">
          {createButton}
          <GovernanceGoalCreateDialog open={creating} onOpenChange={setCreating} />
        </div>
      ) : null}

      <div
        className={cn(
          "grid grid-cols-1 items-start gap-6",
          selected && "lg:grid-cols-[minmax(0,1fr)_minmax(24rem,1.15fr)]",
        )}
      >
        <div className="flex min-w-0 flex-col gap-5">
          {tree.map((section) => (
            <GoalSection
              key={`${section.scope}:${section.scopeId ?? ""}`}
              section={section}
              selected={selected}
              onSelect={select}
            />
          ))}
        </div>
        {selected ? (
          <div className="min-w-0 lg:sticky lg:top-4">
            <GovernanceGoalDetail goalId={selected} onClose={() => select(selected)} />
          </div>
        ) : null}
      </div>
    </GovernanceTabBody>
  );
}

function GoalSection({
  section,
  selected,
  onSelect,
}: {
  section: GoalTreeSection;
  selected: string;
  onSelect: (id: string) => void;
}) {
  const { t } = useT("governance");
  const Icon = SCOPE_ICON[section.scope];
  const heading =
    section.scope === "company"
      ? t(($) => $.goals.tree.company)
      : (section.name ?? t(($) => $.goals.tree.unnamed, { scope: t(($) => $.goals.scope[section.scope]) }));
  const displayHeading =
    section.scope === "company" ? heading : `${t(($) => $.goals.scope[section.scope])} · ${heading}`;

  return (
    <section aria-label={heading} className="flex min-w-0 flex-col gap-2.5">
      <GovernanceCard className="overflow-hidden">
        <div className="flex items-center justify-between gap-2 border-b border-surface-border bg-muted/30 px-4 py-2.5">
          <div className="flex min-w-0 items-center gap-2">
            <Icon aria-hidden="true" className="size-4 shrink-0 text-muted-foreground" />
            <h2 className="min-w-0 truncate text-label font-semibold text-foreground">{displayHeading}</h2>
          </div>
          <GovernanceCountBadge count={section.goals.length} />
        </div>
        <ul className="flex flex-col divide-y divide-surface-border">
          {section.goals.map((goal) => (
            <GoalRow key={goal.id} goal={goal} active={goal.id === selected} onSelect={onSelect} />
          ))}
        </ul>
      </GovernanceCard>
    </section>
  );
}

function GoalRow({ goal, active, onSelect }: { goal: Goal; active: boolean; onSelect: (id: string) => void }) {
  const { t } = useT("governance");
  const percent = progressPercent(goal.progress);
  return (
    <li>
      <button
        type="button"
        aria-pressed={active}
        onClick={() => onSelect(goal.id)}
        className={cn(
          "group flex w-full flex-col gap-3 border-l-2 border-l-transparent px-4 py-3.5 text-left transition-colors motion-reduce:transition-none",
          "outline-none focus-visible:outline-solid focus-visible:outline-2 focus-visible:-outline-offset-2 focus-visible:outline-ring",
          active
            ? "border-l-brand bg-surface-selected text-surface-selected-foreground hover:bg-surface-selected"
            : "hover:bg-surface-hover",
        )}
      >
        <div className="flex flex-col gap-2 sm:flex-row sm:items-start sm:justify-between">
          <div className="flex min-w-0 flex-1 flex-col gap-1">
            <span className="break-words text-body font-medium text-foreground">{goal.title}</span>
            {goal.period_start && goal.period_end ? (
              <span className="inline-flex items-center gap-1 text-caption tabular-nums text-muted-foreground">
                <Calendar aria-hidden="true" className="size-3 shrink-0 text-faint-foreground" />
                {t(($) => $.goals.detail.period, { start: goal.period_start, end: goal.period_end })}
              </span>
            ) : null}
          </div>
          <div className="flex shrink-0 flex-wrap items-center gap-1.5">
            <GoalStatusBadge status={goal.status} />
            <GoalConfidenceChip confidence={goal.confidence} overridden={!!goal.confidence_override} />
            <ChevronRight
              aria-hidden="true"
              className={cn(
                "hidden size-4 shrink-0 text-faint-foreground transition-colors motion-reduce:transition-none sm:inline-block",
                active ? "text-foreground" : "group-hover:text-muted-foreground",
              )}
            />
          </div>
        </div>

        <div className="flex items-center gap-3">
          {percent == null ? (
            <span className="text-caption text-muted-foreground">{t(($) => $.goals.progress_none)}</span>
          ) : (
            <>
              <Progress value={percent} className="w-full max-w-56" />
              <span className="shrink-0 text-caption font-medium tabular-nums text-foreground">
                {t(($) => $.goals.progress, { percent })}
              </span>
            </>
          )}
        </div>
      </button>
    </li>
  );
}
