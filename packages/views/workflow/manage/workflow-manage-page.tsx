"use client";

import { useMemo, useState, type ReactNode } from "react";
import { toast } from "sonner";
import { Button, buttonVariants } from "@delegora/ui/components/ui/button";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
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
import {
  Bot,
  Clock,
  Copy,
  Layers,
  Lock,
  MoreHorizontal,
  Pencil,
  Plus,
  Search,
  Trash2,
  Users,
  Workflow,
  X,
  type IconComponent,
} from "@delegora/ui/icons";
import { cn } from "@delegora/ui/lib/utils";
import { ApiError, clientErrorMessage } from "@delegora/core/api";
import { useWorkspaceId } from "@delegora/core/hooks";
import { useWorkspacePaths } from "@delegora/core/paths";
import {
  parseIssueWorkflowBlockers,
  useCreateIssueWorkflow,
  useDeleteIssueWorkflow,
  useIssueWorkflows,
  useIssueWorkflowUsage,
} from "@delegora/core/issue-workflows";
import type { IssueWorkflow, IssueWorkflowUsage } from "@delegora/core/types";
import { useActorName } from "@delegora/core/workspace/hooks";
import { ActorAvatar } from "../../common/actor-avatar";
import { SegmentedToggle } from "../../common/segmented-toggle";
import {
  CollectionNoMatches,
  CollectionPageHeader,
  CollectionPageState,
  CollectionResetButton,
} from "../../layout/collection-page";
import { PAGE_GUTTER } from "../../layout/page-header";
import { AppLink, useNavigation } from "../../navigation";
import { useT, useTimeAgo } from "../../i18n";
import { localDeleteBlockers, workflowStepInputs, type DeleteBlocker } from "../workflow-data";
import { WorkflowDeleteDialog } from "./workflow-delete-dialog";
import { WorkflowDetailDrawer } from "./workflow-detail-drawer";
import { WorkflowStatusPill } from "./workflow-status-pill";

type FilterTab = "all" | "squads" | "agents";

const WORKFLOW_CONTAINER = "mx-auto w-full max-w-6xl";
const MAX_VISIBLE_ASSIGNMENTS = 3;

