"use client";

import { useRef, useState } from "react";
import { toast } from "sonner";
import { PRIORITY_DISPLAY_ORDER } from "@delegora/core/issues/config";
import { useCreateIssue } from "@delegora/core/issues/mutations";
import { useRoomWorkflowCheck, useRoomWorkflowPolicy } from "@delegora/core/issue-workflows/hooks";
import { findSquadProject } from "@delegora/core/company";
import { projectListOptions } from "@delegora/core/projects/queries";
import { useWorkspaceId } from "@delegora/core/hooks";
import { useQuery } from "@tanstack/react-query";
import type { Agent, IssuePriority, IssueStatus, RoomWorkflowCheck } from "@delegora/core/types";
import { Button } from "@delegora/ui/components/ui/button";
import { Input } from "@delegora/ui/components/ui/input";
import { Label } from "@delegora/ui/components/ui/label";
import { Popover, PopoverContent, PopoverTrigger } from "@delegora/ui/components/ui/popover";
import { Switch } from "@delegora/ui/components/ui/switch";
import { FileUploadButton } from "@delegora/ui/components/common/file-upload-button";
import { useT } from "../../i18n";
import { ContentEditor, type ContentEditorRef } from "../../editor/content-editor";
import { FileDropOverlay } from "../../editor/file-drop-overlay";
import { useLocalEditorUploads } from "../../editor/use-local-editor-uploads";
import { PillButton } from "../../common/pill-button";
import { PriorityIcon } from "../../issues/components/priority-icon";
import { ProjectPicker } from "../../projects/components/project-picker";
import { RunQueueWaitPicker } from "../../issues/components/run-queue-control";
import { useRunQueueApply } from "../../issues/components/use-run-queue-apply";
import { StatusPicker } from "../../issues/components/pickers/status-picker";
import { priorityLabel } from "../../issues/utils/priority-label";
import {
  parseRoomWorkflowRefusal,
  RoomWorkflowPrompt,
  shouldPromptForRoomWorkflow,
} from "../../issues/components/room-workflow-prompt";

/**
 * A quick issue form, handed to the agent by default. Handing it over starts the
 * issue as `todo` so the agent picks it up; without that it waits in the backlog.
 * The status picker overrides that default, offering the project's workflow
 * columns, or the workspace statuses when the issue has no project.
 */
