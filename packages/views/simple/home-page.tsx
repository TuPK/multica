"use client";

import { useMemo, useRef, useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { ArrowRight, MessageCircle, MessageSquare } from "@delegora/ui/icons";
import { useAuthStore } from "@delegora/core/auth";
import { DRAFT_NEW_SESSION, useChatStore } from "@delegora/core/chat";
import { chatSessionsOptions } from "@delegora/core/chat/queries";
import { useFeatureEnabled } from "@delegora/core/config";
import { PROFESSION_PACKS_FLAG, ZALO_CHANNEL_FLAG } from "@delegora/core/feature-flags";
import { useWorkspaceId } from "@delegora/core/hooks";
import { DEFAULT_LOCALE, matchLocale } from "@delegora/core/i18n";
import { visibleJobCards } from "@delegora/core/packs/fork";
import { isMikaAgent, type QuestionnaireAnswers } from "@delegora/core/onboarding";
import { useWorkspacePaths } from "@delegora/core/paths";
import { runtimeListOptions } from "@delegora/core/runtimes";
import {
  isPilotProfession,
  jobsFor,
  pickRuntime,
  useConnectMachineBanner,
  type PilotProfession,
} from "@delegora/core/simple";
import { agentListOptions } from "@delegora/core/workspace/queries";
import { zaloInstallationsOptions } from "@delegora/core/zalo";
import { Button } from "@delegora/ui/components/ui/button";
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from "@delegora/ui/components/ui/card";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
} from "@delegora/ui/components/ui/dialog";
import { Textarea } from "@delegora/ui/components/ui/textarea";
import { cn } from "@delegora/ui/lib/utils";
import { isFloatingChatRouteSuppressed } from "../chat/floating-chat-visibility";
import { useLocale, useT } from "../i18n";
import { PageHeader } from "../layout/page-header";
import { AppLink, useNavigation } from "../navigation";
import {
  useComposerVoice,
  VoiceErrorRow,
  VoiceHud,
  VoiceMicButton,
  VoiceSetupDialog,
  VoiceStrip,
} from "../voice";
import { JobForm, type CatalogJobItem } from "./job-form";
import { StarterTeamCard } from "./starter-team-card";
import { ProfessionPicker } from "./profession-picker";
import { RecentTasks } from "./recent-tasks";
import { ZaloConnectSteps } from "../zalo";

function getJobText(job: CatalogJobItem, locale: string) {
  if (Object.hasOwn(job.text, locale)) return job.text[locale]!;
  const matched = matchLocale([locale]);
  if (Object.hasOwn(job.text, matched)) return job.text[matched]!;
  return job.text[DEFAULT_LOCALE] ?? job.text.en ?? Object.values(job.text)[0]!;
}

/**
 * Simple-mode Home page: shows ProfessionPicker until a role is chosen or
 * skipped, then renders the profession's job cards, a voice-enabled Mika chat
 * prompt, and up to three recent tasks in a single 375px-safe column.
 */
