"use client";

import { useState } from "react";
import { toast } from "sonner";
import { useQuery } from "@tanstack/react-query";
import {
  canGovern,
  goalDetailOptions,
  metricReadingsOptions,
  useActivateGoal,
  useSetGoalConfidence,
  useSetGoalStatus,
  type GoalConfidence,
  type KeyResult,
} from "@delegora/core/governance";
import { useWorkspaceId } from "@delegora/core/hooks";
import { useCurrentMember } from "@delegora/core/permissions";
import { Button } from "@delegora/ui/components/ui/button";
import { Input } from "@delegora/ui/components/ui/input";
import { Progress } from "@delegora/ui/components/ui/progress";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@delegora/ui/components/ui/select";
import { Skeleton } from "@delegora/ui/components/ui/skeleton";
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from "@delegora/ui/components/ui/table";
import { AlertCircle, Calendar, Info, X } from "@delegora/ui/icons";
import { useT } from "../i18n";
import { GoalConfidenceChip, GoalStatusBadge } from "./goal-badges";
import { GovernanceAddReading } from "./governance-add-reading";
import { GovernanceCard } from "./governance-layout";
import { GovernanceSparkline } from "./governance-sparkline";
import { progressPercent } from "./goals-tree";

const OVERRIDES: GoalConfidence[] = ["on_track", "at_risk", "off_track"];
const CLOSE_AS = ["achieved", "missed", "dropped"] as const;
const CLEAR = "__clear__";

