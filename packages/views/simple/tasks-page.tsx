"use client";

import { useState } from "react";
import { AlertCircle, ChevronDown, ChevronRight } from "@delegora/ui/icons";
import { issueRouteRef, useWorkspacePaths } from "@delegora/core/paths";
import type { SimpleTaskState } from "@delegora/core/simple";
import { Alert, AlertDescription, AlertTitle } from "@delegora/ui/components/ui/alert";
import { Badge } from "@delegora/ui/components/ui/badge";
import { Button } from "@delegora/ui/components/ui/button";
import { Card } from "@delegora/ui/components/ui/card";
import {
  Collapsible,
  CollapsibleContent,
  CollapsibleTrigger,
} from "@delegora/ui/components/ui/collapsible";
import { Skeleton } from "@delegora/ui/components/ui/skeleton";
import { useT } from "../i18n";
import { PageHeader } from "../layout/page-header";
import { AppLink } from "../navigation";
import {
  SIMPLE_STATE_BADGE_VARIANT,
  useSimpleTasks,
  type SimpleTaskItem,
} from "./use-simple-tasks";

const ACTIVE_AND_DONE_STATES: readonly Exclude<SimpleTaskState, "cancelled">[] = [
  "working",
  "waiting_machine",
  "needs_you",
  "done",
];

function TaskListCard({
  items,
  stateLabel,
  taskDetailPath,
}: {
  items: readonly SimpleTaskItem[];
  stateLabel: (state: SimpleTaskState) => string;
  taskDetailPath: (item: SimpleTaskItem) => string;
}) {
  return (
    <Card size="sm" className="gap-0 divide-y divide-surface-border py-0">
      {items.map((item) => (
        <AppLink
          key={item.issue.id}
          href={taskDetailPath(item)}
          className="flex items-center justify-between gap-3 px-4 py-3 transition-colors hover:bg-surface-hover focus-visible:outline-2 focus-visible:outline-solid focus-visible:outline-ring"
        >
          <div className="min-w-0 flex-1">
            <p className="truncate text-body font-medium text-foreground">
              {item.issue.title}
            </p>
            {item.squadName && (
              <p className="truncate text-caption text-muted-foreground">
                {item.squadName}
              </p>
            )}
          </div>
          <div className="flex shrink-0 items-center gap-2">
            <Badge variant={SIMPLE_STATE_BADGE_VARIANT[item.state]}>
              {stateLabel(item.state)}
            </Badge>
            <ChevronRight className="size-4 text-muted-foreground" aria-hidden="true" />
          </div>
        </AppLink>
      ))}
    </Card>
  );
}

/**
 * Simple-mode "My tasks" page: shows squad-assigned issues created or
 * requested by the current user, grouped by plain-language state with the
 * cancelled group collapsed by default.
 */
export function TasksPage() {
  const { t } = useT("simple");
  const wsPaths = useWorkspacePaths();
  const { items, grouped, isLoading, isError, refetch } = useSimpleTasks();
  const [cancelledOpen, setCancelledOpen] = useState(false);

  const stateLabels: Record<SimpleTaskState, string> = {
    working: t(($) => $.state.working),
    waiting_machine: t(($) => $.state.waiting_machine),
    needs_you: t(($) => $.state.needs_you),
    done: t(($) => $.state.done),
    cancelled: t(($) => $.state.cancelled),
  };

  const stateLabel = (state: SimpleTaskState) => stateLabels[state];
  const taskDetailPath = (item: SimpleTaskItem) =>
    wsPaths.taskDetail(issueRouteRef(item.issue));

  return (
    <div className="flex min-h-0 flex-1 flex-col overflow-y-auto">
      <PageHeader>
        <h1 className="text-body font-medium">{t(($) => $.tasks.title)}</h1>
      </PageHeader>

      <div className="mx-auto flex w-full max-w-2xl flex-col gap-6 px-4 py-6">
        {isLoading && (
          <div className="flex flex-col gap-3">
            <Skeleton className="h-5 w-28" />
            <Skeleton className="h-16 w-full rounded-card" />
            <Skeleton className="h-16 w-full rounded-card" />
          </div>
        )}

        {!isLoading && isError && (
          <Alert variant="destructive">
            <AlertCircle aria-hidden="true" />
            <AlertTitle>{t(($) => $.tasks.load_failed)}</AlertTitle>
            <AlertDescription>
              <Button
                type="button"
                variant="outline"
                size="sm"
                onClick={() => void refetch()}
              >
                {t(($) => $.tasks.retry)}
              </Button>
            </AlertDescription>
          </Alert>
        )}

        {!isLoading && !isError && items.length === 0 && (
          <Card size="sm" className="items-start gap-3 p-6">
            <p className="text-body font-medium text-foreground">
              {t(($) => $.tasks.empty_title)}
            </p>
            <AppLink
              href={wsPaths.home()}
              className="inline-flex h-8 items-center rounded-md bg-primary px-3 text-caption font-medium text-primary-foreground transition-colors hover:bg-primary/90"
            >
              {t(($) => $.tasks.empty_action)}
            </AppLink>
          </Card>
        )}

        {!isLoading &&
          !isError &&
          ACTIVE_AND_DONE_STATES.map((state) => {
            const groupItems = grouped[state];
            if (groupItems.length === 0) return null;
            return (
              <section key={state} className="flex flex-col gap-2.5">
                <h2 className="font-heading text-title-sm font-medium text-foreground">
                  {stateLabels[state]}
                </h2>
                <TaskListCard
                  items={groupItems}
                  stateLabel={stateLabel}
                  taskDetailPath={taskDetailPath}
                />
              </section>
            );
          })}

        {!isLoading && !isError && grouped.cancelled.length > 0 && (
          <Collapsible
            open={cancelledOpen}
            onOpenChange={setCancelledOpen}
            className="flex flex-col gap-2.5"
          >
            <CollapsibleTrigger
              render={
                <button
                  type="button"
                  className="flex w-fit items-center gap-1.5 rounded-md py-1 text-left font-heading text-title-sm font-medium text-muted-foreground transition-colors hover:text-foreground focus-visible:outline-2 focus-visible:outline-solid focus-visible:outline-ring"
                />
              }
            >
              {cancelledOpen ? (
                <ChevronDown className="size-4 shrink-0" aria-hidden="true" />
              ) : (
                <ChevronRight className="size-4 shrink-0" aria-hidden="true" />
              )}
              <span>{stateLabels.cancelled}</span>
              <span className="text-caption font-normal text-muted-foreground">
                ({grouped.cancelled.length})
              </span>
            </CollapsibleTrigger>
            <CollapsibleContent>
              <TaskListCard
                items={grouped.cancelled}
                stateLabel={stateLabel}
                taskDetailPath={taskDetailPath}
              />
            </CollapsibleContent>
          </Collapsible>
        )}
      </div>
    </div>
  );
}