export function CompanyAgentNewIssue({
  agent,
  projectId,
  onCreated,
  onCancel,
}: {
  agent: Agent;
  projectId?: string;
  /** Called with the new issue's id once it exists. */
  onCreated: (issueId: string) => void;
  onCancel: () => void;
}) {
  const { t } = useT("issues");
  const create = useCreateIssue();
  const [title, setTitle] = useState("");
  const descriptionRef = useRef<ContentEditorRef>(null);
  const uploads = useLocalEditorUploads(descriptionRef);
  const [priority, setPriority] = useState<IssuePriority>("none");
  const [assign, setAssign] = useState(true);
  // Unset until the user picks, so the status follows the assign switch by default.
  const [chosenStatus, setChosenStatus] = useState<IssueStatus | null>(null);
  // Starts from the project the panel was opened in; the picker can move the issue elsewhere.
  const [chosenProject, setChosenProject] = useState<string | null>(projectId ?? null);
  // An issue handed to an agent of a squad with a project belongs to that project.
  const wsId = useWorkspaceId();
  const { data: projects = [] } = useQuery(projectListOptions(wsId));
  const squadProject = assign ? findSquadProject(projects, agent.home_squad_id) : undefined;
  const effectiveProjectId = squadProject ? squadProject.id : chosenProject;
  const status: IssueStatus = chosenStatus ?? (assign ? "todo" : "backlog");
  // Only backlog issues join the run queue; the control is hidden for other statuses.
  const [queued, setQueued] = useState(false);
  const [queueOpen, setQueueOpen] = useState(false);
  const [waits, setWaits] = useState<string[]>([]);
  const [roomPrompt, setRoomPrompt] = useState<RoomWorkflowCheck | null>(null);
  const { apply, dialog } = useRunQueueApply();
  const { check: roomWorkflowCheck } = useRoomWorkflowCheck(
    wsId,
    {
      projectId: effectiveProjectId,
      assigneeType: assign ? "agent" : null,
      assigneeId: assign ? agent.id : null,
    },
    assign,
  );
  const { policy: roomWorkflowPolicy } = useRoomWorkflowPolicy(wsId);

  const executeSubmit = () => {
    const trimmed = title.trim();
    if (!trimmed || create.isPending || uploads.gate.isBlocked()) return;
    const description = descriptionRef.current?.getMarkdown().trim() ?? "";
    const attachmentIds = uploads.attachmentIdsIn(description);
    const queueNew = queued && status === "backlog";
    create.mutate(
      {
        title: trimmed,
        ...(description ? { description } : {}),
        ...(attachmentIds.length > 0 ? { attachment_ids: attachmentIds } : {}),
        priority,
        status,
        ...(assign ? { assignee_type: "agent" as const, assignee_id: agent.id } : {}),
        ...(effectiveProjectId ? { project_id: effectiveProjectId } : {}),
      },
      {
        onSuccess: (issue) => {
          toast.success(t(($) => $.company.new_created, { identifier: issue.identifier }));
          if (!queueNew) {
            onCreated(issue.id);
            return;
          }
          // The form stays mounted until the queue is written, so a confirmation
          // about starting runs now can be answered here.
          const done = () => onCreated(issue.id);
          void apply([issue.id], { queued: true, afterIssueIds: waits }, { onDone: done, onCancel: done });
        },
        onError: (err) => {
          const roomRefusal = parseRoomWorkflowRefusal(
            err,
            roomWorkflowCheck?.squadId ?? agent.home_squad_id ?? null,
          );
          if (roomRefusal) {
            setRoomPrompt(roomRefusal);
            return;
          }
          toast.error(t(($) => $.company.new_failed));
        },
      },
    );
  };

  const submit = () => {
    const trimmed = title.trim();
    if (!trimmed || create.isPending || uploads.gate.isBlocked()) return;
    if (assign && shouldPromptForRoomWorkflow(roomWorkflowCheck, roomWorkflowPolicy)) {
      setRoomPrompt(roomWorkflowCheck);
      return;
    }
    executeSubmit();
  };

  return (
    <form
      className="flex min-h-0 flex-1 flex-col gap-3 overflow-y-auto p-4"
      onSubmit={(event) => {
        event.preventDefault();
        submit();
      }}
    >
      <div className="flex flex-col gap-1.5">
        <Label htmlFor="company-new-issue-title">{t(($) => $.company.new_title)}</Label>
        <Input id="company-new-issue-title" autoFocus value={title} onChange={(event) => setTitle(event.target.value)} />
      </div>
      <div className="flex flex-col gap-1.5">
        <Label>{t(($) => $.company.new_description)}</Label>
        <div
          {...uploads.dropZoneProps}
          className="relative max-h-64 min-h-28 overflow-y-auto rounded-md border bg-background px-3 py-2 transition-colors focus-within:border-input"
        >
          <ContentEditor
            ref={descriptionRef}
            placeholder={t(($) => $.company.new_description)}
            onUploadFile={uploads.onUploadFile}
            onUploadingChange={uploads.gate.onUploadingChange}
            attachments={uploads.attachments}
            debounceMs={150}
          />
          {uploads.isDragOver && <FileDropOverlay />}
        </div>
        <div className="flex justify-end">
          <FileUploadButton onSelect={uploads.uploadFile} multiple />
        </div>
      </div>
      <div className="flex flex-col gap-1.5">
        <span className="text-caption font-medium">{t(($) => $.detail.prop_status)}</span>
        <div>
          <StatusPicker
            status={status}
            projectId={effectiveProjectId}
            onUpdate={(updates) => {
              if (updates.status) setChosenStatus(updates.status);
            }}
            triggerRender={<PillButton />}
            align="start"
          />
        </div>
      </div>
      <div className="flex flex-col gap-1.5">
        <span className="text-caption font-medium">{t(($) => $.detail.prop_project)}</span>
        <div>
          <ProjectPicker
            projectId={effectiveProjectId}
            onUpdate={(updates) => {
              if ("project_id" in updates) setChosenProject(updates.project_id ?? null);
            }}
            disabled={!!squadProject}
            triggerRender={<PillButton disabled={!!squadProject} />}
            align="start"
          />
        </div>
      </div>
      <div className="flex flex-col gap-1.5">
        <span className="text-caption font-medium">{t(($) => $.company.new_priority)}</span>
        <div className="flex flex-wrap gap-1.5">
          {PRIORITY_DISPLAY_ORDER.map((value) => (
            <Button
              key={value}
              type="button"
              size="xs"
              variant={priority === value ? "secondary" : "outline"}
              aria-pressed={priority === value}
              onClick={() => setPriority(value)}
            >
              <PriorityIcon priority={value} />
              {priorityLabel(value, t)}
            </Button>
          ))}
        </div>
      </div>
      <div className="flex items-center gap-2">
        <Switch id="company-new-issue-assign" checked={assign} onCheckedChange={setAssign} />
        <Label htmlFor="company-new-issue-assign">{t(($) => $.company.new_assign, { name: agent.name })}</Label>
      </div>
      {status === "backlog" ? (
        <div className="flex flex-col gap-1.5">
          <span className="text-caption font-medium">{t(($) => $.run_queue.label)}</span>
          <div>
            <Popover open={queueOpen} onOpenChange={setQueueOpen}>
              <PopoverTrigger render={<PillButton />}>
                {queued ? t(($) => $.run_queue.queued) : t(($) => $.run_queue.queue)}
              </PopoverTrigger>
              <PopoverContent align="start" className="w-80 gap-0 p-0">
                <div className="flex items-center justify-between gap-2 border-b px-2.5 py-2">
                  <Label htmlFor="company-new-issue-queue">{t(($) => $.company.new_queue)}</Label>
                  <Switch id="company-new-issue-queue" checked={queued} onCheckedChange={setQueued} />
                </div>
                {queued ? (
                  <>
                    <RunQueueWaitPicker excludeIds={[]} waits={waits} onChange={setWaits} />
                    <div className="border-t px-2.5 py-2 text-caption text-muted-foreground">
                      {waits.length === 0
                        ? t(($) => $.run_queue.none_selected)
                        : t(($) => $.run_queue.selected_count, { count: waits.length })}
                    </div>
                  </>
                ) : null}
              </PopoverContent>
            </Popover>
          </div>
        </div>
      ) : null}
      <div className="mt-auto flex justify-end gap-2">
        <Button type="button" variant="ghost" onClick={onCancel}>
          {t(($) => $.company.new_cancel)}
        </Button>
        <Button type="submit" disabled={!title.trim() || create.isPending || uploads.gate.uploading}>
          {t(($) => $.company.new_create)}
        </Button>
      </div>
      {dialog}
      <RoomWorkflowPrompt
        open={roomPrompt !== null}
        onOpenChange={(open) => {
          if (!open) setRoomPrompt(null);
        }}
        refusal={roomPrompt}
        onResolved={() => {
          setRoomPrompt(null);
          executeSubmit();
        }}
        onNavigateAway={onCancel}
      />
    </form>
  );
}
