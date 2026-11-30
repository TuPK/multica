"use client";

import { useState, type FormEvent } from "react";
import { useQuery } from "@tanstack/react-query";
import { toast } from "sonner";
import { ApiError, errorCode } from "@delegora/core/api";
import { runtimeDisplayLabel, runtimeListOptions } from "@delegora/core/runtimes";
import {
  useApplySeatOffer,
  useHireSeatOffer,
  type SeatOffer,
  type SeatOfferApplyResult,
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
import { AttestationBadge, AttestationStatusBadge } from "../durable/open/attestation-badge";
import { parseAttestationInput, SEAT_OFFER_UNSET } from "./seat-offer-form";

/**
 * Files a hire proposal for a seat offer (durable spec 13.3). "apply" is a candidate's own
 * application (any member or agent); "hire" is the owner's or admin's choice of that candidate.
 * Both send the same body, carry the candidate's optional attestation, and show the server's
 * verification result. A person still decides on the proposal.
 */
export function ApplySeatOfferDialog({
  offer,
  wsId,
  mode = "apply",
  onOpenChange,
}: {
  offer: SeatOffer;
  wsId: string;
  mode?: "apply" | "hire";
  onOpenChange: (open: boolean) => void;
}) {
  const { t } = useT("durable");
  const [templateRef, setTemplateRef] = useState("");
  const [runtimeId, setRuntimeId] = useState(SEAT_OFFER_UNSET);
  const [attestationText, setAttestationText] = useState("");
  const [serverError, setServerError] = useState<string | null>(null);
  const [result, setResult] = useState<SeatOfferApplyResult | null>(null);

  const runtimes = useQuery(runtimeListOptions(wsId));
  const apply = useApplySeatOffer();
  const hire = useHireSeatOffer();
  const submitter = mode === "hire" ? hire : apply;
  const hiring = mode === "hire";

  // Copy differs only where the owner's hire is worded differently from an application.
  const copy = {
    title: hiring
      ? t(($) => $.seat_offers.hire.title, { name: offer.name })
      : t(($) => $.seat_offers.apply.title, { name: offer.name }),
    submit: hiring ? t(($) => $.seat_offers.hire.submit) : t(($) => $.seat_offers.apply.submit),
    success: hiring ? t(($) => $.seat_offers.hire.success) : t(($) => $.seat_offers.apply.success),
    resultTitle: hiring ? t(($) => $.seat_offers.hire.result_title) : t(($) => $.seat_offers.apply.result_title),
    resultPending: hiring
      ? t(($) => $.seat_offers.hire.result_pending)
      : t(($) => $.seat_offers.apply.result_pending),
    unreadable: hiring
      ? t(($) => $.seat_offers.hire.error_unreadable)
      : t(($) => $.seat_offers.apply.error_unreadable),
    failed: hiring ? t(($) => $.seat_offers.hire.error_failed) : t(($) => $.seat_offers.apply.error_failed),
  };

  // An offer that names no runtime leaves the choice to the applicant (or the hirer).
  const needsRuntime = !offer.runtime_id;
  const runtimeItems = [
    { value: SEAT_OFFER_UNSET, label: t(($) => $.seat_offers.apply.runtime_placeholder) },
    ...(runtimes.data ?? []).map((rt) => ({ value: rt.id, label: runtimeDisplayLabel(rt) })),
  ];

  const attestation = parseAttestationInput(attestationText);
  const canSubmit =
    templateRef.trim() !== "" &&
    (!needsRuntime || runtimeId !== SEAT_OFFER_UNSET) &&
    attestation.valid &&
    !submitter.isPending;

  const mapError = (err: unknown): string => {
    const code = errorCode(err);
    if (code === "attestation_malformed") return t(($) => $.seat_offers.apply.error_attestation);
    if (code === "seat_offer_invalid") return t(($) => $.seat_offers.apply.error_invalid);
    if (err instanceof ApiError && err.status === 403 && hiring) {
      return t(($) => $.seat_offers.hire.error_forbidden);
    }
    if (err instanceof ApiError && err.status === 404) return t(($) => $.seat_offers.apply.error_unavailable);
    return copy.failed;
  };

  const handleSubmit = (event: FormEvent) => {
    event.preventDefault();
    if (!canSubmit || !attestation.valid) return;
    setServerError(null);
    submitter
      .mutateAsync({
        offerId: offer.id,
        body: {
          template_ref: templateRef.trim(),
          runtime_id: needsRuntime && runtimeId !== SEAT_OFFER_UNSET ? runtimeId : "",
          ...(attestation.document ? { attestation: attestation.document } : {}),
        },
      })
      .then(
        (filed) => {
          if (filed) {
            setResult(filed);
            toast.success(copy.success);
          } else {
            // The server may have filed the proposal even though its reply did not read back.
            setServerError(copy.unreadable);
            toast.error(copy.unreadable);
          }
        },
        (err: unknown) => {
          const msg = mapError(err);
          setServerError(msg);
          toast.error(msg);
        },
      );
  };

  if (result) {
    return (
      <Dialog open onOpenChange={onOpenChange}>
        <DialogContent>
          <DialogHeader>
            <DialogTitle>{copy.resultTitle}</DialogTitle>
          </DialogHeader>
          <p className="text-caption text-muted-foreground">{copy.resultPending}</p>
          <div>
            <AttestationStatusBadge status={result.attestation_verified ? "verified" : "unverified"} />
          </div>
          <DialogFooter>
            <Button type="button" onClick={() => onOpenChange(false)}>
              {t(($) => $.seat_offers.apply.done)}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
    );
  }

  return (
    <Dialog open onOpenChange={onOpenChange}>
      <DialogContent className="max-h-[85%] overflow-y-auto">
        <form onSubmit={handleSubmit} className="flex flex-col gap-4">
          <DialogHeader>
            <DialogTitle>{copy.title}</DialogTitle>
          </DialogHeader>

          <div className="flex flex-col gap-1.5">
            <Label htmlFor="seat-offer-template">{t(($) => $.seat_offers.apply.template_ref)}</Label>
            <Input
              id="seat-offer-template"
              value={templateRef}
              placeholder={t(($) => $.seat_offers.apply.template_ref_placeholder)}
              disabled={submitter.isPending}
              onChange={(e) => setTemplateRef(e.target.value)}
            />
          </div>

          {needsRuntime ? (
            <div className="flex flex-col gap-1.5">
              <Label>{t(($) => $.seat_offers.apply.runtime)}</Label>
              <Select
                items={runtimeItems}
                value={runtimeId}
                disabled={submitter.isPending}
                onValueChange={(next) => {
                  if (next) setRuntimeId(next);
                }}
              >
                <SelectTrigger aria-label={t(($) => $.seat_offers.apply.runtime)} className="w-full">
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
              <p className="text-caption text-muted-foreground">{t(($) => $.seat_offers.apply.runtime_required)}</p>
            </div>
          ) : null}

          <div className="flex flex-col gap-1.5">
            <Label htmlFor="seat-offer-attestation">{t(($) => $.seat_offers.apply.attestation)}</Label>
            <Textarea
              id="seat-offer-attestation"
              className="font-mono text-caption"
              value={attestationText}
              aria-invalid={!attestation.valid}
              aria-describedby="seat-offer-attestation-hint"
              disabled={submitter.isPending}
              onChange={(e) => setAttestationText(e.target.value)}
            />
            <p
              id="seat-offer-attestation-hint"
              className={attestation.valid ? "text-caption text-muted-foreground" : "text-caption text-destructive"}
            >
              {attestation.valid
                ? t(($) => $.seat_offers.apply.attestation_hint)
                : t(($) => $.seat_offers.apply.attestation_invalid)}
            </p>
            {attestation.valid && attestation.document ? (
              <div>
                <AttestationBadge document={attestation.document} wsId={wsId} />
              </div>
            ) : null}
          </div>

          {serverError ? (
            <p role="alert" className="text-caption text-destructive">
              {serverError}
            </p>
          ) : null}

          <DialogFooter>
            <DialogClose render={<Button variant="outline" type="button" />}>
              {t(($) => $.seat_offers.apply.cancel)}
            </DialogClose>
            <Button type="submit" disabled={!canSubmit} aria-busy={submitter.isPending}>
              {copy.submit}
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  );
}