export function WorkflowManagePage() {
  const { t } = useT("workflow");
  const { t: tLayout } = useT("layout");
  const wsId = useWorkspaceId();
  const p = useWorkspacePaths();
  const navigation = useNavigation();
  const timeAgo = useTimeAgo();
  const { getActorName } = useActorName();

  const { workflows, isLoaded } = useIssueWorkflows(wsId);
  const { usageById } = useIssueWorkflowUsage(wsId);
  const createWorkflow = useCreateIssueWorkflow();
  const deleteWorkflow = useDeleteIssueWorkflow();

  const [searchQuery, setSearchQuery] = useState("");
  const [activeFilter, setActiveFilter] = useState<FilterTab>("all");
  const [selectedWorkflow, setSelectedWorkflow] = useState<IssueWorkflow | null>(null);
  const [drawerOpen, setDrawerOpen] = useState(false);

  // Delete dialog state. The blockers are what the page can see before the
  // delete; a refused delete replaces them with the server's reasons.
  const [deleteTarget, setDeleteTarget] = useState<IssueWorkflow | null>(null);
  const [deleteBlockers, setDeleteBlockers] = useState<DeleteBlocker[]>([]);
  const [deleteDialogOpen, setDeleteDialogOpen] = useState(false);

  const filterCounts = useMemo(() => {
    let squads = 0;
    let agents = 0;
    for (const wf of workflows) {
      const usage = usageById[wf.id];
      if ((usage?.squad_ids.length ?? 0) > 0) squads += 1;
      if ((usage?.agent_ids.length ?? 0) > 0) agents += 1;
    }
    return { all: workflows.length, squads, agents };
  }, [workflows, usageById]);

  const filteredWorkflows = useMemo(() => {
    const query = searchQuery.trim().toLowerCase();
    return workflows.filter((wf) => {
      if (query) {
        const matchesName = wf.name.toLowerCase().includes(query);
        const matchesDesc = wf.description?.toLowerCase().includes(query);
        if (!matchesName && !matchesDesc) return false;
      }

      const usage = usageById[wf.id];
      if (activeFilter === "squads") {
        return (usage?.squad_ids.length ?? 0) > 0;
      }
      if (activeFilter === "agents") {
        return (usage?.agent_ids.length ?? 0) > 0;
      }

      return true;
    });
  }, [workflows, searchQuery, activeFilter, usageById]);

  const hasSearch = searchQuery.trim() !== "";
  const hasFilter = activeFilter !== "all";
  const isWorkspaceEmpty = isLoaded && workflows.length === 0;

  const handleResetFilters = () => {
    setSearchQuery("");
    setActiveFilter("all");
  };

  const handleOpenDetail = (wf: IssueWorkflow) => {
    setSelectedWorkflow(wf);
    setDrawerOpen(true);
  };

  const handleDuplicate = async (e: React.MouseEvent, wf: IssueWorkflow) => {
    e.stopPropagation();
    try {
      await createWorkflow.mutateAsync({
        name: t(($) => $.manage.copy_name, { name: wf.name }),
        description: wf.description,
        steps: workflowStepInputs(wf.steps),
      });
    } catch (err) {
      toast.error(clientErrorMessage(err) ?? t(($) => $.manage.action_failed));
    }
  };

  const handleDeletePrompt = (e: React.MouseEvent, wf: IssueWorkflow) => {
    e.stopPropagation();
    setDeleteTarget(wf);
    setDeleteBlockers(localDeleteBlockers(wf, usageById[wf.id]));
    setDeleteDialogOpen(true);
  };

  const closeDeleteDialog = (open: boolean) => {
    setDeleteDialogOpen(open);
    if (!open) setDeleteTarget(null);
  };

  const handleConfirmDelete = async () => {
    if (!deleteTarget) return;
    try {
      await deleteWorkflow.mutateAsync(deleteTarget.id);
      if (selectedWorkflow?.id === deleteTarget.id) setDrawerOpen(false);
      closeDeleteDialog(false);
    } catch (err) {
      const reasons = parseIssueWorkflowBlockers(err instanceof ApiError ? err.body : undefined);
      if (reasons.length > 0) {
        setDeleteBlockers(reasons.map((r) => ({ code: r.code, count: r.count })));
        return;
      }
      closeDeleteDialog(false);
      toast.error(clientErrorMessage(err) ?? t(($) => $.manage.action_failed));
    }
  };

  const newWorkflowLink = (
    <AppLink href={p.newWorkflow()} className={buttonVariants({ size: "sm" })}>
      <Plus aria-hidden="true" />
      <span>{t(($) => $.manage.new_workflow)}</span>
    </AppLink>
  );

  const filterOptions: ReadonlyArray<readonly [FilterTab, ReactNode]> = [
    [
      "all",
      <>
        <span>{t(($) => $.manage.filter_all)}</span>
        {isLoaded ? (
          <span aria-hidden="true" className="text-micro tabular-nums text-muted-foreground">
            {filterCounts.all}
          </span>
        ) : null}
      </>,
    ],
    [
      "squads",
      <>
        <span>{t(($) => $.manage.filter_squads)}</span>
        {isLoaded ? (
          <span aria-hidden="true" className="text-micro tabular-nums text-muted-foreground">
            {filterCounts.squads}
          </span>
        ) : null}
      </>,
    ],
    [
      "agents",
      <>
        <span>{t(($) => $.manage.filter_agents)}</span>
        {isLoaded ? (
          <span aria-hidden="true" className="text-micro tabular-nums text-muted-foreground">
            {filterCounts.agents}
          </span>
        ) : null}
      </>,
    ],
  ];

  return (
    <div className="flex min-h-0 flex-1 flex-col bg-page-canvas">
      <CollectionPageHeader
        icon={Workflow}
        title={t(($) => $.manage.title)}
        actions={isWorkspaceEmpty ? undefined : newWorkflowLink}
      />

      <div className="min-h-0 flex-1 overflow-y-auto">
        <div
          className={cn(
            PAGE_GUTTER,
            WORKFLOW_CONTAINER,
            "@container flex flex-col gap-5 py-6 pb-[calc(2rem+var(--chat-launcher-clearance))]",
          )}
        >
          {/* Search & filter toolbar — hidden when the workspace has no workflows yet. */}
          {!isWorkspaceEmpty ? (
            <div className="flex flex-col gap-3 rounded-xl border border-surface-border bg-surface p-3 shadow-[var(--surface-shadow)] sm:flex-row sm:items-center sm:justify-between">
              <div className="min-w-0 flex-1 sm:max-w-sm">
                <InputGroup className="h-9 bg-background">
                  <InputGroupAddon>
                    <Search aria-hidden="true" className="size-4 text-muted-foreground" />
                  </InputGroupAddon>
                  <InputGroupInput
                    value={searchQuery}
                    onChange={(e) => setSearchQuery(e.target.value)}
                    placeholder={t(($) => $.manage.search_placeholder)}
                    aria-label={t(($) => $.manage.search_placeholder)}
                  />
                  {searchQuery ? (
                    <InputGroupAddon align="inline-end">
                      <InputGroupButton
                        size="icon-xs"
                        aria-label={tLayout(($) => $.collection.clear_search)}
                        onClick={() => setSearchQuery("")}
                      >
                        <X aria-hidden="true" className="size-3.5" />
                      </InputGroupButton>
                    </InputGroupAddon>
                  ) : null}
                </InputGroup>
              </div>

              <div className="flex min-w-0 flex-wrap items-center gap-2 sm:shrink-0">
                <div className="w-full sm:w-auto">
                  <SegmentedToggle<FilterTab>
                    value={activeFilter}
                    onChange={setActiveFilter}
                    buttonClassName="px-3 py-1.5 text-label whitespace-nowrap"
                    options={filterOptions}
                  />
                </div>
                {hasSearch && hasFilter ? (
                  <CollectionResetButton onClick={handleResetFilters} />
                ) : null}
              </div>
            </div>
          ) : null}

          {/* Main content: loading / empty / no matches / responsive card grid */}
          {!isLoaded ? (
            <div
              aria-busy="true"
              className="grid grid-cols-1 gap-4 @3xl:grid-cols-2"
            >
              {Array.from({ length: 4 }, (_, index) => (
                <Skeleton key={index} className="h-44 w-full rounded-xl" />
              ))}
            </div>
          ) : isWorkspaceEmpty ? (
            <div className="rounded-xl border border-dashed border-surface-border bg-surface/60">
              <CollectionPageState
                icon={Workflow}
                title={t(($) => $.manage.empty_title)}
                actions={newWorkflowLink}
              />
            </div>
          ) : filteredWorkflows.length === 0 ? (
            <div className="rounded-xl border border-dashed border-surface-border bg-surface/60">
              <CollectionNoMatches
                title={t(($) => $.manage.no_matches)}
                hasSearch={hasSearch}
                hasFilters={hasFilter}
                onReset={handleResetFilters}
              />
            </div>
          ) : (
            <div className="grid grid-cols-1 gap-4 @3xl:grid-cols-2">
              {filteredWorkflows.map((wf) => (
                <WorkflowCard
                  key={wf.id}
                  workflow={wf}
                  usage={usageById[wf.id]}
                  selected={drawerOpen && selectedWorkflow?.id === wf.id}
                  isDuplicating={createWorkflow.isPending}
                  updatedLabel={timeAgo(wf.updated_at)}
                  getActorName={getActorName}
                  onOpen={() => handleOpenDetail(wf)}
                  onOpenDesigner={() => navigation.push(p.workflowDetail(wf.id))}
                  onDuplicate={(e) => void handleDuplicate(e, wf)}
                  onDelete={(e) => handleDeletePrompt(e, wf)}
                />
              ))}
            </div>
          )}
        </div>
      </div>

      {/* Detail Drawer */}
      <WorkflowDetailDrawer
        workflow={selectedWorkflow}
        usage={selectedWorkflow ? usageById[selectedWorkflow.id] : undefined}
        open={drawerOpen}
        onOpenChange={setDrawerOpen}
        wsId={wsId}
      />

      {/* Delete Dialog */}
      <WorkflowDeleteDialog
        workflow={deleteTarget}
        blockers={deleteBlockers}
        open={deleteDialogOpen}
        onOpenChange={closeDeleteDialog}
        onConfirmDelete={() => void handleConfirmDelete()}
        isDeleting={deleteWorkflow.isPending}
      />
    </div>
  );
}

