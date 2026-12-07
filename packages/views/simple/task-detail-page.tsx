"use client";

import { useId, useMemo, useState, type FormEvent } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import {
  AlertCircle,
  ArrowLeft,
  ArrowUpRight,
  CheckCircle2,
  Loader2,
  RotateCcw,
} from "@delegora/ui/icons";
import { toast } from "sonner";
import { api } from "@delegora/core/api";
import {
  collectDeliverableFiles,
  deliverableInventoryFromAttachments,
  mergeDeliverableSources,
} from "@delegora/core/attachments/deliverables";
import { useCanonicalIssue } from "@delegora/core/issues/canonical-id";
import { useCreateComment, useUpdateIssue } from "@delegora/core/issues/mutations";
import { isSignoffRequired } from "@delegora/core/packs/fork";
import {
  issueAttachmentsOptions,
  issueKeys,
  issueTasksOptions,
  issueTimelineOptions,
} from "@delegora/core/issues/queries";
import { issueRouteRef, useWorkspacePaths } from "@delegora/core/paths";
import {
  trackSimpleTaskMarkedDone,
  type SimpleTaskState,
} from "@delegora/core/simple";
import { Alert, AlertDescription, AlertTitle } from "@delegora/ui/components/ui/alert";
import { Badge } from "@delegora/ui/components/ui/badge";
import { Button } from "@delegora/ui/components/ui/button";
import { Card, CardContent, CardHeader, CardTitle } from "@delegora/ui/components/ui/card";
import { Label } from "@delegora/ui/components/ui/label";
import { Skeleton } from "@delegora/ui/components/ui/skeleton";
import { Textarea } from "@delegora/ui/components/ui/textarea";
import { formatBytes } from "../common/format-bytes";
import { ReadonlyContent } from "../editor/readonly-content";
import { fileIcon } from "../editor/utils/file-icon";
import { useT } from "../i18n";
import { useOpenAttachment } from "../issues/components/deliverables/use-open-attachment";
import { PageHeader } from "../layout/page-header";
import { AppLink } from "../navigation";
import {
  classifySimpleTask,
  findLastAssistantComment,
  findMissingInputItems,
  invalidateSimpleTaskLists,
  isLatestTaskFailed,
  resolveAssigneeSquadName,
  SIMPLE_STATE_BADGE_VARIANT,
  useSimpleTaskContext,
} from "./use-simple-tasks";
import { GateChecks } from "./gate-checks";

export interface TaskDetailPageProps {
  issueRef: string;
}

/**
 * Simple-mode task detail page: shows plain-language status, the latest
 * assistant reply and deliverable files, missing-input prompts, failed-run
 * retry, "Request changes" comments, "Done" completion, and a link to the full
 * issue view without displaying issue identifiers.
 */
