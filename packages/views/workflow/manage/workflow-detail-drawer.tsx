"use client";

import { Button, buttonVariants } from "@delegora/ui/components/ui/button";
import {
  Sheet,
  SheetContent,
  SheetDescription,
  SheetHeader,
  SheetTitle,
} from "@delegora/ui/components/ui/sheet";
import {
  ArrowRight,
  Bot,
  Clock,
  Layers,
  Lock,
  Pencil,
  Users,
  Workflow,
} from "@delegora/ui/icons";
import { useCreateFlowDraft } from "@delegora/core/flow-drafts";
import { useIssueStatuses } from "@delegora/core/issue-statuses/hooks";
import { useWorkspacePaths } from "@delegora/core/paths";
import { useActorName } from "@delegora/core/workspace/hooks";
import { ActorAvatar } from "../../common/actor-avatar";
import { StatusIcon } from "../../issues/components/status-icon";
import { useStatusLabel } from "../../issues/utils/status-label";
import { AppLink, useNavigation } from "../../navigation";
import { useT, useTimeAgo } from "../../i18n";
import type { IssueWorkflow, IssueWorkflowUsage } from "../types";
import { WorkflowStatusPill } from "./workflow-status-pill";

export interface WorkflowDetailDrawerProps {
  workflow: IssueWorkflow | null;
  usage?: IssueWorkflowUsage;
  open: boolean;
  onOpenChange: (open: boolean) => void;
  wsId: string;
}