interface WorkflowCardProps {
  workflow: IssueWorkflow;
  usage: IssueWorkflowUsage | undefined;
  selected: boolean;
  isDuplicating: boolean;
  updatedLabel: string;
  getActorName: (actorType: string, actorId: string) => string;
  onOpen: () => void;
  onOpenDesigner: () => void;
  onDuplicate: (e: React.MouseEvent) => void;
  onDelete: (e: React.MouseEvent) => void;
}

function WorkflowCard({
  workflow: wf,
  usage,
  selected,
  isDuplicating,
  updatedLabel,
  getActorName,
  onOpen,
  onOpenDesigner,
  onDuplicate,
  onDelete,
}: WorkflowCardProps) {
  const { t } = useT("workflow");
  const squadIds = usage?.squad_ids ?? [];
  const agentIds = usage?.agent_ids ?? [];
  const hasAssignments = squadIds.length > 0 || agentIds.length > 0;
  const hasBadges = wf.is_default || Boolean(wf.template_ref);
  const description = wf.description?.trim() ?? "";

  return (
    <div
      role="button"
      tabIndex={0}
      aria-pressed={selected}
      onClick={onOpen}
      onKeyDown={(e) => {
        if (e.target !== e.currentTarget) return;
        if (e.key === "Enter" || e.key === " ") {
          e.preventDefault();
          onOpen();
        }
      }}
      className={cn(
        "group relative flex h-full min-w-0 cursor-pointer flex-col overflow-hidden rounded-xl border text-left shadow-[var(--surface-shadow)] transition-colors motion-reduce:transition-none",
        "outline-none focus-visible:outline-solid focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring",
        selected
          ? "border-brand/50 bg-surface-selected text-surface-selected-foreground ring-1 ring-brand/25 hover:border-brand/60 hover:bg-surface-selected"
          : "border-surface-border bg-surface text-surface-foreground hover:border-foreground/15 hover:bg-surface-hover/40",
      )}
    >
      {/* Card body: identity, status pills, description, and assigned squads/agents */}
      <div className="flex min-w-0 flex-1 flex-col gap-3 p-4 sm:p-5">
        <div className="flex items-start justify-between gap-3">
          <div className="flex min-w-0 flex-1 items-start gap-3">
            <div
              className={cn(
                "mt-0.5 flex size-8 shrink-0 items-center justify-center rounded-lg border transition-colors motion-reduce:transition-none",
                wf.is_default || selected
                  ? "border-brand/25 bg-brand/10 text-brand"
                  : "border-surface-border bg-muted/40 text-muted-foreground group-hover:text-foreground",
              )}
            >
              <Workflow aria-hidden="true" className="size-4" />
            </div>

            <div className="flex min-w-0 flex-1 flex-col gap-1.5">
              <h2 className="min-w-0 break-words text-body-lg font-semibold leading-snug text-foreground">
                {wf.name}
              </h2>

              {hasBadges ? (
                <div className="flex flex-wrap items-center gap-1.5">
                  {wf.is_default ? (
                    <WorkflowStatusPill tone="brand" dot>
                      {t(($) => $.manage.default_badge)}
                    </WorkflowStatusPill>
                  ) : null}
                  {wf.template_ref ? (
                    <WorkflowStatusPill tone="neutral" icon={Lock}>
                      {t(($) => $.manage.managed_by_template)}
                    </WorkflowStatusPill>
                  ) : null}
                </div>
              ) : null}
            </div>
          </div>

          <div className="shrink-0" onClick={(e) => e.stopPropagation()}>
            <DropdownMenu>
              <DropdownMenuTrigger
                render={
                  <Button
                    type="button"
                    variant="ghost"
                    size="icon-sm"
                    aria-label={t(($) => $.manage.actions.menu)}
                    onClick={(e) => e.stopPropagation()}
                  >
                    <MoreHorizontal aria-hidden="true" className="size-4" />
                  </Button>
                }
              />
              <DropdownMenuContent align="end" className="w-44">
                <DropdownMenuItem
                  onClick={(e) => {
                    e.stopPropagation();
                    onOpenDesigner();
                  }}
                >
                  <Pencil aria-hidden="true" className="size-4" />
                  <span>
                    {wf.template_ref
                      ? t(($) => $.manage.open_designer)
                      : t(($) => $.manage.actions.edit)}
                  </span>
                </DropdownMenuItem>

                {!wf.template_ref ? (
                  <>
                    <DropdownMenuItem disabled={isDuplicating} onClick={onDuplicate}>
                      <Copy aria-hidden="true" className="size-4" />
                      <span>{t(($) => $.manage.actions.duplicate)}</span>
                    </DropdownMenuItem>

                    <DropdownMenuSeparator />

                    <DropdownMenuItem variant="destructive" onClick={onDelete}>
                      <Trash2 aria-hidden="true" className="size-4" />
                      <span>{t(($) => $.manage.actions.delete)}</span>
                    </DropdownMenuItem>
                  </>
                ) : null}
              </DropdownMenuContent>
            </DropdownMenu>
          </div>
        </div>

        {description ? (
          <p className="min-w-0 break-words text-label leading-relaxed text-muted-foreground">
            {description}
          </p>
        ) : null}

        {hasAssignments ? (
          <div className="flex min-w-0 flex-col gap-2 pt-0.5">
            {squadIds.length > 0 ? (
              <AssignmentChipRow
                icon={Users}
                label={t(($) => $.manage.assigned_squads)}
                actorType="squad"
                ids={squadIds}
                getActorName={getActorName}
                chipClassName="bg-muted/45 font-medium text-foreground"
              />
            ) : null}

            {agentIds.length > 0 ? (
              <AssignmentChipRow
                icon={Bot}
                label={t(($) => $.manage.assigned_agents)}
                actorType="agent"
                ids={agentIds}
                getActorName={getActorName}
                chipClassName="bg-background text-foreground"
              />
            ) : null}
          </div>
        ) : null}
      </div>

      {/* Card footer: step count, owner, and last-updated time */}
      <div
        className={cn(
          "flex flex-wrap items-center justify-between gap-x-4 gap-y-1.5 border-t border-surface-border px-4 py-2.5 text-caption text-muted-foreground sm:px-5",
          selected ? "bg-brand/[0.04]" : "bg-muted/20",
        )}
      >
        <div className="flex min-w-0 flex-wrap items-center gap-x-3 gap-y-1">
          <span className="inline-flex items-center gap-1.5 font-medium tabular-nums text-foreground">
            <Layers aria-hidden="true" className="size-3.5 shrink-0 text-faint-foreground" />
            <span>{t(($) => $.manage.steps_count, { count: wf.steps.length })}</span>
          </span>

          {wf.owner_id ? (
            <>
              <span aria-hidden="true" className="h-3 w-px shrink-0 bg-surface-border" />
              <span className="inline-flex min-w-0 items-center gap-1.5 text-muted-foreground">
                <ActorAvatar
                  actorType="member"
                  actorId={wf.owner_id}
                  size="xs"
                  profileLink={false}
                  className="shrink-0"
                />
                <span className="min-w-0 break-words">
                  {getActorName("member", wf.owner_id)}
                </span>
              </span>
            </>
          ) : null}
        </div>

        <span className="inline-flex shrink-0 items-center gap-1.5 tabular-nums text-muted-foreground">
          <Clock aria-hidden="true" className="size-3.5 shrink-0 text-faint-foreground" />
          <span>{updatedLabel}</span>
        </span>
      </div>
    </div>
  );
}

