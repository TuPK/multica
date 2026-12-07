"use client";

import { useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { toast } from "sonner";
import {
  canGovern,
  companyStateOptions,
  timezoneOptions,
  useSetCompanyState,
  useSetQuietHours,
  type CompanyState,
  type QuietHours,
  type SelectableCompanyState,
  DIGEST_MODES,
  digestModeOptions,
  useSetDigestMode,
} from "@delegora/core/governance";
import { useWorkspaceId } from "@delegora/core/hooks";
import { useCurrentMember } from "@delegora/core/permissions";
import { Button } from "@delegora/ui/components/ui/button";
import {
  AlertDialog,
  AlertDialogAction,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle,
} from "@delegora/ui/components/ui/alert-dialog";
import { Label } from "@delegora/ui/components/ui/label";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@delegora/ui/components/ui/select";
import { Switch } from "@delegora/ui/components/ui/switch";
import { TimeInput } from "@delegora/ui/components/ui/time-input";
import { AlertCircle, Info, Moon, Newspaper, Pause, Play, Power, TriangleAlert } from "@delegora/ui/icons";
import { useT } from "../i18n";
import { GovernanceHealthSection } from "./governance-health-section";
import { AttentionBudgetSection } from "./attention-budget-section";
import { JurySettingsLine } from "./jury-settings-line";
import { AttentionQueueSection } from "./attention-queue-section";
import {
  GovernanceCard,
  GovernanceReadOnlyBanner,
  GovernanceStatusPill,
  GovernanceTabBody,
  type GovernanceTone,
} from "./governance-layout";
import { EffectPolicyGrid } from "../durable/effects/effect-policy-grid";
import { useEffectsEnabled } from "../durable/effects/use-effects-enabled";
import { usePrincipalEnabled } from "../durable/principal/use-principal-enabled";

const SELECTABLE_STATES: readonly SelectableCompanyState[] = ["running", "quiet", "paused"];

const STATE_TONE: Record<CompanyState, GovernanceTone> = {
  running: "success",
  quiet: "info",
  paused: "warning",
  unknown: "neutral",
};

/**
 * The company's controls: its state, the daily quiet window and the stop
 * action. Every change waits for the server and then shows what it kept; the
 * segmented control and the quiet hours never move ahead of the response.
 */
export function GovernanceControlsTab() {
  const { t } = useT("governance");
  const wsId = useWorkspaceId();
  const { role } = useCurrentMember(wsId);
  const editable = canGovern(role);
  const company = useQuery(companyStateOptions(wsId));
  const setState = useSetCompanyState(wsId);
  const [confirmingStop, setConfirmingStop] = useState(false);

  const info = company.data;
  // The segmented control shows the boss's setting; `state` is what is in force
  // now, which a quiet window can change without touching the setting.
  const setting: CompanyState = info?.setting ?? "unknown";
  const state: CompanyState = info?.state ?? "unknown";
  const busy = setState.isPending;
  const effectsOn = useEffectsEnabled();
  const principalOn = usePrincipalEnabled();

  const choose = (next: SelectableCompanyState) => {
    if (!editable || busy || next === setting) return;
    setState.mutate({ state: next }, { onError: () => toast.error(t(($) => $.controls.state_save_failed)) });
  };

  const stopRunningWork = () => {
    setState.mutate(
      { state: "paused", stop_running: true },
      {
        onSuccess: () => setConfirmingStop(false),
        onError: () => toast.error(t(($) => $.controls.state_save_failed)),
      },
    );
  };

  return (
    <GovernanceTabBody>
      {!editable ? <GovernanceReadOnlyBanner>{t(($) => $.controls.read_only)}</GovernanceReadOnlyBanner> : null}

      <div className="grid grid-cols-1 gap-6 lg:grid-cols-2">
        <section aria-labelledby="governance-state-heading" className="flex min-w-0 flex-col">
          <GovernanceCard className="flex h-full flex-col overflow-hidden">
            <div className="flex flex-wrap items-center justify-between gap-3 border-b border-surface-border bg-muted/25 px-5 py-3.5">
              <div className="flex min-w-0 items-center gap-2">
                <Power aria-hidden="true" className="size-4 shrink-0 text-muted-foreground" />
                <h2 id="governance-state-heading" className="text-title-sm font-semibold text-foreground">
                  {t(($) => $.controls.state_heading)}
                </h2>
              </div>
              {info && editable ? (
                <Button
                  type="button"
                  size="sm"
                  variant={state === "paused" ? "brand" : "outline"}
                  disabled={busy}
                  aria-busy={busy || undefined}
                  onClick={() => choose(state === "paused" ? "running" : "paused")}
                >
                  {state === "paused" ? <Play aria-hidden="true" /> : <Pause aria-hidden="true" />}
                  {state === "paused" ? t(($) => $.controls.resume) : t(($) => $.controls.pause)}
                </Button>
              ) : null}
            </div>

            <div className="flex flex-1 flex-col gap-4 p-5">
              {company.isError ? (
                <div className="flex items-center gap-2 text-caption text-destructive">
                  <AlertCircle aria-hidden="true" className="size-4 shrink-0" />
                  <p role="alert">{t(($) => $.controls.state_load_failed)}</p>
                </div>
              ) : null}

              {info ? (
                <div
                  role="group"
                  aria-label={t(($) => $.controls.state_heading)}
                  className="inline-flex w-fit flex-wrap gap-1 rounded-lg bg-muted p-1"
                >
                  {SELECTABLE_STATES.map((option) => {
                    const selected = setting === option;
                    return (
                      <Button
                        key={option}
                        type="button"
                        size="sm"
                        variant={selected ? "brand" : "ghost"}
                        aria-pressed={selected}
                        disabled={!editable || busy}
                        onClick={() => choose(option)}
                      >
                        {t(($) => $.controls.state[option])}
                      </Button>
                    );
                  })}
                </div>
              ) : null}

              {info && state !== setting ? (
                <GovernanceStatusPill tone={STATE_TONE[state]} dot>
                  {t(($) => $.controls.in_force, { state: t(($) => $.controls.state[state]) })}
                </GovernanceStatusPill>
              ) : null}

              {state === "paused" ? (
                <div className="flex items-start gap-2 rounded-lg border border-warning/35 bg-warning/10 px-3 py-2.5 text-caption text-foreground">
                  <Info aria-hidden="true" className="mt-0.5 size-3.5 shrink-0 text-warning" />
                  <p className="leading-relaxed">{t(($) => $.controls.pause_hint)}</p>
                </div>
              ) : null}
            </div>

            <div className="flex flex-wrap items-center justify-between gap-3 border-t border-surface-border bg-destructive/[0.03] px-5 py-3.5">
              <Button
                type="button"
                size="sm"
                variant="outline"
                className="border-destructive/30 text-destructive hover:bg-destructive/10 hover:text-destructive"
                disabled={!editable || busy || !info}
                onClick={() => setConfirmingStop(true)}
              >
                <TriangleAlert aria-hidden="true" />
                {t(($) => $.controls.stop_work)}
              </Button>
            </div>
          </GovernanceCard>
        </section>

        {info ? (
          <section aria-labelledby="governance-quiet-heading" className="flex min-w-0 flex-col">
            <QuietHoursForm
              key={JSON.stringify(info.quiet_hours)}
              wsId={wsId}
              initial={info.quiet_hours}
              editable={editable}
            />
          </section>
        ) : null}
      </div>

      <div className="grid grid-cols-1 gap-6 lg:grid-cols-2">
        <DigestModeSection wsId={wsId} editable={editable} />
        <JurySettingsLine />
        <AttentionBudgetSection wsId={wsId} editable={editable} />
        {principalOn ? <AttentionQueueSection wsId={wsId} /> : null}
      </div>

      <GovernanceHealthSection />

      {effectsOn ? <EffectPolicyGrid /> : null}

      <AlertDialog
        open={confirmingStop}
        onOpenChange={(open) => {
          // The dialog stays up while the pause is in flight; it closes once the server has answered.
          if (!open && busy) return;
          setConfirmingStop(open);
        }}
      >
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>{t(($) => $.controls.stop_confirm_title)}</AlertDialogTitle>
            <AlertDialogDescription>{t(($) => $.controls.stop_confirm_description)}</AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel>{t(($) => $.controls.cancel)}</AlertDialogCancel>
            <AlertDialogAction
              variant="destructive"
              disabled={busy}
              aria-busy={busy || undefined}
              onClick={stopRunningWork}
            >
              {t(($) => $.controls.stop_confirm_action)}
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </GovernanceTabBody>
  );
}

/**
 * The quiet window as a draft. It is keyed by the saved value, so a saved
 * change (or a refetch that brings one) starts the form again from the server.
 */
function QuietHoursForm({
  wsId,
  initial,
  editable,
}: {
  wsId: string;
  initial: QuietHours;
  editable: boolean;
}) {
  const { t } = useT("governance");
  const save = useSetQuietHours(wsId);
  const [draft, setDraft] = useState<QuietHours>(initial);
  const dirty = draft.enabled !== initial.enabled
    || draft.start !== initial.start
    || draft.end !== initial.end
    || draft.timezone !== initial.timezone;
  const zones = timezoneOptions(draft.timezone);
  const busy = save.isPending;

  return (
    <GovernanceCard className="flex h-full flex-col overflow-hidden">
      <form
        className="flex h-full flex-col"
        onSubmit={(event) => {
          event.preventDefault();
          if (!editable || !dirty || busy) return;
          save.mutate(draft, {
            onSuccess: () => toast.success(t(($) => $.controls.quiet_saved)),
            onError: () => toast.error(t(($) => $.controls.quiet_save_failed)),
          });
        }}
      >
        <div className="flex flex-wrap items-center justify-between gap-3 border-b border-surface-border bg-muted/25 px-5 py-3.5">
          <div className="flex min-w-0 items-center gap-2">
            <Moon aria-hidden="true" className="size-4 shrink-0 text-muted-foreground" />
            <h2 id="governance-quiet-heading" className="text-title-sm font-semibold text-foreground">
              {t(($) => $.controls.quiet_heading)}
            </h2>
          </div>
          <div className="flex items-center gap-2.5">
            <Label htmlFor="governance-quiet-enabled" className="text-caption font-medium text-muted-foreground">
              {t(($) => $.controls.quiet_enabled)}
            </Label>
            <Switch
              id="governance-quiet-enabled"
              checked={draft.enabled}
              disabled={!editable || busy}
              onCheckedChange={(enabled) => setDraft({ ...draft, enabled })}
            />
          </div>
        </div>

        <div className="flex flex-1 flex-col gap-4 p-5">
          <div className="flex flex-wrap items-end gap-4">
            <div className="flex flex-col gap-1.5">
              <span className="text-caption font-medium text-foreground">{t(($) => $.controls.quiet_from)}</span>
              <TimeInput
                value={draft.start}
                disabled={!editable || busy}
                hourLabel={t(($) => $.controls.quiet_hour)}
                minuteLabel={t(($) => $.controls.quiet_minute)}
                onChange={(start) => setDraft({ ...draft, start })}
              />
            </div>
            <div className="flex flex-col gap-1.5">
              <span className="text-caption font-medium text-foreground">{t(($) => $.controls.quiet_until)}</span>
              <TimeInput
                value={draft.end}
                disabled={!editable || busy}
                hourLabel={t(($) => $.controls.quiet_hour)}
                minuteLabel={t(($) => $.controls.quiet_minute)}
                onChange={(end) => setDraft({ ...draft, end })}
              />
            </div>
          </div>

          <div className="flex flex-col gap-1.5">
            <span className="text-caption font-medium text-foreground">{t(($) => $.controls.quiet_timezone)}</span>
            <Select
              items={zones.map((zone) => ({ value: zone, label: zone }))}
              value={draft.timezone}
              disabled={!editable || busy}
              onValueChange={(timezone) => {
                if (timezone) setDraft({ ...draft, timezone });
              }}
            >
              <SelectTrigger aria-label={t(($) => $.controls.quiet_timezone)} className="w-full sm:max-w-sm">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                {zones.map((zone) => (
                  <SelectItem key={zone} value={zone}>
                    {zone}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
          </div>

          <p className="text-caption leading-relaxed text-muted-foreground">{t(($) => $.controls.quiet_hint)}</p>
        </div>

        <div className="flex justify-end border-t border-surface-border bg-muted/25 px-5 py-3">
          <Button type="submit" size="sm" disabled={!editable || !dirty || busy} aria-busy={busy || undefined}>
            {t(($) => $.controls.quiet_save)}
          </Button>
        </div>
      </form>
    </GovernanceCard>
  );
}

/**
 * The Secretary's digest source (spec 4.8): automatic, squads or floors, with a
 * note of what automatic resolves to at the current squad count.
 */
function DigestModeSection({ wsId, editable }: { wsId: string; editable: boolean }) {
  const { t } = useT("governance");
  const { data } = useQuery(digestModeOptions(wsId));
  const save = useSetDigestMode(wsId);
  if (!data) return null;
  const label = t(($) => $.controls.digest_heading);
  return (
    <section className="flex min-w-0 flex-col" aria-labelledby="governance-digest-heading">
      <GovernanceCard className="flex h-full flex-col overflow-hidden">
        <div className="flex items-center gap-2 border-b border-surface-border bg-muted/25 px-5 py-3.5">
          <Newspaper aria-hidden="true" className="size-4 shrink-0 text-muted-foreground" />
          <h2 id="governance-digest-heading" className="text-title-sm font-semibold text-foreground">
            {label}
          </h2>
        </div>
        <div className="flex flex-1 flex-col gap-3.5 p-5">
          <div role="group" aria-label={label} className="inline-flex w-fit flex-wrap gap-1 rounded-lg bg-muted p-1">
            {DIGEST_MODES.map((mode) => {
              const selected = data.setting === mode;
              return (
                <Button
                  key={mode}
                  type="button"
                  size="sm"
                  variant={selected ? "brand" : "ghost"}
                  aria-pressed={selected}
                  disabled={!editable || save.isPending}
                  onClick={() =>
                    save.mutate(mode, {
                      onError: () => toast.error(t(($) => $.controls.digest_save_failed)),
                    })
                  }
                >
                  {t(($) => $.controls.digest_mode[mode])}
                </Button>
              );
            })}
          </div>
          <p className="text-caption leading-relaxed text-muted-foreground">
            {t(($) => $.controls.digest_note, {
              resolved: t(($) => $.controls.digest_mode[data.resolved]),
              count: data.active_squads,
              threshold: data.auto_floor_threshold,
            })}
          </p>
        </div>
      </GovernanceCard>
    </section>
  );
}
