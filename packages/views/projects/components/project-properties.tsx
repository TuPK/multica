"use client";

import type { ReactNode } from "react";
import { Check, Lock } from "@delegora/ui/icons";
import { cn } from "@delegora/ui/lib/utils";
import { Switch } from "@delegora/ui/components/ui/switch";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from "@delegora/ui/components/ui/dropdown-menu";
import type { Project, ProjectPriority, ProjectStatus, UpdateProjectRequest } from "@delegora/core/types";
import { PROJECT_PRIORITY_ORDER, PROJECT_STATUS_CONFIG, PROJECT_STATUS_ORDER } from "@delegora/core/projects/config";
import { useActorName } from "@delegora/core/workspace/hooks";
import { ActorAvatar } from "../../common/actor-avatar";
import { PriorityIcon } from "../../issues/components/priority-icon";
import { ObjectPanelSection, ObjectProperty } from "../../layout/object-page";
import { useT } from "../../i18n";
import { useFormatRelativeDate, useProjectPriorityLabels, useProjectStatusLabels } from "./labels";
import { ProjectAccessControl } from "./project-access";
import { ProjectDueDatePicker } from "./project-due-date-picker";
import { ProjectLeadPicker } from "./project-lead-picker";
import { ProjectStartDatePicker } from "./project-start-date-picker";

const PROPERTY_TRIGGER =
  "flex min-w-0 items-center gap-1.5 rounded-sm text-caption outline-none transition-colors hover:text-foreground focus-visible:ring-2 focus-visible:ring-ring/50";

/** The project's editable properties, as the panel section every object page opens with. */
export function ProjectPropertiesPanel({
  project,
  onUpdate,
  onStatusChange,
  readOnly = false,
  canManageAutoApprove = false,
}: {
  project: Project;
  onUpdate: (data: UpdateProjectRequest) => void;
  onStatusChange: (status: ProjectStatus) => void;
  /** Shows each property as it is, with nothing to open (a guest's view). */
  readOnly?: boolean;
  /** Only owners and admins may let agent intents on the project run without a review. */
  canManageAutoApprove?: boolean;
}) {
  const { t } = useT("projects");
  const { getActorName } = useActorName();
  const statusLabels = useProjectStatusLabels();
  const priorityLabels = useProjectPriorityLabels();
  const formatRelativeDate = useFormatRelativeDate();

  const field = (control: ReactNode) =>
    readOnly ? (
      <>
        <div inert className="flex min-w-0 flex-1 items-center">{control}</div>
        <Lock className="size-3 shrink-0 text-faint-foreground" aria-hidden="true" />
      </>
    ) : (
      control
    );

  return (
    <div data-testid="project-properties">
      <ObjectPanelSection title={t(($) => $.detail.section_properties)}>
        <ObjectProperty label={t(($) => $.table.status)}>
          {field(
            <DropdownMenu>
              <DropdownMenuTrigger
                render={
                  <button type="button" className={PROPERTY_TRIGGER}>
                    <span className={cn("size-2 shrink-0 rounded-full", PROJECT_STATUS_CONFIG[project.status].dotColor)} />
                    <span className="truncate">{statusLabels[project.status]}</span>
                  </button>
                }
              />
              <DropdownMenuContent align="start" className="w-44">
                {PROJECT_STATUS_ORDER.map((s) => (
                  <DropdownMenuItem key={s} onClick={() => onStatusChange(s as ProjectStatus)}>
                    <span className={cn("size-2 rounded-full", PROJECT_STATUS_CONFIG[s].dotColor)} />
                    <span>{statusLabels[s]}</span>
                    {s === project.status && <Check className="ml-auto h-3.5 w-3.5" />}
                  </DropdownMenuItem>
                ))}
              </DropdownMenuContent>
            </DropdownMenu>,
          )}
        </ObjectProperty>
        <ObjectProperty label={t(($) => $.table.priority)}>
          {field(
            <DropdownMenu>
              <DropdownMenuTrigger
                render={
                  <button type="button" className={PROPERTY_TRIGGER}>
                    <PriorityIcon priority={project.priority} />
                    <span className="truncate">{priorityLabels[project.priority]}</span>
                  </button>
                }
              />
              <DropdownMenuContent align="start" className="w-44">
                {PROJECT_PRIORITY_ORDER.map((p) => (
                  <DropdownMenuItem key={p} onClick={() => onUpdate({ priority: p as ProjectPriority })}>
                    <PriorityIcon priority={p} />
                    <span>{priorityLabels[p]}</span>
                    {p === project.priority && <Check className="ml-auto h-3.5 w-3.5" />}
                  </DropdownMenuItem>
                ))}
              </DropdownMenuContent>
            </DropdownMenu>,
          )}
        </ObjectProperty>
        <ObjectProperty label={t(($) => $.table.lead)}>
          {field(
            <ProjectLeadPicker
              project={project}
              handleUpdate={onUpdate}
              renderTrigger={(leadName) => (
                <button type="button" className={PROPERTY_TRIGGER}>
                  {project.lead_type && project.lead_id ? (
                    <>
                      <ActorAvatar actorType={project.lead_type} actorId={project.lead_id} size="sm" enableHoverCard showStatusDot />
                      <span className="truncate">{leadName}</span>
                    </>
                  ) : (
                    <span className="text-muted-foreground">{t(($) => $.lead.no_lead)}</span>
                  )}
                </button>
              )}
            />,
          )}
        </ObjectProperty>
        <ObjectProperty label={t(($) => $.access.label)}>
          {field(<ProjectAccessControl project={project} />)}
        </ObjectProperty>
        <ObjectProperty label={t(($) => $.detail.prop_auto_approve)}>
          {field(
            <div className="flex min-w-0 flex-col gap-1">
              <Switch
                checked={project.auto_approve_intents === true}
                disabled={!canManageAutoApprove}
                aria-label={t(($) => $.detail.prop_auto_approve)}
                onCheckedChange={(checked) => onUpdate({ auto_approve_intents: checked })}
              />
              <p className="text-caption text-muted-foreground">{t(($) => $.detail.auto_approve_hint)}</p>
            </div>,
          )}
        </ObjectProperty>
        <ObjectProperty label={t(($) => $.detail.prop_start_date)}>
          {field(<ProjectStartDatePicker startDate={project.start_date} onUpdate={onUpdate} />)}
        </ObjectProperty>
        <ObjectProperty label={t(($) => $.detail.prop_due_date)}>
          {field(<ProjectDueDatePicker dueDate={project.due_date} onUpdate={onUpdate} />)}
        </ObjectProperty>
        {project.archived_at && (
          <ObjectProperty label={t(($) => $.archive.prop_label)}>
            <span className="tabular-nums">{formatRelativeDate(project.archived_at)}</span>
            {project.archived_by_type && project.archived_by_id && (
              <>
                <span className="text-muted-foreground">·</span>
                <ActorAvatar actorType={project.archived_by_type} actorId={project.archived_by_id} size="sm" enableHoverCard />
                <span className="truncate">{getActorName(project.archived_by_type, project.archived_by_id)}</span>
              </>
            )}
          </ObjectProperty>
        )}
        {readOnly && (
          <p className="pt-2 text-caption text-muted-foreground">{t(($) => $.detail.guest_readonly_note)}</p>
        )}
      </ObjectPanelSection>
    </div>
  );
}