export function WorkflowDetailDrawer({
  workflow,
  usage,
  open,
  onOpenChange,
  wsId,
}: WorkflowDetailDrawerProps) {
  const { t } = useT("workflow");
  const { t: tSquad } = useT("squads");
  const timeAgo = useTimeAgo();
  const p = useWorkspacePaths();
  const nav = useNavigation();
  const { statuses } = useIssueStatuses(wsId);
  const getStatusLabel = useStatusLabel(wsId);
  const { getActorName } = useActorName();
  const createDraftMut = useCreateFlowDraft();

  if (!workflow) return null;

  const squadIds = usage?.squad_ids ?? [];
  const agentIds = usage?.agent_ids ?? [];
  const hasAssignments = squadIds.length > 0 || agentIds.length > 0;
  const hasBadges = workflow.is_default || Boolean(workflow.template_ref);
  const description = workflow.description?.trim() ?? "";

  const handleEditAsDraft = async () => {
    if (!workflow.squad_id) return;
    try {
      const draft = await createDraftMut.mutateAsync({
        squadId: workflow.squad_id,
        data: {
          name: `${workflow.name} (Draft)`,
          from: { kind: "workflow", workflow_id: workflow.id },
        },
      });
      onOpenChange(false);
      nav.push(`${p.squadDetail(workflow.squad_id)}/workflows/${draft.id}`);
    } catch {
      // toast or handled by mutation
    }
  };

  return (
    <Sheet open={open} onOpenChange={onOpenChange}>
      <SheetContent
        side="right"
        className="w-full overflow-y-auto p-6 sm:max-w-xl"
      >
        <SheetHeader className="space-y-3 border-b border-surface-border p-0 pb-4 pr-8">
          <div className="text-caption font-medium text-muted-foreground">
            {t(($) => $.manage.detail_title)}
          </div>

          <div className="flex min-w-0 items-start gap-3">
            <div className="mt-0.5 flex size-8 shrink-0 items-center justify-center rounded-lg border border-surface-border bg-muted/40 text-muted-foreground">
              <Workflow aria-hidden="true" className="size-4" />
            </div>
            <div className="flex min-w-0 flex-1 flex-col gap-1.5">
              <SheetTitle className="min-w-0 break-words text-title font-semibold leading-snug text-foreground">
                {workflow.name}
              </SheetTitle>
              {hasBadges ? (
                <div className="flex flex-wrap items-center gap-1.5">
                  {workflow.is_default ? (
                    <WorkflowStatusPill tone="brand" dot>
                      {t(($) => $.manage.default_badge)}
                    </WorkflowStatusPill>
                  ) : null}
                  {workflow.template_ref ? (
                    <WorkflowStatusPill tone="neutral" icon={Lock}>
                      {t(($) => $.manage.managed_by_template)}
                    </WorkflowStatusPill>
                  ) : null}
                </div>
              ) : null}
            </div>
          </div>

          {description ? (
            <SheetDescription className="min-w-0 break-words text-label leading-relaxed text-muted-foreground">
              {description}
            </SheetDescription>
          ) : null}

          <div className="flex flex-wrap items-center gap-x-3 gap-y-1.5 text-caption text-muted-foreground">
            <span className="inline-flex items-center gap-1.5 font-medium tabular-nums text-foreground">
              <Layers aria-hidden="true" className="size-3.5 shrink-0 text-faint-foreground" />
              <span>{t(($) => $.manage.steps_count, { count: workflow.steps.length })}</span>
            </span>
            {workflow.owner_id ? (
              <>
                <span aria-hidden="true" className="h-3 w-px shrink-0 bg-surface-border" />
                <span className="inline-flex min-w-0 items-center gap-1.5">
                  <ActorAvatar
                    actorType="member"
                    actorId={workflow.owner_id}
                    size="xs"
                    className="shrink-0"
                  />
                  <span className="min-w-0 break-words">
                    {getActorName("member", workflow.owner_id)}
                  </span>
                </span>
              </>
            ) : null}
            <span aria-hidden="true" className="h-3 w-px shrink-0 bg-surface-border" />
            <span className="inline-flex items-center gap-1.5 tabular-nums">
              <Clock aria-hidden="true" className="size-3.5 shrink-0 text-faint-foreground" />
              <span>{timeAgo(workflow.updated_at)}</span>
            </span>
          </div>

          <div className="flex flex-wrap items-center gap-2 pt-1">
            <AppLink
              href={p.workflowDetail(workflow.id)}
              className={buttonVariants({ size: "sm" })}
            >
              <Workflow aria-hidden="true" />
              <span>{t(($) => $.manage.open_designer)}</span>
            </AppLink>
            {workflow.published_at && workflow.squad_id ? (
              <Button
                type="button"
                size="sm"
                variant="outline"
                disabled={createDraftMut.isPending}
                aria-busy={createDraftMut.isPending || undefined}
                onClick={() => void handleEditAsDraft()}
              >
                <Pencil aria-hidden="true" />
                <span>{tSquad(($) => $.flow_designer.edit_as_draft)}</span>
              </Button>
            ) : null}
          </div>
        </SheetHeader>

        {/* Assigned entities */}
        {hasAssignments ? (
          <div className="space-y-4 border-b border-surface-border py-4">
            {squadIds.length > 0 ? (
              <div>
                <div className="mb-2 flex items-center gap-1.5 text-caption font-medium text-muted-foreground">
                  <Users aria-hidden="true" className="size-3.5 shrink-0" />
                  <span>{t(($) => $.manage.assigned_squads)}</span>
                </div>
                <div className="flex flex-wrap gap-1.5">
                  {squadIds.map((squadId) => (
                    <span
                      key={squadId}
                      className="inline-flex max-w-full items-center gap-1.5 rounded-md border border-surface-border bg-muted/45 px-2 py-0.5 text-caption font-medium text-foreground"
                    >
                      <ActorAvatar actorType="squad" actorId={squadId} size="xs" className="shrink-0" />
                      <span className="min-w-0 break-words">{getActorName("squad", squadId)}</span>
                    </span>
                  ))}
                </div>
              </div>
            ) : null}

            {agentIds.length > 0 ? (
              <div>
                <div className="mb-2 flex items-center gap-1.5 text-caption font-medium text-muted-foreground">
                  <Bot aria-hidden="true" className="size-3.5 shrink-0" />
                  <span>{t(($) => $.manage.assigned_agents)}</span>
                </div>
                <div className="flex flex-wrap gap-1.5">
                  {agentIds.map((agentId) => (
                    <span
                      key={agentId}
                      className="inline-flex max-w-full items-center gap-1.5 rounded-md border border-surface-border bg-surface px-2 py-0.5 text-caption text-foreground"
                    >
                      <ActorAvatar actorType="agent" actorId={agentId} size="xs" className="shrink-0" />
                      <span className="min-w-0 break-words">{getActorName("agent", agentId)}</span>
                    </span>
                  ))}
                </div>
              </div>
            ) : null}
          </div>
        ) : null}

        {/* Steps list */}
        <div className="space-y-3 py-4">
          <div className="text-label font-semibold text-foreground">
            {t(($) => $.manage.steps_count, { count: workflow.steps.length })}
          </div>
          <div className="space-y-2.5">
            {workflow.steps.map((step, idx) => {
              const statusDef = statuses.find((s) => s.key === step.status_key);
              const handlerType = step.handler.type;
              const hasHandler = handlerType !== "none";

              return (
                <div
                  key={step.status_key}
                  className="space-y-2 rounded-xl border border-surface-border bg-surface p-3.5"
                >
                  <div className="flex flex-wrap items-center justify-between gap-2">
                    <div className="flex min-w-0 items-center gap-2">
                      <span className="shrink-0 font-mono text-micro tabular-nums text-muted-foreground">
                        #{idx + 1}
                      </span>
                      <StatusIcon status={step.status_key} className="size-4 shrink-0" />
                      <span className="min-w-0 break-words text-body font-medium text-foreground">
                        {statusDef ? getStatusLabel(statusDef.key) : step.status_key}
                      </span>
                    </div>

                    {hasHandler ? (
                      <div className="flex min-w-0 items-center gap-1.5 text-caption text-muted-foreground">
                        {step.handler.id ? (
                          <ActorAvatar
                            actorType={handlerType === "squad" ? "squad" : "agent"}
                            actorId={step.handler.id}
                            size="xs"
                            className="shrink-0"
                          />
                        ) : null}
                        <span className="min-w-0 break-words">
                          {step.handler.id
                            ? getActorName(
                                handlerType === "squad" ? "squad" : "agent",
                                step.handler.id,
                              )
                            : handlerType}
                        </span>
                      </div>
                    ) : null}
                  </div>

                  {step.instructions ? (
                    <p className="min-w-0 whitespace-pre-wrap break-words rounded-md bg-muted/40 px-2.5 py-2 text-caption leading-relaxed text-muted-foreground">
                      {step.instructions}
                    </p>
                  ) : null}

                  {step.transitions && step.transitions.length > 0 ? (
                    <div className="flex flex-wrap items-center gap-1.5 pt-0.5">
                      {step.transitions.map((trans) => (
                        <div
                          key={trans.id}
                          className="inline-flex max-w-full flex-wrap items-center gap-1 rounded-md border border-surface-border bg-muted/50 px-2 py-1 text-micro leading-snug text-muted-foreground"
                        >
                          <span className="font-medium text-foreground">
                            {trans.label || (trans.when === null ? "Default" : "Branch")}
                          </span>
                          <ArrowRight aria-hidden="true" className="size-3 shrink-0" />
                          <span className="break-words">{trans.to_status_key}</span>
                        </div>
                      ))}
                    </div>
                  ) : null}
                </div>
              );
            })}
          </div>
        </div>
      </SheetContent>
    </Sheet>
  );
}
