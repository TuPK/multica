"use client";

import { useState, type FormEvent } from "react";
import { toast } from "sonner";
import {
  useAnswerPrincipalInterview,
  useDeletePrincipalProfile,
  useEnablePrincipalProfile,
  usePrincipalInterview,
  usePrincipalProfile,
  type PrincipalStatus,
} from "@delegora/core/durable/principal";
import { useWorkspaceId } from "@delegora/core/hooks";
import { Button } from "@delegora/ui/components/ui/button";
import {
  Dialog,
  DialogClose,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
  DialogTrigger,
} from "@delegora/ui/components/ui/dialog";
import { Label } from "@delegora/ui/components/ui/label";
import { Progress } from "@delegora/ui/components/ui/progress";
import { Switch } from "@delegora/ui/components/ui/switch";
import { Textarea } from "@delegora/ui/components/ui/textarea";
import { AlertCircle, CheckCircle2, Loader2, MessageCircleQuestion, ShieldCheck, Trash2 } from "@delegora/ui/icons";
import {
  GovernanceCard,
  GovernanceStatusPill,
  GovernanceTabBody,
} from "../../governance/governance-layout";
import { useLocale, useT } from "../../i18n";
import { ConsentDialog } from "./consent-dialog";
import { DelegationPanel } from "./delegation-panel";
import { buildConsentText, principalErrorMessage } from "./error-copy";
import { TraitList } from "./trait-list";

/**
 * The signed-in person's own principal profile (durable spec 6.2 to 6.6, F5).
 * When no profile exists (404), shows an opt-in consent flow; when enabled, shows status,
 * owner-sharing preference, delete confirmation, start-up interview, active traits, and
 * per-kind delegation controls.
 */