export function HomePage() {
  const { t } = useT("simple");
  const locale = useLocale();
  const wsId = useWorkspaceId();
  const wsPaths = useWorkspacePaths();
  const { pathname, push } = useNavigation();
  const user = useAuthStore((s) => s.user);

  const questionnaire = (user?.onboarding_questionnaire ?? {}) as Partial<QuestionnaireAnswers>;
  const storedRole = typeof questionnaire.role === "string" && questionnaire.role.length > 0
    ? questionnaire.role
    : null;
  const roleSkipped = questionnaire.role_skipped === true;

  const [pickedProfession, setPickedProfession] = useState<PilotProfession | null>(null);
  const [fallbackProfession, setFallbackProfession] = useState<PilotProfession>("teacher");
  const [activeJobId, setActiveJobId] = useState<string | null>(null);
  const [zaloDialogOpen, setZaloDialogOpen] = useState(false);
  const [zaloDialogBusy, setZaloDialogBusy] = useState(false);
  const [mikaPrompt, setMikaPrompt] = useState("");
  const mikaInputRef = useRef<HTMLTextAreaElement>(null);
  const zaloEnabled = useFeatureEnabled(ZALO_CHANNEL_FLAG, false);
  const packsEnabled = useFeatureEnabled(PROFESSION_PACKS_FLAG, false);

  const needsProfessionPicker = Boolean(user) && !storedRole && !roleSkipped && !pickedProfession;
  const activeProfession: PilotProfession = isPilotProfession(storedRole)
    ? storedRole
    : pickedProfession ?? fallbackProfession;
  const showProfessionSwitch = Boolean(user) && !needsProfessionPicker && !isPilotProfession(storedRole) && !pickedProfession;

  const { data: runtimes = [], isPending: runtimesPending } = useQuery({
    ...runtimeListOptions(wsId),
    enabled: Boolean(wsId),
  });
  const { data: agents = [] } = useQuery({
    ...agentListOptions(wsId),
    enabled: Boolean(wsId),
  });
  const { data: sessions = [] } = useQuery({
    ...chatSessionsOptions(wsId),
    enabled: Boolean(wsId),
  });
  const zaloQuery = useQuery({
    ...zaloInstallationsOptions(wsId, Boolean(wsId) && zaloEnabled),
    enabled: Boolean(wsId) && zaloEnabled,
  });
  const hasActiveZalo = (zaloQuery.data?.installations ?? []).some(
    (installation) => installation.status === "active",
  );
  const showZaloCard =
    zaloEnabled &&
    Boolean(wsId) &&
    zaloQuery.isSuccess &&
    zaloQuery.data?.configured === true &&
    !hasActiveZalo;

  const jobs = useMemo(
    () => visibleJobCards(jobsFor(activeProfession), packsEnabled),
    [activeProfession, packsEnabled],
  );
  const activeJob = useMemo(
    () => jobs.find((j) => j.id === activeJobId) ?? null,
    [jobs, activeJobId],
  );
  const activeJobText = activeJob ? getJobText(activeJob, locale) : null;

  const hasOnlineMachine =
    pickRuntime({ runtimes, squadRuntimeId: null, userId: user?.id ?? "" }) !== null;
  const showNoMachine = Boolean(wsId) && !runtimesPending && !hasOnlineMachine;
  const connectBannerDismissed = useConnectMachineBanner((s) => s.dismissed);
  const dismissConnectBanner = useConnectMachineBanner((s) => s.dismiss);

  const mikaAgent = useMemo(
    () => agents.find((a) => !a.archived_at && isMikaAgent(a)) ?? null,
    [agents],
  );
  const mikaSession = useMemo(
    () =>
      mikaAgent
        ? sessions.find((s) => s.agent_id === mikaAgent.id && s.status !== "archived") ?? null
        : null,
    [mikaAgent, sessions],
  );

  const openMikaChat = () => {
    const trimmed = mikaPrompt.trim();
    const chat = typeof useChatStore.getState === "function" ? useChatStore.getState() : undefined;
    if (chat) {
      if (mikaAgent) chat.setSelectedAgentId(mikaAgent.id);
      chat.setSelectedProjectId(null);
      chat.setActiveSession(mikaSession?.id ?? null);
      if (trimmed) {
        chat.setInputDraft(mikaSession?.id ?? DRAFT_NEW_SESSION, trimmed);
      }
      if (chat.floatingChatEnabled && !isFloatingChatRouteSuppressed(pathname, wsPaths.chat())) {
        chat.setOpen(true);
        return;
      }
    }
    if (mikaSession) {
      push(wsPaths.chatSession(mikaSession.id));
    } else if (mikaAgent) {
      push(wsPaths.chatWithAgent(mikaAgent.id));
    } else {
      push(wsPaths.chat());
    }
  };

  const voice = useComposerVoice({
    insert: (text) => {
      setMikaPrompt((current) => {
        const prefix = current.trimEnd();
        return prefix ? `${prefix} ${text}` : text;
      });
      return true;
    },
    submit: openMikaChat,
    scope: `simple-home-mika:${wsId}`,
  });

  if (needsProfessionPicker) {
    return (
      <div className="flex min-h-0 flex-1 flex-col overflow-y-auto">
        <PageHeader>
          <h1 className="text-body font-medium">{t(($) => $.home.title)}</h1>
        </PageHeader>
        <ProfessionPicker onSelect={(profession) => setPickedProfession(profession)} />
    </div>
    );
  }

  return (
    <div className="flex min-h-0 flex-1 flex-col overflow-y-auto">
      <PageHeader>
        <h1 className="text-body font-medium">{t(($) => $.home.title)}</h1>
      </PageHeader>

      <div className="mx-auto flex w-full max-w-2xl flex-col gap-6 px-4 py-6">
        {storedRole && <StarterTeamCard role={storedRole} />}

        {showNoMachine && !connectBannerDismissed && (
          // A banner, not a block: the jobs below work once a machine is connected.
          <Card size="sm" className="flex-row flex-wrap items-center justify-between gap-3 p-4">
            <p className="min-w-0 flex-1 text-body text-foreground">
              {t(($) => $.home.connect_banner_title)}
            </p>
            <div className="flex shrink-0 items-center gap-2">
              <Button type="button" variant="ghost" size="sm" onClick={dismissConnectBanner}>
                {t(($) => $.home.connect_banner_dismiss)}
              </Button>
              <AppLink
                href={wsPaths.runtimes()}
                className="inline-flex h-8 items-center rounded-md bg-primary px-3 text-caption font-medium text-primary-foreground transition-colors hover:bg-primary/90"
              >
                {t(($) => $.home.no_machine_action)}
              </AppLink>
            </div>
          </Card>
        )}

        <section className="flex flex-col gap-3">
          <div className="flex flex-wrap items-center justify-between gap-2">
            <h2 className="font-heading text-title-sm font-medium text-foreground">
              {t(($) => $.home.jobs_heading)}
            </h2>
            {showProfessionSwitch && (
              <div className="flex items-center gap-1.5">
                <Button
                  type="button"
                  size="xs"
                  variant={activeProfession === "teacher" ? "brand" : "outline"}
                  onClick={() => setFallbackProfession("teacher")}
                >
                  {t(($) => $.home.profession_teacher)}
                </Button>
                <Button
                  type="button"
                  size="xs"
                  variant={activeProfession === "real_estate" ? "brand" : "outline"}
                  onClick={() => setFallbackProfession("real_estate")}
                >
                  {t(($) => $.home.profession_real_estate)}
                </Button>
            </div>
            )}
        </div>

          <div className="flex flex-col gap-3">
            {jobs.map((job) => {
              const jobText = getJobText(job, locale);
              return (
                <button
                  key={job.id}
                  type="button"
                  onClick={() => setActiveJobId(job.id)}
                  className="group flex w-full cursor-pointer flex-col gap-1.5 rounded-card border border-surface-border bg-surface p-4 text-left shadow-[var(--surface-shadow)] transition-colors hover:border-ring/50 hover:bg-surface-hover focus-visible:outline-2 focus-visible:outline-solid focus-visible:outline-ring"
                >
                  <div className="flex items-start justify-between gap-2">
                    <span className="min-w-0 flex-1 font-heading text-body font-medium text-foreground">
                      {jobText.title}
                    </span>
                    <ArrowRight
                      className="mt-0.5 size-4 shrink-0 text-muted-foreground transition-transform group-hover:translate-x-0.5"
                      aria-hidden="true"
                    />
                </div>
                  {jobText.description && (
                    <p className="text-body text-muted-foreground">{jobText.description}</p>
                  )}
                  <p className="text-caption text-muted-foreground">
                    {t(($) => $.job_card.no_personal_data)}
                  </p>
                </button>
              );
            })}
        </div>
        </section>

        <section>
          <Card size="sm">
            <CardHeader>
              <CardTitle className="flex items-center gap-2">
                <MessageSquare className="size-4 text-muted-foreground" aria-hidden="true" />
                <span>{t(($) => $.home.other_task_title)}</span>
              </CardTitle>
              <CardDescription className="sr-only">
                {t(($) => $.home.other_task_action)}
              </CardDescription>
            </CardHeader>
            <CardContent className="flex flex-col gap-2">
              <div
                ref={voice.rootRef}
                onFocusCapture={voice.onFocusCapture}
                className="relative flex flex-col gap-2 rounded-lg border border-surface-border bg-background p-2"
              >
                <VoiceHud voice={voice} />
                <VoiceSetupDialog voice={voice} />
                <Textarea
                  ref={mikaInputRef}
                  value={mikaPrompt}
                  rows={2}
                  placeholder={t(($) => $.home.other_task_placeholder)}
                  onChange={(event) => setMikaPrompt(event.target.value)}
                  onKeyDown={(event) => {
                    if (event.key === "Enter" && !event.shiftKey && !event.nativeEvent.isComposing) {
                      event.preventDefault();
                      openMikaChat();
                    }
                  }}
                  className="min-h-14 resize-none border-0 bg-transparent p-1 shadow-none focus-visible:ring-0"
                />
                <VoiceErrorRow voice={voice} />
                <div className="flex items-center justify-between gap-2">
                  {voice.showStrip ? (
                    <VoiceStrip voice={voice} />
                  ) : (
                    <>
                      <div className={cn("flex items-center gap-1")}>
                        <VoiceMicButton voice={voice} />
                    </div>
                      <Button type="button" size="sm" onClick={openMikaChat}>
                        {t(($) => $.home.other_task_action)}
                      </Button>
                    </>
                  )}
              </div>
            </div>
            </CardContent>
          </Card>
        </section>

        {showZaloCard && (
          <section data-testid="simple-zalo-card">
            <Card size="sm">
              <CardHeader>
                <CardTitle className="flex items-center gap-2">
                  <MessageCircle className="size-4 text-muted-foreground" aria-hidden="true" />
                  <span>{t(($) => $.home.zalo_card_title)}</span>
                </CardTitle>
                <CardDescription>
                  {t(($) => $.home.zalo_card_description)}
                </CardDescription>
              </CardHeader>
              <CardContent className="flex justify-end">
                <Button
                  type="button"
                  size="sm"
                  variant="outline"
                  onClick={() => {
                    if (mikaAgent) {
                      setZaloDialogOpen(true);
                    } else {
                      push(`${wsPaths.settings()}?tab=channels`);
                    }
                  }}
                >
                  {t(($) => $.home.zalo_card_action)}
                </Button>
              </CardContent>
            </Card>
          </section>
        )}

        <RecentTasks />
    </div>

      <Dialog
        open={Boolean(activeJob)}
        onOpenChange={(open) => {
          if (!open) setActiveJobId(null);
        }}
      >
        <DialogContent className="sm:max-w-lg">
          {activeJob && activeJobText && (
            <>
              <DialogHeader>
                <DialogTitle>{activeJobText.title}</DialogTitle>
                {activeJobText.description && (
                  <DialogDescription>{activeJobText.description}</DialogDescription>
                )}
              </DialogHeader>
              <JobForm
                key={activeJob.id}
                job={activeJob}
                onSuccess={() => setActiveJobId(null)}
                onCancel={() => setActiveJobId(null)}
              />
            </>
          )}
        </DialogContent>
      </Dialog>
      <Dialog
        open={zaloDialogOpen && Boolean(mikaAgent)}
        onOpenChange={(open) => {
          if (!zaloDialogBusy) setZaloDialogOpen(open);
        }}
      >
        <DialogContent className="sm:max-w-lg" showCloseButton={!zaloDialogBusy}>
          <DialogHeader>
            <DialogTitle>{t(($) => $.home.zalo_card_title)}</DialogTitle>
            <DialogDescription>
              {t(($) => $.home.zalo_card_description)}
            </DialogDescription>
          </DialogHeader>
          {mikaAgent ? (
            <ZaloConnectSteps
              wsId={wsId}
              agentId={mikaAgent.id}
              onClose={() => setZaloDialogOpen(false)}
              onBusyChange={setZaloDialogBusy}
            />
          ) : null}
        </DialogContent>
      </Dialog>
    </div>
  );
}