/** One goal: its readings per key result, the links it has, and the boss's actions. */
export function GovernanceGoalDetail({ goalId, onClose }: { goalId: string; onClose: () => void }) {
  const { t } = useT("governance");
  const wsId = useWorkspaceId();
  const { role } = useCurrentMember(wsId);
  const detail = useQuery(goalDetailOptions(wsId, goalId));
  const activate = useActivateGoal(wsId);
  const setStatus = useSetGoalStatus(wsId);
  const setConfidence = useSetGoalConfidence(wsId);
  const [overrideValue, setOverrideValue] = useState<string>(CLEAR);
  const [overrideNote, setOverrideNote] = useState("");

  const goal = detail.data?.goal;
  if (detail.isPending) {
    return (
      <GovernanceCard className="flex flex-col gap-3 p-5" >
        <p className="sr-only">{t(($) => $.goals.loading)}</p>
        <Skeleton className="h-6 w-2/3" />
        <Skeleton className="h-4 w-1/2" />
        <Skeleton className="h-24 w-full" />
      </GovernanceCard>
    );
  }
  if (!goal || !goal.id) {
    return (
      <GovernanceCard className="flex items-center gap-2.5 p-4 text-body text-destructive">
        <AlertCircle aria-hidden="true" className="size-4 shrink-0" />
        <p role="alert">{t(($) => $.goals.detail.load_failed)}</p>
      </GovernanceCard>
    );
  }

  const editable = canGovern(role);
  const fail = () => toast.error(t(($) => $.goals.detail.action_failed));
  const percent = progressPercent(goal.progress);
  // Readings for a new reading go where the first key result reads; the goal's own scope otherwise.
  const firstKR = goal.key_results[0];
  const readingScope = firstKR
    ? { type: firstKR.scope_type, id: firstKR.scope_id }
    : { type: goal.scope_type, id: goal.scope_id };

  const saveOverride = () => {
    const confidence = overrideValue === CLEAR ? null : (overrideValue as GoalConfidence);
    setConfidence.mutate(
      { id: goal.id, confidence, note: overrideNote },
      {
        onSuccess: () => {
          setOverrideNote("");
          toast.success(t(($) => $.goals.detail.override_saved));
        },
        onError: fail,
      },
    );
  };

  return (
    <section aria-label={goal.title}>
      <GovernanceCard className="overflow-hidden">
        <header className="flex flex-col gap-3 border-b border-surface-border bg-muted/20 p-5">
          <div className="flex items-start justify-between gap-3">
            <h2 className="min-w-0 flex-1 break-words text-title-sm font-semibold text-foreground">
              {goal.title}
            </h2>
            <Button type="button" variant="ghost" size="sm" onClick={onClose} className="shrink-0">
              <X aria-hidden="true" />
              {t(($) => $.goals.detail.close)}
            </Button>
          </div>

          <div className="flex flex-wrap items-center gap-2">
            <GoalStatusBadge status={goal.status} />
            <GoalConfidenceChip confidence={goal.confidence} overridden={!!goal.confidence_override} />
            <span className="inline-flex items-center gap-1 text-caption tabular-nums text-muted-foreground">
              <Calendar aria-hidden="true" className="size-3.5 shrink-0 text-faint-foreground" />
              {t(($) => $.goals.detail.period, { start: goal.period_start, end: goal.period_end })}
            </span>
          </div>

          {goal.confidence_override ? (
            <div
              data-testid="goal-override-note"
              className="flex items-start gap-2 rounded-lg border border-surface-border bg-surface px-3 py-2 text-caption text-muted-foreground"
            >
              <Info aria-hidden="true" className="mt-0.5 size-3.5 shrink-0 text-muted-foreground" />
              <p className="min-w-0 flex-1 leading-relaxed">
                {t(($) => $.goals.detail.override_note, {
                  derived: t(($) => $.goals.confidence[goal.derived_confidence]),
                  note: goal.confidence_note,
                })}
              </p>
            </div>
          ) : null}

          {goal.why ? (
            <p className="text-body leading-relaxed text-muted-foreground break-words">{goal.why}</p>
          ) : null}

          <div className="flex items-center gap-3 pt-0.5">
            {percent == null ? (
              <span className="text-caption text-muted-foreground">{t(($) => $.goals.progress_none)}</span>
            ) : (
              <>
                <Progress value={percent} className="flex-1" />
                <span className="shrink-0 text-label font-semibold tabular-nums text-foreground">
                  {t(($) => $.goals.progress, { percent })}
                </span>
              </>
            )}
          </div>
        </header>

        <div className="flex flex-col gap-5 p-5">
          {goal.key_results.length > 0 ? (
            <div className="flex flex-col gap-2">
              <h3 className="text-label font-semibold text-foreground">
                {t(($) => $.goals.detail.key_results)}
              </h3>
              <div className="overflow-hidden rounded-lg border border-surface-border">
                <Table className="text-caption">
                  <caption className="sr-only">{t(($) => $.goals.detail.key_results)}</caption>
                  <TableHeader className="bg-muted/35">
                    <TableRow className="hover:bg-transparent">
                      <TableHead className="h-9 px-3 text-caption font-medium text-muted-foreground">
                        {t(($) => $.goals.detail.kr_title)}
                      </TableHead>
                      <TableHead className="h-9 px-3 text-caption font-medium text-muted-foreground">
                        {t(($) => $.goals.detail.kr_range)}
                      </TableHead>
                      <TableHead className="h-9 px-3 text-caption font-medium text-muted-foreground">
                        {t(($) => $.goals.detail.kr_now)}
                      </TableHead>
                      <TableHead className="h-9 px-3 text-caption font-medium text-muted-foreground">
                        {t(($) => $.goals.detail.kr_progress)}
                      </TableHead>
                      <TableHead className="h-9 px-3 text-caption font-medium text-muted-foreground">
                        {t(($) => $.goals.detail.kr_trend)}
                      </TableHead>
                    </TableRow>
                  </TableHeader>
                  <TableBody>
                    {goal.key_results.map((kr) => (
                      <KeyResultRow key={kr.id} kr={kr} wsId={wsId} />
                    ))}
                  </TableBody>
                </Table>
              </div>
            </div>
          ) : null}

          {detail.data?.child_goals.length ? (
            <div className="flex flex-col gap-2">
              <h3 className="text-label font-semibold text-foreground">
                {t(($) => $.goals.detail.child_goals)}
              </h3>
              <ul className="flex flex-col divide-y divide-surface-border rounded-lg border border-surface-border">
                {detail.data.child_goals.map((child) => (
                  <li key={child.id} className="flex flex-wrap items-center justify-between gap-2 px-3 py-2 text-label">
                    <span className="min-w-0 flex-1 break-words font-medium text-foreground">{child.title}</span>
                    <GoalStatusBadge status={child.status} />
                  </li>
                ))}
              </ul>
            </div>
          ) : null}

          {goal.source_proposal_id ? (
            <p className="text-caption text-muted-foreground">
              {t(($) => $.goals.detail.source_proposal, { id: goal.source_proposal_id })}
            </p>
          ) : null}

          {editable && (goal.status === "draft" || goal.status === "active") ? (
            <div className="flex flex-col gap-4 border-t border-surface-border pt-4">
              {goal.status === "draft" ? (
                <div>
                  <Button
                    type="button"
                    size="sm"
                    disabled={activate.isPending}
                    aria-busy={activate.isPending || undefined}
                    onClick={() => activate.mutate(goal.id, { onError: fail })}
                  >
                    {t(($) => $.goals.detail.activate)}
                  </Button>
                </div>
              ) : null}
              {goal.status === "active" ? (
                <>
                  <div className="flex flex-wrap gap-2">
                    {CLOSE_AS.map((status) => (
                      <Button
                        key={status}
                        type="button"
                        variant="outline"
                        size="sm"
                        disabled={setStatus.isPending}
                        onClick={() => setStatus.mutate({ id: goal.id, status }, { onError: fail })}
                      >
                        {t(($) => $.goals.detail.close_as[status])}
                      </Button>
                    ))}
                  </div>
                  <div className="flex flex-col gap-2.5 rounded-lg border border-surface-border bg-muted/25 p-3.5">
                    <h3 className="text-label font-medium text-foreground">
                      {t(($) => $.goals.detail.override_heading)}
                    </h3>
                    <div className="grid grid-cols-1 gap-2 sm:grid-cols-[11rem_minmax(0,1fr)_auto] sm:items-center">
                      <Select
                        value={overrideValue}
                        onValueChange={(next) => setOverrideValue(next ?? CLEAR)}
                        items={[
                          { value: CLEAR, label: t(($) => $.goals.detail.override_clear) },
                          ...OVERRIDES.map((c) => ({ value: c, label: t(($) => $.goals.confidence[c]) })),
                        ]}
                      >
                        <SelectTrigger aria-label={t(($) => $.goals.detail.override_heading)} className="w-full">
                          <SelectValue />
                        </SelectTrigger>
                        <SelectContent>
                          <SelectItem value={CLEAR}>{t(($) => $.goals.detail.override_clear)}</SelectItem>
                          {OVERRIDES.map((c) => (
                            <SelectItem key={c} value={c}>
                              {t(($) => $.goals.confidence[c])}
                            </SelectItem>
                          ))}
                        </SelectContent>
                      </Select>
                      <Input
                        aria-label={t(($) => $.goals.detail.override_why)}
                        placeholder={t(($) => $.goals.detail.override_why)}
                        value={overrideNote}
                        onChange={(e) => setOverrideNote(e.target.value)}
                        maxLength={2000}
                        className="w-full"
                      />
                      <Button
                        type="button"
                        size="sm"
                        disabled={setConfidence.isPending || (overrideValue !== CLEAR && !overrideNote.trim())}
                        aria-busy={setConfidence.isPending || undefined}
                        onClick={saveOverride}
                      >
                        {t(($) => $.goals.detail.override_save)}
                      </Button>
                    </div>
                  </div>
                </>
              ) : null}
            </div>
          ) : null}

          <div className="flex flex-col gap-3 border-t border-surface-border pt-4">
            <h3 className="text-label font-semibold text-foreground">{t(($) => $.reading.title)}</h3>
            <div className="rounded-lg border border-surface-border bg-muted/25 p-3.5">
              <GovernanceAddReading wsId={wsId} defaultScope={readingScope} defaultKey={firstKR?.metric_key} />
            </div>
          </div>
        </div>
      </GovernanceCard>
    </section>
  );
}