export function PrincipalProfilePage() {
  const { t } = useT("durable");
  const locale = useLocale();
  const wsId = useWorkspaceId();
  const profileQuery = usePrincipalProfile(wsId);
  const updateProfile = useEnablePrincipalProfile(wsId);
  const deleteProfile = useDeletePrincipalProfile(wsId);

  const [consentOpen, setConsentOpen] = useState(false);
  const [deleteOpen, setDeleteOpen] = useState(false);

  if (profileQuery.isError) {
    return (
      <GovernanceTabBody>
        <GovernanceCard className="flex items-center gap-2.5 px-4 py-3.5 text-caption text-destructive">
          <AlertCircle aria-hidden="true" className="size-4 shrink-0" />
          <p role="alert">{t(($) => $.principal.load_failed)}</p>
        </GovernanceCard>
      </GovernanceTabBody>
    );
  }

  if (profileQuery.isPending) {
    return (
      <GovernanceTabBody>
        <div className="flex items-center justify-center py-12">
          <Loader2 className="size-4 animate-spin text-muted-foreground motion-reduce:animate-none" />
        </div>
      </GovernanceTabBody>
    );
  }

  const profile = profileQuery.data;

  if (!profile) {
    return (
      <GovernanceTabBody>
        <GovernanceCard className="p-6 sm:p-8">
          <div className="flex flex-col gap-5 sm:flex-row sm:items-center sm:justify-between">
            <div className="flex min-w-0 flex-1 items-start gap-4">
              <div className="flex size-11 shrink-0 items-center justify-center rounded-xl bg-brand/10 text-brand">
                <ShieldCheck className="size-5" aria-hidden="true" />
              </div>
              <p className="min-w-0 flex-1 text-body leading-relaxed text-foreground">
                {t(($) => $.principal.off_description)}
              </p>
            </div>
            <div className="shrink-0">
              <Button type="button" onClick={() => setConsentOpen(true)}>
                {t(($) => $.principal.enable)}
              </Button>
            </div>
          </div>
        </GovernanceCard>
        <ConsentDialog open={consentOpen} onOpenChange={setConsentOpen} wsId={wsId} />
      </GovernanceTabBody>
    );
  }

  const handleToggleShare = (next: boolean) => {
    if (updateProfile.isPending) return;
    updateProfile
      .mutateAsync({
        consent_text: buildConsentText(t),
        share_with_owners: next,
      })
      .then(
        () => toast.success(t(($) => $.principal.share_saved)),
        (err: unknown) => {
          toast.error(principalErrorMessage(err, t, t(($) => $.principal.share_failed)));
        },
      );
  };

  const handleDelete = () => {
    if (deleteProfile.isPending) return;
    deleteProfile.mutateAsync().then(
      () => {
        toast.success(t(($) => $.principal.deleted));
        setDeleteOpen(false);
      },
      (err: unknown) => {
        toast.error(principalErrorMessage(err, t, t(($) => $.principal.delete_failed)));
      },
    );
  };

  const consentDate = formatDate(profile.consent_at, locale);
  const traitKinds = profile.traits.map((trait) => trait.decision_kind);

  return (
    <GovernanceTabBody className="gap-8">
      <section aria-label={t(($) => $.principal.title)}>
        <GovernanceCard className="overflow-hidden">
          <div className="flex flex-wrap items-center justify-between gap-3 border-b border-surface-border bg-muted/25 px-5 py-3.5">
            <div className="flex flex-wrap items-center gap-2.5">
              <GovernanceStatusPill tone={profile.status === "paused" ? "warning" : "success"} dot>
                {statusLabel(profile.status, t)}
              </GovernanceStatusPill>
              <span className="rounded-md bg-muted px-2 py-0.5 font-mono text-caption tabular-nums text-muted-foreground">
                {t(($) => $.principal.version, { version: profile.version })}
              </span>
              {consentDate ? (
                <span className="text-caption text-muted-foreground">
                  {t(($) => $.principal.consented_at, { date: consentDate })}
                </span>
              ) : null}
            </div>

            <Dialog
              open={deleteOpen}
              onOpenChange={(open) => {
                if (!open && deleteProfile.isPending) return;
                setDeleteOpen(open);
              }}
            >
              <DialogTrigger
                render={
                  <Button
                    type="button"
                    variant="outline"
                    size="sm"
                    className="border-destructive/30 text-destructive hover:bg-destructive/10 hover:text-destructive"
                  />
                }
              >
                <Trash2 aria-hidden="true" />
                {t(($) => $.principal.delete)}
              </DialogTrigger>
              <DialogContent>
                <DialogHeader>
                  <DialogTitle>{t(($) => $.principal.delete_dialog_title)}</DialogTitle>
                  <DialogDescription>{t(($) => $.principal.delete_dialog_description)}</DialogDescription>
                </DialogHeader>
                <DialogFooter>
                  <DialogClose render={<Button type="button" variant="outline" disabled={deleteProfile.isPending} />}>
                    {t(($) => $.principal.cancel)}
                  </DialogClose>
                  <Button
                    type="button"
                    variant="destructive"
                    onClick={handleDelete}
                    disabled={deleteProfile.isPending}
                    aria-busy={deleteProfile.isPending || undefined}
                  >
                    {deleteProfile.isPending ? <Loader2 className="size-4 animate-spin motion-reduce:animate-none" /> : null}
                    {t(($) => $.principal.delete_confirm)}
                  </Button>
                </DialogFooter>
              </DialogContent>
            </Dialog>
          </div>

          <div className="flex items-center justify-between gap-4 px-5 py-4">
            <Label htmlFor="principal-share-owners" className="text-body font-medium text-foreground">
              {t(($) => $.principal.share_with_owners)}
            </Label>
            <Switch
              id="principal-share-owners"
              checked={profile.share_with_owners}
              disabled={updateProfile.isPending}
              onCheckedChange={handleToggleShare}
            />
          </div>
        </GovernanceCard>
      </section>

      <InterviewSection wsId={wsId} />

      <TraitList wsId={wsId} traits={profile.traits} />

      <DelegationPanel wsId={wsId} extraKinds={traitKinds} />
    </GovernanceTabBody>
  );
}