export function TaskDetailPage({ issueRef }: TaskDetailPageProps) {
  const { t } = useT("simple");
  const wsPaths = useWorkspacePaths();
  const qc = useQueryClient();
  const { wsId, statusCatalog, machineCtx, squads } = useSimpleTaskContext();
  const missingInputId = useId();
  const revisionInputId = useId();

  const {
    canonicalId,
    issue,
    isResolving,
    notFound,
    loadFailed,
    isRetrying,
    retry,
  } = useCanonicalIssue(wsId, issueRef);

  const issueId = canonicalId ?? issue?.id ?? "";

  const { data: timeline = [] } = useQuery({
    ...issueTimelineOptions(issueId),
    enabled: Boolean(issueId),
  });
  const { data: tasks = [] } = useQuery({
    ...issueTasksOptions(issueId),
    enabled: Boolean(issueId),
  });
  const { data: issueAttachments = [] } = useQuery({
    ...issueAttachmentsOptions(issueId),
    enabled: Boolean(issueId),
  });

  const updateIssue = useUpdateIssue();
  const createComment = useCreateComment(issueId);
  const rerunMutation = useMutation({
    mutationFn: (id: string) => api.rerunIssue(id),
  });

  const { open: openAttachment, modal: attachmentModal } = useOpenAttachment();
  const [missingReply, setMissingReply] = useState("");
  const [revisionText, setRevisionText] = useState("");

  const deliverableInventory = useMemo(
    () => deliverableInventoryFromAttachments(issueAttachments),
    [issueAttachments],
  );
  const deliverableSources = useMemo(
    () => mergeDeliverableSources(deliverableInventory, timeline),
    [deliverableInventory, timeline],
  );
  const deliverableFiles = useMemo(
    () => collectDeliverableFiles(deliverableSources),
    [deliverableSources],
  );

  const lastAssistantComment = useMemo(
    () => findLastAssistantComment(timeline),
    [timeline],
  );
  const missingItems = useMemo(
    () => (issue?.status === "blocked" ? findMissingInputItems(timeline) : []),
    [issue?.status, timeline],
  );
  const isBlockedAndFailed = useMemo(
    () => issue?.status === "blocked" && isLatestTaskFailed(tasks),
    [issue?.status, tasks],
  );

  const stateLabels: Record<SimpleTaskState, string> = {
    working: t(($) => $.state.working),
    waiting_machine: t(($) => $.state.waiting_machine),
    needs_you: t(($) => $.state.needs_you),
    done: t(($) => $.state.done),
    cancelled: t(($) => $.state.cancelled),
  };

  if (notFound) {
    return (
      <div className="flex min-h-0 flex-1 flex-col overflow-y-auto">
        <PageHeader>
          <AppLink
            href={wsPaths.tasks()}
            className="inline-flex items-center gap-1.5 text-body font-medium text-muted-foreground hover:text-foreground"
          >
            <ArrowLeft className="size-4" aria-hidden="true" />
            <span>{t(($) => $.task_detail.back_to_tasks)}</span>
          </AppLink>
        </PageHeader>
        <div className="mx-auto flex w-full max-w-2xl flex-col gap-4 px-4 py-6">
          <Alert>
            <AlertCircle aria-hidden="true" />
            <AlertTitle>{t(($) => $.task_detail.not_found)}</AlertTitle>
          </Alert>
        </div>
      </div>
    );
  }

  if (loadFailed) {
    return (
      <div className="flex min-h-0 flex-1 flex-col overflow-y-auto">
        <PageHeader>
          <AppLink
            href={wsPaths.tasks()}
            className="inline-flex items-center gap-1.5 text-body font-medium text-muted-foreground hover:text-foreground"
          >
            <ArrowLeft className="size-4" aria-hidden="true" />
            <span>{t(($) => $.task_detail.back_to_tasks)}</span>
          </AppLink>
        </PageHeader>
        <div className="mx-auto flex w-full max-w-2xl flex-col gap-4 px-4 py-6">
          <Alert variant="destructive">
            <AlertCircle aria-hidden="true" />
            <AlertTitle>{t(($) => $.task_detail.load_failed)}</AlertTitle>
            <AlertDescription>
              <Button
                type="button"
                variant="outline"
                size="sm"
                disabled={isRetrying}
                onClick={() => void retry()}
              >
                {t(($) => $.task_detail.retry)}
              </Button>
            </AlertDescription>
          </Alert>
        </div>
      </div>
    );
  }

  if (!issue || isResolving) {
    return (
      <div className="flex min-h-0 flex-1 flex-col overflow-y-auto">
        <PageHeader>
          <AppLink
            href={wsPaths.tasks()}
            className="inline-flex items-center gap-1.5 text-body font-medium text-muted-foreground hover:text-foreground"
          >
            <ArrowLeft className="size-4" aria-hidden="true" />
            <span>{t(($) => $.task_detail.back_to_tasks)}</span>
          </AppLink>
        </PageHeader>
        <div className="mx-auto flex w-full max-w-2xl flex-col gap-4 px-4 py-6">
          <Skeleton className="h-7 w-2/3" />
          <Skeleton className="h-32 w-full rounded-card" />
        </div>
      </div>
    );
  }

  const state = classifySimpleTask(issue, statusCatalog, machineCtx);
  const squadName = resolveAssigneeSquadName(issue, squads);
  const fullIssueHref = wsPaths.issueDetail(issueRouteRef(issue));

  const handleMarkDone = () => {
    if (updateIssue.isPending) return;
    void updateIssue.mutateAsync({ id: issue.id, status: "done" }).then(
      () => {
        trackSimpleTaskMarkedDone();
        invalidateSimpleTaskLists(qc, wsId);
        toast.success(t(($) => $.task_detail.mark_done_success));
      },
      (err) => {
        toast.error(
          isSignoffRequired(err)
            ? t(($) => $.task_detail.signoff_required)
            : t(($) => $.task_detail.mark_done_failed),
        );
      },
    );
  };

  const handleRerun = () => {
    if (rerunMutation.isPending) return;
    void rerunMutation.mutateAsync(issue.id).then(
      () => {
        void qc.invalidateQueries({ queryKey: issueKeys.tasks(issue.id) });
        void qc.invalidateQueries({ queryKey: issueKeys.detail(wsId, issue.id) });
        invalidateSimpleTaskLists(qc, wsId);
        toast.success(t(($) => $.task_detail.failed_retry_started));
      },
      () => {
        toast.error(t(($) => $.task_detail.failed_retry_error));
      },
    );
  };

  const handleMissingSubmit = (event: FormEvent) => {
    event.preventDefault();
    const content = missingReply.trim();
    if (!content || createComment.isPending) return;
    void createComment.mutateAsync({ content }).then(
      () => {
        setMissingReply("");
        invalidateSimpleTaskLists(qc, wsId);
        toast.success(t(($) => $.task_detail.missing_input_sent));
      },
      () => {
        toast.error(t(($) => $.task_detail.comment_failed));
      },
    );
  };

  const handleRevisionSubmit = (event: FormEvent) => {
    event.preventDefault();
    const content = revisionText.trim();
    if (!content || createComment.isPending) return;
    void createComment.mutateAsync({ content }).then(
      () => {
        setRevisionText("");
        invalidateSimpleTaskLists(qc, wsId);
        toast.success(t(($) => $.task_detail.revision_sent));
      },
      () => {
        toast.error(t(($) => $.task_detail.comment_failed));
      },
    );
  };

  return (
    <div className="flex min-h-0 flex-1 flex-col overflow-y-auto">
      <PageHeader>
        <div className="flex min-w-0 flex-1 items-center justify-between gap-2">
          <AppLink
            href={wsPaths.tasks()}
            className="inline-flex items-center gap-1.5 text-body font-medium text-muted-foreground hover:text-foreground"
          >
            <ArrowLeft className="size-4 shrink-0" aria-hidden="true" />
            <span className="truncate">{t(($) => $.task_detail.back_to_tasks)}</span>
          </AppLink>
          <AppLink
            href={fullIssueHref}
            className="inline-flex shrink-0 items-center gap-1 text-caption font-medium text-muted-foreground hover:text-foreground"
          >
            <span>{t(($) => $.task_detail.view_full)}</span>
            <ArrowUpRight className="size-3.5" aria-hidden="true" />
          </AppLink>
        </div>
      </PageHeader>

      <div className="mx-auto flex w-full max-w-2xl flex-col gap-5 px-4 py-6">
        <div className="flex flex-col gap-3">
          <h1 className="font-heading text-title-md font-semibold text-foreground">
            {issue.title}
          </h1>
          <div className="flex flex-wrap items-center justify-between gap-2">
            <div className="flex flex-wrap items-center gap-2">
              <Badge variant={SIMPLE_STATE_BADGE_VARIANT[state]}>
                {stateLabels[state]}
              </Badge>
              {squadName && (
                <span className="text-caption text-muted-foreground">{squadName}</span>
              )}
            </div>
            {state !== "done" && state !== "cancelled" && (
              <Button
                type="button"
                size="sm"
                disabled={updateIssue.isPending}
                aria-busy={updateIssue.isPending || undefined}
                onClick={handleMarkDone}
              >
                {updateIssue.isPending ? (
                  <Loader2 className="size-3.5 animate-spin" aria-hidden="true" />
                ) : (
                  <CheckCircle2 className="size-3.5" aria-hidden="true" />
                )}
                {t(($) => $.task_detail.mark_done)}
              </Button>
            )}
          </div>
        </div>

        {state === "waiting_machine" && (
          <Alert>
            <AlertCircle aria-hidden="true" />
            <AlertTitle>{t(($) => $.home.no_machine_title)}</AlertTitle>
            <AlertDescription>
              <AppLink href={wsPaths.runtimes()}>{t(($) => $.home.no_machine_action)}</AppLink>
            </AlertDescription>
          </Alert>
        )}

        {isBlockedAndFailed && (
          <Alert variant="destructive">
            <AlertCircle aria-hidden="true" />
            <AlertTitle>{t(($) => $.task_detail.failed_title)}</AlertTitle>
            <AlertDescription>
              <Button
                type="button"
                variant="outline"
                size="sm"
                disabled={rerunMutation.isPending}
                aria-busy={rerunMutation.isPending || undefined}
                onClick={handleRerun}
              >
                {rerunMutation.isPending ? (
                  <Loader2 className="size-3.5 animate-spin" aria-hidden="true" />
                ) : (
                  <RotateCcw className="size-3.5" aria-hidden="true" />
                )}
                {t(($) => $.task_detail.failed_retry)}
              </Button>
            </AlertDescription>
          </Alert>
        )}

        {missingItems.length > 0 && (
          <Card size="sm">
            <CardHeader>
              <CardTitle className="flex items-center gap-2">
                <AlertCircle className="size-4 text-warning" aria-hidden="true" />
                <span>{t(($) => $.task_detail.missing_input_title)}</span>
              </CardTitle>
            </CardHeader>
            <CardContent className="flex flex-col gap-4">
              <ul className="list-disc space-y-1 pl-5 text-body text-foreground">
                {missingItems.map((item, idx) => (
                  <li key={idx}>{item}</li>
                ))}
              </ul>
              <form onSubmit={handleMissingSubmit} className="flex flex-col gap-2">
                <Label htmlFor={missingInputId}>
                  {t(($) => $.task_detail.missing_input_label)}
                </Label>
                <Textarea
                  id={missingInputId}
                  value={missingReply}
                  rows={3}
                  placeholder={t(($) => $.task_detail.missing_input_placeholder)}
                  onChange={(event) => setMissingReply(event.target.value)}
                />
                <div className="flex justify-end">
                  <Button
                    type="submit"
                    size="sm"
                    disabled={!missingReply.trim() || createComment.isPending}
                    aria-busy={createComment.isPending || undefined}
                  >
                    {createComment.isPending && (
                      <Loader2 className="size-3.5 animate-spin" aria-hidden="true" />
                    )}
                    {t(($) => $.task_detail.missing_input_submit)}
                  </Button>
                </div>
              </form>
            </CardContent>
          </Card>
        )}

        <Card size="sm">
          <CardHeader>
            <CardTitle>{t(($) => $.task_detail.result_heading)}</CardTitle>
          </CardHeader>
          <CardContent>
            {lastAssistantComment?.content ? (
              <ReadonlyContent
                content={lastAssistantComment.content}
                attachments={lastAssistantComment.attachments}
              />
            ) : (
              <p className="text-body text-muted-foreground">
                {t(($) => $.task_detail.no_result_yet)}
              </p>
            )}
          </CardContent>
        </Card>

        <GateChecks wsId={wsId} issueId={issueId} />

        {deliverableFiles.length > 0 && (
          <Card size="sm">
            <CardHeader>
              <CardTitle>{t(($) => $.task_detail.files_heading)}</CardTitle>
            </CardHeader>
            <CardContent className="flex flex-col gap-1.5">
              {deliverableFiles.map((file) => {
                const Icon = fileIcon(file.latest.content_type, file.latest.filename);
                return (
                  <button
                    key={file.key}
                    type="button"
                    onClick={() => openAttachment(file.latest)}
                    className="flex w-full cursor-pointer items-center justify-between gap-3 rounded-md border border-surface-border bg-background px-3 py-2 text-left text-body transition-colors hover:bg-surface-hover focus-visible:outline-2 focus-visible:outline-solid focus-visible:outline-ring"
                  >
                    <span className="flex min-w-0 flex-1 items-center gap-2">
                      <Icon className="size-4 shrink-0 text-muted-foreground" aria-hidden="true" />
                      <span className="min-w-0 truncate font-medium text-foreground">
                        {file.latest.filename}
                      </span>
                    </span>
                    <span className="shrink-0 text-caption tabular-nums text-muted-foreground">
                      {file.latest.size_bytes > 0 ? formatBytes(file.latest.size_bytes) : t(($) => $.task_detail.open_file)}
                    </span>
                  </button>
                );
              })}
            </CardContent>
          </Card>
        )}

        {missingItems.length === 0 && state !== "cancelled" && (
          <Card size="sm">
            <CardContent className="pt-4">
              <form onSubmit={handleRevisionSubmit} className="flex flex-col gap-2">
                <Label htmlFor={revisionInputId}>
                  {t(($) => $.task_detail.revision_label)}
                </Label>
                <Textarea
                  id={revisionInputId}
                  value={revisionText}
                  rows={3}
                  placeholder={t(($) => $.task_detail.revision_placeholder)}
                  onChange={(event) => setRevisionText(event.target.value)}
                />
                <div className="flex justify-end">
                  <Button
                    type="submit"
                    variant="outline"
                    size="sm"
                    disabled={!revisionText.trim() || createComment.isPending}
                    aria-busy={createComment.isPending || undefined}
                  >
                    {createComment.isPending && (
                      <Loader2 className="size-3.5 animate-spin" aria-hidden="true" />
                    )}
                    {t(($) => $.task_detail.revision_submit)}
                  </Button>
                </div>
              </form>
            </CardContent>
          </Card>
        )}
      </div>

      {attachmentModal}
    </div>
  );
}