/** One key result: its range, the latest reading and its progress, with the readings as a line. */
function KeyResultRow({ kr, wsId }: { kr: KeyResult; wsId: string }) {
  const { t } = useT("governance");
  const percent = progressPercent(kr.progress);
  const series = useQuery(
    metricReadingsOptions(wsId, kr.metric_key, { scope_type: kr.scope_type, scope_id: kr.scope_id, limit: 60 }),
  );
  // The list is newest first; the line reads oldest first.
  const values = (series.data ?? []).map((r) => r.value).reverse();
  return (
    <TableRow>
      <TableCell className="min-w-36 whitespace-normal px-3 py-2.5">
        <div className="font-medium text-foreground">{kr.title}</div>
        <div className="font-mono text-micro text-muted-foreground">{kr.metric_key}</div>
      </TableCell>
      <TableCell className="px-3 py-2.5 tabular-nums text-muted-foreground">
        {t(($) => $.goals.detail.kr_from_to, { start: kr.start_value, target: kr.target_value })}
      </TableCell>
      <TableCell className="px-3 py-2.5 font-medium tabular-nums text-foreground">
        {kr.current_value == null ? t(($) => $.goals.no_reading) : String(kr.current_value)}
      </TableCell>
      <TableCell className="px-3 py-2.5 font-medium tabular-nums text-foreground">
        {percent == null ? "—" : `${percent}%`}
      </TableCell>
      <TableCell className="px-3 py-2.5">
        <GovernanceSparkline values={values} label={t(($) => $.goals.detail.kr_trend_label, { title: kr.title })} />
      </TableCell>
    </TableRow>
  );
}