function InterviewSection({ wsId }: { wsId: string }) {
  const { t } = useT("durable");
  const interview = usePrincipalInterview(wsId);
  const answerMutation = useAnswerPrincipalInterview(wsId);
  const [index, setIndex] = useState(0);
  const [answer, setAnswer] = useState("");

  const questions = interview.data?.questions ?? [];

  if (interview.isError) {
    return (
      <section aria-labelledby="principal-interview-heading" className="flex flex-col gap-3">
        <GovernanceCard className="overflow-hidden">
          <div className="flex items-center gap-2 border-b border-surface-border bg-muted/25 px-5 py-3.5">
            <MessageCircleQuestion aria-hidden="true" className="size-4 shrink-0 text-muted-foreground" />
            <h2 id="principal-interview-heading" className="text-title-sm font-semibold text-foreground">
              {t(($) => $.principal.interview.title)}
            </h2>
          </div>
          <div className="flex items-center gap-2 p-5 text-caption text-destructive">
            <AlertCircle aria-hidden="true" className="size-4 shrink-0" />
            <p role="alert">{t(($) => $.principal.interview.load_failed)}</p>
          </div>
        </GovernanceCard>
      </section>
    );
  }

  if (interview.isPending || questions.length === 0) {
    return null;
  }

  const finished = index >= questions.length;
  const currentQuestion = finished ? "" : questions[index]!;
  const busy = answerMutation.isPending;
  const progressValue = finished ? 100 : Math.round(((index + 1) / questions.length) * 100);

  const submitAnswer = (event: FormEvent) => {
    event.preventDefault();
    const trimmed = answer.trim();
    if (!trimmed || finished || busy) return;
    answerMutation.mutateAsync({ question: index, answer: trimmed }).then(
      () => {
        toast.success(t(($) => $.principal.interview.saved));
        setAnswer("");
        setIndex((prev) => prev + 1);
      },
      (err: unknown) => {
        toast.error(principalErrorMessage(err, t, t(($) => $.principal.interview.save_failed)));
      },
    );
  };

  return (
    <section aria-labelledby="principal-interview-heading">
      <GovernanceCard className="overflow-hidden">
        <div className="flex flex-wrap items-center justify-between gap-2 border-b border-surface-border bg-muted/25 px-5 py-3.5">
          <div className="flex items-center gap-2">
            <MessageCircleQuestion aria-hidden="true" className="size-4 shrink-0 text-muted-foreground" />
            <h2 id="principal-interview-heading" className="text-title-sm font-semibold text-foreground">
              {t(($) => $.principal.interview.title)}
            </h2>
          </div>
          {!finished ? (
            <span className="rounded-md bg-muted px-2 py-0.5 text-caption font-medium tabular-nums text-muted-foreground">
              {t(($) => $.principal.interview.progress, { current: index + 1, total: questions.length })}
            </span>
          ) : null}
        </div>

        {finished ? (
          <div className="flex flex-wrap items-center justify-between gap-3 px-5 py-4">
            <div className="flex items-center gap-2.5 text-body text-foreground">
              <CheckCircle2 aria-hidden="true" className="size-4 shrink-0 text-success" />
              <p>{t(($) => $.principal.interview.completed)}</p>
            </div>
            <Button type="button" size="sm" variant="outline" onClick={() => setIndex(0)}>
              {t(($) => $.principal.interview.restart)}
            </Button>
          </div>
        ) : (
          <form onSubmit={submitAnswer}>
            <div className="flex flex-col gap-4 p-5">
              <Progress value={progressValue} className="w-full" />
              <p className="rounded-lg border border-surface-border bg-muted/25 px-4 py-3 text-body font-medium leading-relaxed text-foreground">
                {currentQuestion}
              </p>
              <div className="flex flex-col gap-1.5">
                <Label htmlFor="principal-interview-answer" className="text-caption font-medium text-foreground">
                  {t(($) => $.principal.interview.answer_label)}
                </Label>
                <Textarea
                  id="principal-interview-answer"
                  value={answer}
                  rows={3}
                  maxLength={500}
                  placeholder={t(($) => $.principal.interview.answer_placeholder)}
                  disabled={busy}
                  onChange={(e) => setAnswer(e.target.value)}
                />
              </div>
            </div>

            <div className="flex flex-wrap items-center justify-between gap-2 border-t border-surface-border bg-muted/25 px-5 py-3">
              <div className="flex items-center gap-2">
                <Button
                  type="button"
                  size="sm"
                  variant="outline"
                  disabled={index === 0 || busy}
                  onClick={() => {
                    setIndex((prev) => Math.max(0, prev - 1));
                    setAnswer("");
                  }}
                >
                  {t(($) => $.principal.interview.previous)}
                </Button>
                <Button
                  type="button"
                  size="sm"
                  variant="outline"
                  disabled={busy}
                  onClick={() => {
                    setIndex((prev) => prev + 1);
                    setAnswer("");
                  }}
                >
                  {t(($) => $.principal.interview.next)}
                </Button>
              </div>
              <Button type="submit" size="sm" disabled={!answer.trim() || busy} aria-busy={busy || undefined}>
                {busy ? <Loader2 className="size-4 animate-spin motion-reduce:animate-none" /> : null}
                {t(($) => $.principal.interview.submit)}
              </Button>
            </div>
          </form>
        )}
      </GovernanceCard>
    </section>
  );
}

function statusLabel(status: PrincipalStatus, t: ReturnType<typeof useT<"durable">>["t"]): string {
  switch (status) {
    case "paused":
      return t(($) => $.principal.status.paused);
    case "active":
    default:
      return t(($) => $.principal.status.active);
  }
}

function formatDate(value: string, locale: string): string {
  if (!value) return "";
  const date = new Date(value);
  if (Number.isNaN(date.getTime())) return "";
  return new Intl.DateTimeFormat(locale, { dateStyle: "medium" }).format(date);
}
