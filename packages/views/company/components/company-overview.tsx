"use client";

import { useMemo, useState } from "react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { toast } from "sonner";
import { useWorkspaceId } from "@delegora/core/hooks";
import { paths, useWorkspaceSlug } from "@delegora/core/paths";
import {
  companyFloorsOptions,
  useSetCompanySeats,
  useUpdateCompanyFloor,
  type CompanyFloor,
} from "@delegora/core/company";
import { agentListOptions, squadListOptions, workspaceKeys } from "@delegora/core/workspace/queries";
import { resolvePublicFileUrl } from "@delegora/core/workspace/avatar-url";
import type { Squad } from "@delegora/core/types";
import { cn } from "@delegora/ui/lib/utils";
import { ActorAvatar as ActorAvatarBase } from "@delegora/ui/components/common/actor-avatar";
import { TruncatedTooltip } from "@delegora/ui/components/common/truncated-tooltip";
import { Button } from "@delegora/ui/components/ui/button";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from "@delegora/ui/components/ui/dropdown-menu";
import { Skeleton } from "@delegora/ui/components/ui/skeleton";
import {
  ArrowDown,
  ArrowUp,
  Building2,
  ChevronRight,
  Layers,
  MoreHorizontal,
  Pencil,
  Plus,
  Trash2,
  Users,
} from "@delegora/ui/icons";
import { CreateSquadModal } from "../../modals/create-squad";
import { useIssuePeekActions } from "../../issues/surface/peek-context";
import { useNavigation } from "../../navigation";
import { useT } from "../../i18n";
import { useCompanyAdmin } from "../lib/use-company-admin";
import { firstFreeSlot } from "../lib/company-seats";
import {
  UNSEATED_DEPARTMENT,
  companyDepth,
  companySelectionQuery,
  type CompanySelection,
} from "../lib/company-selection";
import { CompanySquadDetail } from "./company-squad-detail";
import { CompanyAgentDetail } from "./company-agent-detail";
import { FloorDeleteDialog, FloorNameDialog } from "./company-floor-dialogs";
import { CompanyInsights } from "./company-insights";

interface Department {
  id: string;
  name: string;
  squads: Squad[];
}

/**
 * The company on one page: departments (floors) on the left, a department's
 * squads in the middle, and the open squad, agent, or insights pane on the
 * right. Each level is a query param, so the page never changes route while
 * drilling down. Below `md` one level shows at a time and the breadcrumb steps
 * back.
 */