function AssignmentChipRow({
  icon: Icon,
  label,
  actorType,
  ids,
  getActorName,
  chipClassName,
}: {
  icon: IconComponent;
  label: string;
  actorType: "squad" | "agent";
  ids: string[];
  getActorName: (actorType: string, actorId: string) => string;
  chipClassName: string;
}) {
  const visible = ids.slice(0, MAX_VISIBLE_ASSIGNMENTS);
  const overflow = ids.length - visible.length;

  return (
    <div className="flex min-w-0 flex-wrap items-center gap-1.5">
      <span className="inline-flex shrink-0 items-center gap-1 pr-0.5 text-caption font-medium text-muted-foreground">
        <Icon aria-hidden="true" className="size-3.5 shrink-0 text-faint-foreground" />
        <span>{label}</span>
      </span>
      {visible.map((id) => (
        <span
          key={id}
          className={cn(
            "inline-flex max-w-full items-center gap-1.5 rounded-md border border-surface-border px-2 py-0.5 text-caption",
            chipClassName,
          )}
        >
          <ActorAvatar
            actorType={actorType}
            actorId={id}
            size="xs"
            profileLink={false}
            className="shrink-0"
          />
          <span className="min-w-0 break-words">{getActorName(actorType, id)}</span>
        </span>
      ))}
      {overflow > 0 ? (
        <span className="inline-flex h-5 items-center rounded-md border border-surface-border bg-muted/40 px-1.5 text-caption font-medium tabular-nums text-muted-foreground">
          +{overflow}
        </span>
      ) : null}
    </div>
  );
}
