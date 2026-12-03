"use client";

import { useCallback, useEffect, useId, useMemo, useRef, useState, type ChangeEvent, type FormEvent } from "react";
import { useQuery } from "@tanstack/react-query";
import { AlertCircle, Loader2, Paperclip, X } from "@delegora/ui/icons";
import { toast } from "sonner";
import { api } from "@delegora/core/api";
import { useAuthStore } from "@delegora/core/auth";
import { useWorkspaceId } from "@delegora/core/hooks";
import { useFileUpload } from "@delegora/core/hooks/use-file-upload";
import { DEFAULT_LOCALE, matchLocale } from "@delegora/core/i18n";
import { issueRouteRef, useWorkspacePaths } from "@delegora/core/paths";
import { runtimeListOptions } from "@delegora/core/runtimes";
import {
  pickRuntime,
  trackSimpleJobStarted,
  useJobDraftStore,
  useStartJob,
  type jobsFor,
  type StartJobResult,
} from "@delegora/core/simple";
import type { Issue } from "@delegora/core/types";
import { agentListOptions, squadListOptions } from "@delegora/core/workspace/queries";
import { Alert, AlertDescription, AlertTitle } from "@delegora/ui/components/ui/alert";
import { Button } from "@delegora/ui/components/ui/button";
import { Input } from "@delegora/ui/components/ui/input";
import { Label } from "@delegora/ui/components/ui/label";
import { Textarea } from "@delegora/ui/components/ui/textarea";
import { useLocale, useT } from "../i18n";
import { AppLink, useNavigation } from "../navigation";

export type CatalogJobItem = ReturnType<typeof jobsFor>[number];

const EMPTY_VALUES: Record<string, string> = {};
const EMPTY_ATTACHMENT_IDS: string[] = [];
const PREPARING_TIMEOUT_MS = 5 * 60 * 1000;
const PREPARING_POLL_MS = 3000;

// Remember uploaded filenames across form unmount/remount within the session
// while the core draft store persists attachment IDs.
const uploadedFilenames = new Map<string, string>();

function getJobText(job: CatalogJobItem, locale: string) {
  if (Object.hasOwn(job.text, locale)) return job.text[locale]!;
  const matched = matchLocale([locale]);
  if (Object.hasOwn(job.text, matched)) return job.text[matched]!;
  return job.text[DEFAULT_LOCALE] ?? job.text.en ?? Object.values(job.text)[0]!;
}

export interface JobFormProps {
  job: CatalogJobItem;
  onSuccess?: (issue: Issue) => void;
  onCancel?: () => void;
}

/**
 * Guided job request form backed by a workspace-scoped draft store.
 * Validates required fields, uploads attachments, handles machine/quota/team
 * installation errors without discarding input, and navigates to the task on start.
 */