export function CompanyOverview({ selection }: { selection: CompanySelection }) {
  const { t } = useT("company");
  const wsId = useWorkspaceId();
  const slug = useWorkspaceSlug();
  const isAdmin = useCompanyAdmin();
  const peek = useIssuePeekActions();
  const queryClient = useQueryClient();
  const { pathname, push } = useNavigation();
  const { data: floors = [], isPending: floorsPending } = useQuery(companyFloorsOptions(wsId));
  const { data: squadsAll = [], isSuccess: squadsLoaded, isPending: squadsPending } = useQuery(squadListOptions(wsId));
  const { data: agentsAll = [] } = useQuery(agentListOptions(wsId));
  const updateFloor = useUpdateCompanyFloor();
  const setSeats = useSetCompanySeats();

  const [editingFloor, setEditingFloor] = useState<CompanyFloor | "new" | null>(null);
  const [floorToDelete, setFloorToDelete] = useState<CompanyFloor | null>(null);
  const [creatingSquad, setCreatingSquad] = useState(false);

  const squads = useMemo(() => squadsAll.filter((squad) => !squad.archived_at), [squadsAll]);
  const agents = useMemo(() => agentsAll.filter((agent) => !agent.archived_at), [agentsAll]);
  const sortedFloors = useMemo(() => [...floors].sort((a, b) => a.position - b.position), [floors]);
  // Live squads seated on each floor. The floor delete dialog states this count.
  const seatedByFloor = useMemo(() => {
    const counts = new Map<string, number>();
    for (const squad of squads) {
      if (squad.floor_id) counts.set(squad.floor_id, (counts.get(squad.floor_id) ?? 0) + 1);
    }
    return counts;
  }, [squads]);

  const departments = useMemo<Department[]>(() => {
    const list: Department[] = sortedFloors.map((floor) => ({
      id: floor.id,
      name: floor.name,
      squads: squads.filter((squad) => squad.floor_id === floor.id),
    }));
    const unseated = squads.filter((squad) => !squad.floor_id);
    if (unseated.length > 0) {
      list.push({ id: UNSEATED_DEPARTMENT, name: t(($) => $.unseated), squads: unseated });
    }
    return list;
  }, [sortedFloors, squads, t]);

  // A squad drill-down implies its department even when the URL names only the squad.
  const openSquad = squads.find((squad) => squad.id === selection.squad) ?? null;
  const departmentId =
    selection.department ?? (openSquad ? (openSquad.floor_id ?? UNSEATED_DEPARTMENT) : null);
  const department = departments.find((d) => d.id === departmentId) ?? null;
  const openAgent = selection.squad ? (agents.find((agent) => agent.id === selection.agent) ?? null) : null;
  const depth = companyDepth({ ...selection, department: departmentId });

  const go = (next: Partial<CompanySelection>) =>
    push(`${pathname}${companySelectionQuery({ ...selection, ...next })}`);
  const selectDepartment = (id: string) => go({ department: id, squad: null, agent: null });
  const selectSquad = (squad: Squad) =>
    go({ department: squad.floor_id ?? UNSEATED_DEPARTMENT, squad: squad.id, agent: null });
  const selectAgent = (id: string) => go({ agent: id });
  const projectHref = useMemo(
    () => (slug ? (projectId: string) => paths.workspace(slug).projectDetail(projectId) : undefined),
    [slug],
  );

  const crumbs: { label: string; onClick?: () => void }[] = [
    { label: t(($) => $.title), onClick: depth > 0 ? () => go({ department: null, squad: null, agent: null }) : undefined },
  ];
  if (department) {
    crumbs.push({
      label: department.name,
      onClick: depth > 1 ? () => go({ squad: null, agent: null }) : undefined,
    });
  }
  if (openSquad) {
    crumbs.push({ label: openSquad.name, onClick: openAgent ? () => go({ agent: null }) : undefined });
  }
  if (openAgent) crumbs.push({ label: openAgent.name });

  const detailShown = depth >= 2;
  const shows = (level: number) => depth === level;

  const moveFloor = (floor: CompanyFloor, direction: -1 | 1) => {
    const index = sortedFloors.findIndex((f) => f.id === floor.id);
    const target = sortedFloors[index + direction];
    if (!target) return;
    updateFloor.mutate(
      { id: floor.id, position: target.position },
      { onError: () => toast.error(t(($) => $.department_move_failed)) },
    );
  };

  // A new squad joins the department it was made in when that department has a free room.
  const handleSquadCreated = async (squad: Squad) => {
    const target = isAdmin && departmentId && departmentId !== UNSEATED_DEPARTMENT ? departmentId : null;
    if (target) {
      const slot = firstFreeSlot(squadsAll, target);
      if (slot === null) {
        toast.error(t(($) => $.department_full));
      } else {
        try {
          await setSeats.mutateAsync([{ squad_id: squad.id, floor_id: target, slot }]);
        } catch {
          toast.error(t(($) => $.squad_move_failed));
        }
      }
    }
    queryClient.invalidateQueries({ queryKey: workspaceKeys.squads(wsId) });
    go({ department: target ?? UNSEATED_DEPARTMENT, squad: squad.id, agent: null });
  };

  return (
    <div className="flex min-h-0 flex-1 flex-col">
      {depth > 0 ? (
        <nav
          aria-label={t(($) => $.breadcrumb)}
          className="flex min-w-0 shrink-0 items-center gap-1 border-b border-surface-border bg-surface/60 px-4 py-1.5"
        >
          {crumbs.map((crumb, index) => (
            <span key={index} className="flex min-w-0 items-center gap-1">
              {index > 0 ? (
                <ChevronRight aria-hidden="true" className="size-3.5 shrink-0 text-faint-foreground" />
              ) : null}
              {crumb.onClick ? (
                <TruncatedTooltip content={crumb.label}>
                  <button
                    type="button"
                    onClick={crumb.onClick}
                    className="inline-flex max-w-52 items-center gap-1.5 truncate rounded-md px-1.5 py-0.5 text-label text-muted-foreground transition-colors hover:bg-surface-hover hover:text-foreground outline-none focus-visible:outline-2 focus-visible:outline-solid focus-visible:outline-ring motion-reduce:transition-none"
                  >
                    {index === 0 ? <Building2 aria-hidden="true" className="size-3.5 shrink-0" /> : null}
                    <span className="truncate">{crumb.label}</span>
                  </button>
                </TruncatedTooltip>
              ) : (
                <TruncatedTooltip content={crumb.label}>
                  <span className="max-w-64 truncate px-1.5 py-0.5 text-label font-medium text-foreground">
                    {crumb.label}
                  </span>
                </TruncatedTooltip>
              )}
            </span>
          ))}
        </nav>
      ) : null}

      <div className="flex min-h-0 flex-1">
        <aside
          aria-label={t(($) => $.departments)}
          className={cn(
            "w-full shrink-0 flex-col border-r border-surface-border bg-surface/40 md:w-56 lg:w-60",
            depth === 0 ? "flex" : "hidden md:flex",
          )}
        >
          <div className="flex h-10 shrink-0 items-center justify-between gap-2 border-b border-border/60 px-3">
            <div className="flex min-w-0 items-center gap-2">
              <h2 className="truncate text-caption font-medium text-muted-foreground">
                {t(($) => $.departments)}
              </h2>
              {!floorsPending ? (
                <span className="shrink-0 rounded-md bg-muted px-1.5 py-0.5 text-micro font-medium tabular-nums text-muted-foreground">
                  {departments.length}
                </span>
              ) : null}
            </div>
            {isAdmin ? (
              <Button
                variant="ghost"
                size="icon-xs"
                aria-label={t(($) => $.department_add)}
                onClick={() => setEditingFloor("new")}
              >
                <Plus />
              </Button>
            ) : null}
          </div>

          <div className="scrollbar-slim flex min-h-0 flex-1 flex-col gap-0.5 overflow-y-auto p-2">
            {floorsPending ? (
              <div className="flex flex-col gap-1.5 p-1">
                <Skeleton className="h-12 w-full rounded-lg" />
                <Skeleton className="h-12 w-full rounded-lg" />
                <Skeleton className="h-12 w-full rounded-lg" />
                <Skeleton className="h-12 w-full rounded-lg" />
              </div>
            ) : departments.length === 0 ? (
              <div className="flex flex-1 flex-col items-center justify-center gap-2 px-3 py-8 text-center">
                <span
                  aria-hidden="true"
                  className="flex size-9 items-center justify-center rounded-lg bg-muted/70 text-faint-foreground"
                >
                  <Building2 className="size-4" />
                </span>
                <p className="text-caption text-muted-foreground">{t(($) => $.insights_departments_empty)}</p>
              </div>
            ) : (
              departments.map((d) => {
                const floor = sortedFloors.find((f) => f.id === d.id) ?? null;
                const index = floor ? sortedFloors.indexOf(floor) : -1;
                const selected = departmentId === d.id;
                const isUnseated = d.id === UNSEATED_DEPARTMENT;
                return (
                  <div key={d.id} className="group/dept relative flex items-center gap-0.5">
                    {selected ? (
                      <span
                        aria-hidden="true"
                        className="pointer-events-none absolute top-2 bottom-2 left-0.5 w-0.5 rounded-full bg-brand"
                      />
                    ) : null}
                    <TruncatedTooltip content={d.name} side="right">
                      <button
                        type="button"
                        aria-current={selected ? "true" : undefined}
                        onClick={() => selectDepartment(d.id)}
                        className={cn(
                          "flex min-w-0 flex-1 items-center gap-2.5 rounded-lg px-2.5 py-2 text-left transition-colors outline-none focus-visible:outline-2 focus-visible:outline-solid focus-visible:outline-ring motion-reduce:transition-none",
                          selected
                            ? "bg-surface-selected text-surface-selected-foreground hover:bg-surface-selected"
                            : "text-foreground hover:bg-surface-hover",
                        )}
                      >
                        <span
                          aria-hidden="true"
                          className={cn(
                            "flex size-7 shrink-0 items-center justify-center rounded-md transition-colors motion-reduce:transition-none",
                            selected
                              ? "bg-brand/12 text-brand"
                              : "bg-muted text-muted-foreground group-hover/dept:text-foreground",
                          )}
                        >
                          {isUnseated ? <Layers className="size-3.5" /> : <Building2 className="size-3.5" />}
                        </span>
                        <span className="flex min-w-0 flex-1 flex-col">
                          <span className={cn("truncate text-label", selected ? "font-semibold" : "font-medium")}>
                            {d.name}
                          </span>
                          <span className="truncate text-caption tabular-nums text-muted-foreground">
                            {t(($) => $.summary_squads, { count: d.squads.length })}
                          </span>
                        </span>
                        <ChevronRight
                          aria-hidden="true"
                          className={cn(
                            "size-3.5 shrink-0 transition-opacity motion-reduce:transition-none",
                            selected ? "text-brand opacity-100" : "text-faint-foreground opacity-0 group-hover/dept:opacity-70",
                          )}
                        />
                      </button>
                    </TruncatedTooltip>
                    {isAdmin && floor ? (
                      <DropdownMenu>
                        <DropdownMenuTrigger
                          render={
                            <Button
                              variant="ghost"
                              size="icon-xs"
                              aria-label={t(($) => $.department_menu, { name: floor.name })}
                              className="shrink-0 opacity-0 transition-opacity group-hover/dept:opacity-100 group-focus-within/dept:opacity-100 data-[popup-open]:opacity-100 motion-reduce:transition-none"
                            />
                          }
                        >
                          <MoreHorizontal />
                        </DropdownMenuTrigger>
                        <DropdownMenuContent align="start" className="min-w-44">
                          <DropdownMenuItem onClick={() => setEditingFloor(floor)}>
                            <Pencil />
                            {t(($) => $.department_rename)}
                          </DropdownMenuItem>
                          <DropdownMenuItem disabled={index <= 0} onClick={() => moveFloor(floor, -1)}>
                            <ArrowUp />
                            {t(($) => $.department_move_up)}
                          </DropdownMenuItem>
                          <DropdownMenuItem disabled={index >= sortedFloors.length - 1} onClick={() => moveFloor(floor, 1)}>
                            <ArrowDown />
                            {t(($) => $.department_move_down)}
                          </DropdownMenuItem>
                          <DropdownMenuItem
                            variant="destructive"
                            disabled={!squadsLoaded}
                            onClick={() => setFloorToDelete(floor)}
                          >
                            <Trash2 />
                            {t(($) => $.department_delete)}
                          </DropdownMenuItem>
                        </DropdownMenuContent>
                      </DropdownMenu>
                    ) : null}
                  </div>
                );
              })
            )}
          </div>
        </aside>

        <section
          aria-label={t(($) => $.squads)}
          className={cn(
            "w-full shrink-0 flex-col border-r border-surface-border bg-surface/20 md:w-56 lg:w-64",
            shows(1) ? "flex" : "hidden md:flex",
          )}
        >
          <div className="flex h-10 shrink-0 items-center justify-between gap-2 border-b border-border/60 px-3">
            <div className="flex min-w-0 items-center gap-2">
              <h2 className="truncate text-caption font-medium text-muted-foreground">{t(($) => $.squads)}</h2>
              {department && !squadsPending ? (
                <span className="shrink-0 rounded-md bg-muted px-1.5 py-0.5 text-micro font-medium tabular-nums text-muted-foreground">
                  {department.squads.length}
                </span>
              ) : null}
            </div>
            <Button variant="ghost" size="icon-xs" aria-label={t(($) => $.squad_add)} onClick={() => setCreatingSquad(true)}>
              <Plus />
            </Button>
          </div>

          <div className="scrollbar-slim flex min-h-0 flex-1 flex-col gap-0.5 overflow-y-auto p-2">
            {squadsPending && department ? (
              <div className="flex flex-col gap-1.5 p-1">
                <Skeleton className="h-12 w-full rounded-lg" />
                <Skeleton className="h-12 w-full rounded-lg" />
                <Skeleton className="h-12 w-full rounded-lg" />
              </div>
            ) : !department ? (
              <div className="flex flex-1 flex-col items-center justify-center gap-2 px-4 py-10 text-center">
                <span
                  aria-hidden="true"
                  className="flex size-9 items-center justify-center rounded-lg bg-muted/70 text-faint-foreground"
                >
                  <Users className="size-4" />
                </span>
                <p className="text-caption leading-relaxed text-muted-foreground">{t(($) => $.pick_department)}</p>
              </div>
            ) : department.squads.length === 0 ? (
              <div className="flex flex-1 flex-col items-center justify-center gap-2 px-4 py-10 text-center">
                <span
                  aria-hidden="true"
                  className="flex size-9 items-center justify-center rounded-lg bg-muted/70 text-faint-foreground"
                >
                  <Users className="size-4" />
                </span>
                <p className="text-caption leading-relaxed text-muted-foreground">{t(($) => $.no_squads)}</p>
              </div>
            ) : (
              department.squads.map((squad) => {
                const selected = openSquad?.id === squad.id;
                return (
                  <div key={squad.id} className="group/squad relative flex items-center">
                    {selected ? (
                      <span
                        aria-hidden="true"
                        className="pointer-events-none absolute top-2 bottom-2 left-0.5 w-0.5 rounded-full bg-brand"
                      />
                    ) : null}
                    <TruncatedTooltip content={squad.name} side="right">
                      <button
                        type="button"
                        aria-current={selected ? "true" : undefined}
                        onClick={() => selectSquad(squad)}
                        className={cn(
                          "flex min-w-0 flex-1 items-center gap-2.5 rounded-lg px-2.5 py-2 text-left transition-colors outline-none focus-visible:outline-2 focus-visible:outline-solid focus-visible:outline-ring motion-reduce:transition-none",
                          selected
                            ? "bg-surface-selected text-surface-selected-foreground hover:bg-surface-selected"
                            : "text-foreground hover:bg-surface-hover",
                        )}
                      >
                        <ActorAvatarBase
                          name={squad.name}
                          initials={squad.name.slice(0, 2).toUpperCase()}
                          avatarUrl={squad.avatar_url ? resolvePublicFileUrl(squad.avatar_url) : null}
                          isSquad
                          size="sm"
                        />
                        <span className="flex min-w-0 flex-1 flex-col">
                          <span className={cn("truncate text-label", selected ? "font-semibold" : "font-medium")}>
                            {squad.name}
                          </span>
                          <span className="truncate text-caption tabular-nums text-muted-foreground">
                            {t(($) => $.member_count, { count: squad.member_count ?? 0 })}
                          </span>
                        </span>
                        <ChevronRight
                          aria-hidden="true"
                          className={cn(
                            "size-3.5 shrink-0 transition-opacity motion-reduce:transition-none",
                            selected ? "text-brand opacity-100" : "text-faint-foreground opacity-0 group-hover/squad:opacity-70",
                          )}
                        />
                      </button>
                    </TruncatedTooltip>
                  </div>
                );
              })
            )}
          </div>
        </section>

        <main
          className={cn(
            "@container scrollbar-slim min-w-0 flex-1 overflow-y-auto bg-page-canvas",
            detailShown ? "flex flex-col" : "hidden md:flex md:flex-col",
          )}
        >
          <div className="mx-auto w-full max-w-6xl p-5 pb-chat-launcher @2xl:p-6">
            {openSquad && openAgent ? (
              <div key={openAgent.id} className="animate-inbox-enter-fade">
                <CompanyAgentDetail
                  wsId={wsId}
                  agentId={openAgent.id}
                  onArchived={() => go({ agent: null })}
                />
              </div>
            ) : openSquad ? (
              <div key={openSquad.id} className="animate-inbox-enter-fade">
                <CompanySquadDetail
                  wsId={wsId}
                  squad={openSquad}
                  floors={sortedFloors}
                  squads={squadsAll}
                  departmentId={departmentId ?? UNSEATED_DEPARTMENT}
                  canSeat={isAdmin}
                  onOpenAgent={selectAgent}
                  onOpenIssue={(issueId) => peek?.open(issueId)}
                  onDeleted={() => go({ squad: null, agent: null })}
                  onMoved={(next) => go({ department: next })}
                />
              </div>
            ) : (
              <CompanyInsights
                departments={departments}
                squads={squads}
                agents={agents}
                department={department}
                onSelectSquad={selectSquad}
                projectHref={projectHref}
              />
            )}
          </div>
        </main>
      </div>

      {editingFloor ? (
        <FloorNameDialog
          floor={editingFloor === "new" ? null : editingFloor}
          onClose={() => setEditingFloor(null)}
          onSaved={(saved) => {
            if (editingFloor === "new") selectDepartment(saved.id);
          }}
        />
      ) : null}

      {creatingSquad ? (
        <CreateSquadModal onClose={() => setCreatingSquad(false)} onCreated={handleSquadCreated} />
      ) : null}

      {floorToDelete ? (
        <FloorDeleteDialog
          floor={floorToDelete}
          seatedCount={seatedByFloor.get(floorToDelete.id) ?? 0}
          onClose={() => setFloorToDelete(null)}
          onDeleted={(deleted) => {
            setFloorToDelete(null);
            if (departmentId === deleted.id) go({ department: null, squad: null, agent: null });
          }}
        />
      ) : null}
    </div>
  );
}
