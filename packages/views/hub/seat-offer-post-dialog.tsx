"use client";

import { useState, type FormEvent } from "react";
import { useQuery } from "@tanstack/react-query";
import { toast } from "sonner";
import { ApiError, errorCode } from "@delegora/core/api";
import { squadListOptions } from "@delegora/core/workspace/queries";
import { runtimeDisplayLabel, runtimeListOptions } from "@delegora/core/runtimes";
import {
  SEAT_OFFER_BUDGET_PERIODS,
  useCreateSeatOffer,
  type SeatOfferBudgetPeriod,
} from "@delegora/core/durable/seat-offers";
import { Button } from "@delegora/ui/components/ui/button";
import {
  Dialog,
  DialogClose,
  DialogContent,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@delegora/ui/components/ui/dialog";
import { Input } from "@delegora/ui/components/ui/input";
import { Label } from "@delegora/ui/components/ui/label";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@delegora/ui/components/ui/select";
import { Textarea } from "@delegora/ui/components/ui/textarea";
import { useT } from "../i18n";
import {
  parseBudgetInput,
  parseEnvelopeInput,
  SEAT_OFFER_NAME_MAX,
  SEAT_OFFER_OUTCOME_MAX,
  SEAT_OFFER_RATIONALE_MAX,
  SEAT_OFFER_ROLE_MAX,
  SEAT_OFFER_UNSET,
  SEAT_OFFER_WORK_CLASS_MAX,
} from "./seat-offer-form";

const ENVELOPE_LEVELS = [0, 1, 2, 3] as const;

/** Posts a seat offer to this Hub org (owners and admins). Closes only after the server accepts it. */
export function PostSeatOfferDialog({
  open,
  onOpenChange,
  wsId,
}: {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  wsId: string;
}) {
  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="max-h-[85%] overflow-y-auto">
        {open ? <PostSeatOfferForm wsId={wsId} onDone={() => onOpenChange(false)} /> : null}
      </DialogContent>
    </Dialog>
  );
}