export function JobForm({ job, onSuccess, onCancel }: JobFormProps) {
  const { t } = useT("simple");
  const locale = useLocale();
  const wsId = useWorkspaceId();
  const wsPaths = useWorkspacePaths();
  const { push } = useNavigation();
  const userId = useAuthStore((s) => s.user?.id ?? "");
  const formId = useId();
  const fileInputRef = useRef<HTMLInputElement>(null);

  const draft = useJobDraftStore((s) => s.drafts[job.id]);
  const setDraft = useJobDraftStore((s) => s.setDraft);
  const clearDraft = useJobDraftStore((s) => s.clearDraft);
  const startJobMutation = useStartJob(wsId);

  const [failure, setFailure] = useState<Exclude<StartJobResult, { kind: "started" }> | null>(null);
  const [preparingTimedOut, setPreparingTimedOut] = useState(false);
  const resumingRef = useRef(false);
  const waitingForMachine = failure?.kind === "preparing" && !preparingTimedOut;

  const { data: runtimes = [] } = useQuery({
    ...runtimeListOptions(wsId),
    enabled: Boolean(wsId),
    refetchInterval: waitingForMachine ? PREPARING_POLL_MS : false,
  });
  const { data: agents = [] } = useQuery({
    ...agentListOptions(wsId),
    enabled: Boolean(wsId),
  });
  const { data: squads = [] } = useQuery({
    ...squadListOptions(wsId),
    enabled: Boolean(wsId),
  });

  const onUploadError = useCallback(
    (_err: Error, file: File) => {
      toast.error(t(($) => $.job_form.upload_failed, { filename: file.name }));
    },
    [t],
  );
  const { uploadWithToast, uploading } = useFileUpload(api, onUploadError);

  const jobText = useMemo(() => getJobText(job, locale), [job, locale]);
  const draftValues = draft?.values ?? EMPTY_VALUES;
  const attachmentIds = draft?.attachmentIds ?? EMPTY_ATTACHMENT_IDS;

  const resolvedValues = useMemo(() => {
    const next: Record<string, string> = {};
    for (const field of job.fields) {
      if (Object.hasOwn(draftValues, field.key)) {
        next[field.key] = draftValues[field.key]!;
      } else {
        next[field.key] = jobText.fields[field.key]?.default ?? "";
      }
    }
    return next;
  }, [job.fields, draftValues, jobText.fields]);

  const missingRequired = job.fields.some(
    (field) => field.required && (resolvedValues[field.key] ?? "").trim().length === 0,
  );
  const submitting = startJobMutation.isPending;
  const submitDisabled = missingRequired || uploading || submitting;

  const updateField = (key: string, value: string) => {
    setDraft(job.id, {
      values: { ...resolvedValues, [key]: value },
      attachmentIds,
    });
  };

  const handleFileChange = async (event: ChangeEvent<HTMLInputElement>) => {
    const files = Array.from(event.target.files ?? []);
    event.target.value = "";
    if (files.length === 0) return;

    const addedIds: string[] = [];
    for (const file of files) {
      const uploaded = await uploadWithToast(file);
      if (uploaded?.id) {
        uploadedFilenames.set(uploaded.id, uploaded.filename || file.name);
        addedIds.push(uploaded.id);
      }
    }
    if (addedIds.length > 0) {
      const latest = useJobDraftStore.getState().drafts[job.id];
      const baseValues = latest?.values ?? resolvedValues;
      const baseIds = latest?.attachmentIds ?? attachmentIds;
      setDraft(job.id, {
        values: baseValues,
        attachmentIds: [...baseIds, ...addedIds],
      });
    }
  };

  const removeAttachment = (id: string) => {
    setDraft(job.id, {
      values: resolvedValues,
      attachmentIds: attachmentIds.filter((item) => item !== id),
    });
  };

  const submit = useCallback(async () => {
    if (submitDisabled) return;
    setFailure(null);
    setPreparingTimedOut(false);
    trackSimpleJobStarted(job.id);
    try {
      const result = await startJobMutation.mutateAsync({
        job,
        locale,
        values: resolvedValues,
        attachmentIds,
        userId,
        runtimes,
        agents,
        squads,
      });
      if (result.kind === "started") {
        clearDraft(job.id);
        push(wsPaths.taskDetail(issueRouteRef(result.issue)));
        onSuccess?.(result.issue);
        return;
      }
      setFailure(result);
    } catch (err) {
      setFailure({
        kind: "create_failed",
        message: err instanceof Error && err.message ? err.message : t(($) => $.job_form.create_failed_title),
      });
    } finally {
      resumingRef.current = false;
    }
  }, [
    agents,
    attachmentIds,
    clearDraft,
    job,
    locale,
    onSuccess,
    push,
    resolvedValues,
    runtimes,
    squads,
    startJobMutation,
    submitDisabled,
    t,
    userId,
    wsPaths,
  ]);

  useEffect(() => {
    if (!waitingForMachine) return;
    const timer = setTimeout(() => {
      setPreparingTimedOut(true);
    }, PREPARING_TIMEOUT_MS);
    return () => clearTimeout(timer);
  }, [waitingForMachine]);

  useEffect(() => {
    if (!waitingForMachine || resumingRef.current) return;
    const onlineRuntime = pickRuntime({ runtimes, squadRuntimeId: null, userId });
    if (!onlineRuntime) return;
    resumingRef.current = true;
    void submit();
  }, [waitingForMachine, runtimes, userId, submit]);

  const handleSubmit = (event: FormEvent) => {
    event.preventDefault();
    void submit();
  };

  const installFailureDetails = useMemo(() => {
    if (failure?.kind !== "install_failed") return [];
    const items: string[] = [];
    const { outcome } = failure;
    for (const agent of outcome.agents) {
      if (agent.status === "failed") {
        items.push(agent.error ? `${agent.name}: ${agent.error}` : agent.name);
      }
    }
    if (outcome.squad.status === "failed" || outcome.squad.error) {
      const label = t(($) => $.job_form.install_failed_squad);
      items.push(outcome.squad.error ? `${label}: ${outcome.squad.error}` : label);
    }
    if (outcome.workflow.status === "failed") {
      const label = t(($) => $.job_form.install_failed_workflow);
      items.push(outcome.workflow.error ? `${label}: ${outcome.workflow.error}` : label);
    }
    for (const routine of outcome.routines) {
      if (routine.status === "failed" || routine.status === "partial") {
        items.push(routine.error ? `${routine.title}: ${routine.error}` : routine.title);
      }
    }
    if (outcome.sources.status === "failed") {
      items.push(t(($) => $.job_form.install_failed_sources));
    }
    return items;
  }, [failure, t]);

  return (
    <form onSubmit={handleSubmit} className="flex flex-col gap-4">
      <p className="text-caption text-muted-foreground">
        {t(($) => $.job_card.no_personal_data)}
      </p>

      <div className="flex flex-col gap-3">
        {job.fields.map((field) => {
          const inputId = `${formId}-${field.key}`;
          const fieldText = jobText.fields[field.key];
          const label = fieldText?.label ?? field.key;
          const value = resolvedValues[field.key] ?? "";

          return (
            <div key={field.key} className="flex flex-col gap-1.5">
              <Label htmlFor={inputId}>{label}</Label>
              {field.type === "textarea" ? (
                <Textarea
                  id={inputId}
                  value={value}
                  required={field.required}
                  rows={3}
                  onChange={(event) => updateField(field.key, event.target.value)}
                />
              ) : (
                <Input
                  id={inputId}
                  value={value}
                  required={field.required}
                  onChange={(event) => updateField(field.key, event.target.value)}
                />
              )}
              {field.assumption && (
                <p className="text-caption text-muted-foreground">
                  {t(($) => $.job_form.assumption_hint)}
                </p>
              )}
            </div>
          );
        })}
      </div>

      <div className="flex flex-col gap-2">
        <div className="flex flex-wrap items-center gap-2">
          <Button
            type="button"
            variant="outline"
            size="sm"
            disabled={uploading || submitting}
            onClick={() => fileInputRef.current?.click()}
          >
            {uploading ? (
              <Loader2 className="size-3.5 animate-spin" aria-hidden="true" />
            ) : (
              <Paperclip className="size-3.5" aria-hidden="true" />
            )}
            {uploading ? t(($) => $.job_form.uploading) : t(($) => $.job_form.attach_button)}
          </Button>
          <input
            ref={fileInputRef}
            type="file"
            multiple
            className="hidden"
            onChange={(event) => void handleFileChange(event)}
          />
        </div>

        {attachmentIds.length > 0 && (
          <ul className="flex flex-col gap-1.5" aria-label={t(($) => $.job_form.attachments_label)}>
            {attachmentIds.map((id, index) => (
              <li
                key={`${id}-${index}`}
                className="flex items-center justify-between gap-2 rounded-md border border-surface-border bg-surface px-2.5 py-1.5 text-caption"
              >
                <span className="min-w-0 flex-1 truncate">
                  {uploadedFilenames.get(id) ?? t(($) => $.job_form.attached_file, { index: index + 1 })}
                </span>
                <Button
                  type="button"
                  variant="ghost"
                  size="icon-xs"
                  aria-label={t(($) => $.job_form.remove_attachment)}
                  disabled={submitting}
                  onClick={() => removeAttachment(id)}
                >
                  <X className="size-3.5" aria-hidden="true" />
                </Button>
              </li>
            ))}
          </ul>
        )}
      </div>

      {failure?.kind === "preparing" && !preparingTimedOut && (
        <Alert>
          <Loader2 className="size-4 animate-spin" aria-hidden="true" />
          <AlertTitle>{t(($) => $.job_form.preparing_machine)}</AlertTitle>
        </Alert>
      )}

      {failure?.kind === "preparing" && preparingTimedOut && (
        <Alert variant="destructive">
          <AlertCircle aria-hidden="true" />
          <AlertTitle>{t(($) => $.job_form.preparing_failed)}</AlertTitle>
          <AlertDescription className="pt-1">
            <Button
              type="button"
              variant="outline"
              size="sm"
              disabled={submitting}
              onClick={() => void submit()}
            >
              {t(($) => $.job_form.retry)}
            </Button>
          </AlertDescription>
        </Alert>
      )}

      {failure?.kind === "cap_reached" && (
        <Alert variant="destructive">
          <AlertCircle aria-hidden="true" />
          <AlertTitle>{t(($) => $.job_form.cap_reached)}</AlertTitle>
        </Alert>
      )}

      {failure?.kind === "no_machine" && (
        <Alert variant="destructive">
          <AlertCircle aria-hidden="true" />
          <AlertTitle>{t(($) => $.job_form.no_machine_title)}</AlertTitle>
          <AlertDescription>
            <AppLink href={wsPaths.runtimes()}>{t(($) => $.job_form.no_machine_action)}</AppLink>
          </AlertDescription>
        </Alert>
      )}

      {failure?.kind === "quota" && (
        <Alert variant="destructive">
          <AlertCircle aria-hidden="true" />
          <AlertDescription>
            {t(($) => $.job_form.quota_error, {
              needed: failure.needed,
              used: failure.used,
              limit: failure.limit,
            })}
          </AlertDescription>
        </Alert>
      )}

      {failure?.kind === "install_failed" && (
        <Alert variant="destructive">
          <AlertCircle aria-hidden="true" />
          <AlertTitle>{t(($) => $.job_form.install_failed_title)}</AlertTitle>
          <AlertDescription className="flex flex-col gap-2">
            {installFailureDetails.length > 0 ? (
              <ul className="list-disc pl-4">
                {installFailureDetails.map((detail, idx) => (
                  <li key={idx}>{detail}</li>
                ))}
              </ul>
            ) : (
              <span>{t(($) => $.job_form.install_failed_generic)}</span>
            )}
            <div>
              <Button
                type="button"
                variant="outline"
                size="sm"
                disabled={submitting}
                onClick={() => void submit()}
              >
                {t(($) => $.job_form.retry)}
              </Button>
            </div>
          </AlertDescription>
        </Alert>
      )}

      {failure?.kind === "create_failed" && (
        <Alert variant="destructive">
          <AlertCircle aria-hidden="true" />
          <AlertTitle>{t(($) => $.job_form.create_failed_title)}</AlertTitle>
          <AlertDescription>{failure.message}</AlertDescription>
        </Alert>
      )}

      <div className="flex flex-col-reverse gap-2 pt-1 sm:flex-row sm:justify-end">
        {onCancel && (
          <Button type="button" variant="outline" disabled={submitting} onClick={onCancel}>
            {t(($) => $.job_form.cancel)}
          </Button>
        )}
        <Button type="submit" variant="default" disabled={submitDisabled} aria-busy={submitting || undefined}>
          {submitting && <Loader2 className="size-4 animate-spin" aria-hidden="true" />}
          {submitting ? t(($) => $.job_form.starting) : t(($) => $.job_form.start)}
        </Button>
      </div>
    </form>
  );
}