// Mounted only while open, so reopening starts empty; a failed submit keeps what was typed.
function PostSeatOfferForm({ wsId, onDone }: { wsId: string; onDone: () => void }) {
  const { t } = useT("durable");
  const [name, setName] = useState("");
  const [role, setRole] = useState("");
  const [workClass, setWorkClass] = useState("");
  const [squadId, setSquadId] = useState("");
  const [runtimeId, setRuntimeId] = useState(SEAT_OFFER_UNSET);
  const [outcomeCriteria, setOutcomeCriteria] = useState("");
  const [rationale, setRationale] = useState("");
  const [budgetText, setBudgetText] = useState("");
  const [budgetPeriod, setBudgetPeriod] = useState<SeatOfferBudgetPeriod>("month");
  const [floorText, setFloorText] = useState(SEAT_OFFER_UNSET);
  const [ceilingText, setCeilingText] = useState(SEAT_OFFER_UNSET);
  const [serverError, setServerError] = useState<string | null>(null);

  const squads = useQuery(squadListOptions(wsId));
  const runtimes = useQuery(runtimeListOptions(wsId));
  const create = useCreateSeatOffer(wsId);

  const squadItems = (squads.data ?? []).map((s) => ({ value: s.id, label: s.name }));
  const runtimeItems = [
    { value: SEAT_OFFER_UNSET, label: t(($) => $.seat_offers.runtime_unset) },
    ...(runtimes.data ?? []).map((rt) => ({ value: rt.id, label: runtimeDisplayLabel(rt) })),
  ];
  const periodItems = SEAT_OFFER_BUDGET_PERIODS.map((p) => ({
    value: p,
    label: t(($) => $.seat_offers.budget_period[p]),
  }));
  const levelItems = [
    { value: SEAT_OFFER_UNSET, label: t(($) => $.seat_offers.envelope.level_unset) },
    ...ENVELOPE_LEVELS.map((level) => ({
      value: String(level),
      label: t(($) => $.seat_offers.envelope.level, { level }),
    })),
  ];

  const budget = parseBudgetInput(budgetText, budgetPeriod);
  const envelope = parseEnvelopeInput(floorText, ceilingText);
  const nameValid = name.trim().length > 0 && name.trim().length <= SEAT_OFFER_NAME_MAX;
  const rationaleValid = rationale.trim().length > 0 && rationale.trim().length <= SEAT_OFFER_RATIONALE_MAX;
  const canSubmit =
    nameValid &&
    rationaleValid &&
    squadId !== "" &&
    budget.valid &&
    envelope.valid &&
    !create.isPending;

  const mapError = (err: unknown): string => {
    const code = errorCode(err);
    if (code === "seat_offer_budget_invalid") return t(($) => $.seat_offers.post_dialog.error_budget);
    if (code === "seat_offer_envelope_invalid") return t(($) => $.seat_offers.post_dialog.error_envelope);
    if (code === "seat_offer_invalid") return t(($) => $.seat_offers.post_dialog.error_invalid);
    if (err instanceof ApiError && err.status === 403) return t(($) => $.seat_offers.post_dialog.error_forbidden);
    return t(($) => $.seat_offers.post_dialog.error_failed);
  };

  const handleSubmit = (event: FormEvent) => {
    event.preventDefault();
    if (!canSubmit || !budget.valid || !envelope.valid) return;
    setServerError(null);
    create
      .mutateAsync({
        name: name.trim(),
        role: role.trim(),
        work_class: workClass.trim(),
        squad_id: squadId,
        runtime_id: runtimeId === SEAT_OFFER_UNSET ? "" : runtimeId,
        outcome_criteria: outcomeCriteria.trim(),
        rationale: rationale.trim(),
        proposed_budget: budget.budget,
        proposed_envelope: envelope.envelope,
      })
      .then(
        (offer) => {
          if (offer) {
            toast.success(t(($) => $.seat_offers.post_dialog.success));
            onDone();
          } else {
            const msg = t(($) => $.seat_offers.post_dialog.error_failed);
            setServerError(msg);
            toast.error(msg);
          }
        },
        (err: unknown) => {
          const msg = mapError(err);
          setServerError(msg);
          toast.error(msg);
        },
      );
  };

  return (
    <form onSubmit={handleSubmit} className="flex flex-col gap-4">
      <DialogHeader>
        <DialogTitle>{t(($) => $.seat_offers.post_dialog.title)}</DialogTitle>
      </DialogHeader>

      <div className="grid gap-4 sm:grid-cols-2">
        <div className="flex flex-col gap-1.5 sm:col-span-2">
          <Label htmlFor="seat-offer-name">{t(($) => $.seat_offers.form.name)}</Label>
          <Input
            id="seat-offer-name"
            value={name}
            maxLength={SEAT_OFFER_NAME_MAX}
            disabled={create.isPending}
            onChange={(e) => setName(e.target.value)}
          />
        </div>

        <div className="flex flex-col gap-1.5">
          <Label htmlFor="seat-offer-role">{t(($) => $.seat_offers.form.role)}</Label>
          <Input
            id="seat-offer-role"
            value={role}
            maxLength={SEAT_OFFER_ROLE_MAX}
            disabled={create.isPending}
            onChange={(e) => setRole(e.target.value)}
          />
        </div>

        <div className="flex flex-col gap-1.5">
          <Label htmlFor="seat-offer-work-class">{t(($) => $.seat_offers.form.work_class)}</Label>
          <Input
            id="seat-offer-work-class"
            value={workClass}
            maxLength={SEAT_OFFER_WORK_CLASS_MAX}
            // eslint-disable-next-line no-restricted-syntax -- a work class id example, not copy
            placeholder="area:support"
            disabled={create.isPending}
            onChange={(e) => setWorkClass(e.target.value)}
          />
        </div>

        <div className="flex flex-col gap-1.5">
          <Label>{t(($) => $.seat_offers.form.squad)}</Label>
          <Select
            items={squadItems}
            value={squadId}
            disabled={create.isPending || squadItems.length === 0}
            onValueChange={(next) => {
              if (next) setSquadId(next);
            }}
          >
            <SelectTrigger aria-label={t(($) => $.seat_offers.form.squad)} className="w-full">
              <SelectValue placeholder={t(($) => $.seat_offers.form.squad_placeholder)} />
            </SelectTrigger>
            <SelectContent>
              {squadItems.map((item) => (
                <SelectItem key={item.value} value={item.value}>
                  {item.label}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
        </div>

        <div className="flex flex-col gap-1.5">
          <Label>{t(($) => $.seat_offers.form.runtime)}</Label>
          <Select
            items={runtimeItems}
            value={runtimeId}
            disabled={create.isPending}
            onValueChange={(next) => {
              if (next) setRuntimeId(next);
            }}
          >
            <SelectTrigger aria-label={t(($) => $.seat_offers.form.runtime)} className="w-full">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              {runtimeItems.map((item) => (
                <SelectItem key={item.value} value={item.value}>
                  {item.label}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
        </div>

        <div className="flex flex-col gap-1.5 sm:col-span-2">
          <Label htmlFor="seat-offer-outcome">{t(($) => $.seat_offers.form.outcome_criteria)}</Label>
          <Textarea
            id="seat-offer-outcome"
            value={outcomeCriteria}
            maxLength={SEAT_OFFER_OUTCOME_MAX}
            disabled={create.isPending}
            onChange={(e) => setOutcomeCriteria(e.target.value)}
          />
        </div>

        <div className="flex flex-col gap-1.5 sm:col-span-2">
          <Label htmlFor="seat-offer-rationale">{t(($) => $.seat_offers.form.rationale)}</Label>
          <Textarea
            id="seat-offer-rationale"
            value={rationale}
            maxLength={SEAT_OFFER_RATIONALE_MAX}
            disabled={create.isPending}
            onChange={(e) => setRationale(e.target.value)}
          />
        </div>

        <div className="flex flex-col gap-1.5">
          <Label htmlFor="seat-offer-budget">{t(($) => $.seat_offers.form.budget)}</Label>
          <div className="flex gap-2">
            <Input
              id="seat-offer-budget"
              inputMode="decimal"
              value={budgetText}
              aria-invalid={!budget.valid}
              disabled={create.isPending}
              onChange={(e) => setBudgetText(e.target.value)}
            />
            <Select
              items={periodItems}
              value={budgetPeriod}
              disabled={create.isPending}
              onValueChange={(next) => {
                if (next) setBudgetPeriod(next as SeatOfferBudgetPeriod);
              }}
            >
              <SelectTrigger aria-label={t(($) => $.seat_offers.form.budget_period)} className="w-32 shrink-0">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                {periodItems.map((item) => (
                  <SelectItem key={item.value} value={item.value}>
                    {item.label}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
          </div>
        </div>

        <div className="flex flex-col gap-1.5">
          <Label>{t(($) => $.seat_offers.form.envelope)}</Label>
          <div className="flex gap-2">
            <Select
              items={levelItems}
              value={floorText}
              disabled={create.isPending}
              onValueChange={(next) => {
                if (next) setFloorText(next);
              }}
            >
              <SelectTrigger aria-label={t(($) => $.seat_offers.envelope.floor)} className="w-full">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                {levelItems.map((item) => (
                  <SelectItem key={item.value} value={item.value}>
                    {item.label}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
            <Select
              items={levelItems}
              value={ceilingText}
              disabled={create.isPending}
              onValueChange={(next) => {
                if (next) setCeilingText(next);
              }}
            >
              <SelectTrigger aria-label={t(($) => $.seat_offers.envelope.ceiling)} className="w-full">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                {levelItems.map((item) => (
                  <SelectItem key={item.value} value={item.value}>
                    {item.label}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
          </div>
          {!envelope.valid ? (
            <p role="alert" className="text-caption text-destructive">
              {t(($) => $.seat_offers.post_dialog.envelope_hint)}
            </p>
          ) : null}
        </div>
      </div>

      {serverError ? (
        <p role="alert" className="text-caption text-destructive">
          {serverError}
        </p>
      ) : null}

      <DialogFooter>
        <DialogClose render={<Button variant="outline" type="button" />}>
          {t(($) => $.seat_offers.post_dialog.cancel)}
        </DialogClose>
        <Button type="submit" disabled={!canSubmit} aria-busy={create.isPending}>
          {t(($) => $.seat_offers.post_dialog.submit)}
        </Button>
      </DialogFooter>
    </form>
  );
}
