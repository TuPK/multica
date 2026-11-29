"use client";

import { useState, type FormEvent } from "react";
import { useQuery } from "@tanstack/react-query";
import { toast } from "sonner";
import { ApiError, errorCode } from "@multica/core/api";
import { runtimeDisplayLabel, runtimeListOptions } from "@multica/core/runtimes";
import {
  useApplySeatOffer,
  type SeatOffer,
  type SeatOfferApplyResult,
} from "@multica/core/durable/seat-offers";
import { Button } from "@multica/ui/components/ui/button";
import {
  Dialog,
  DialogClose,
  DialogContent,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@multica/ui/components/ui/dialog";
import { Input } from "@multica/ui/components/ui/input";
import { Label } from "@multica/ui/components/ui/label";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@multica/ui/components/ui/select";
import { Textarea } from "@multica/ui/components/ui/textarea";
import { useT } from "../i18n";
import { AttestationBadge, AttestationStatusBadge } from "../durable/open/attestation-badge";
import { parseAttestationInput, SEAT_OFFER_UNSET } from "./seat-offer-form";

/**
 * Applies to an open seat offer (durable spec 13.3). The candidate's attestation is optional; the
 * server verifies it and reports the result, and the application files a hire proposal for a person to decide.
 */
export function ApplySeatOfferDialog({
  offer,
  wsId,
  onOpenChange,
}: {
  offer: SeatOffer;
  wsId: string;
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

  // An offer that names no runtime leaves the choice to the applicant.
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
    !apply.isPending;

  const mapError = (err: unknown): string => {
    const code = errorCode(err);
    if (code === "attestation_malformed") return t(($) => $.seat_offers.apply.error_attestation);
    if (code === "seat_offer_invalid") return t(($) => $.seat_offers.apply.error_invalid);
    if (err instanceof ApiError && err.status === 404) return t(($) => $.seat_offers.apply.error_unavailable);
    return t(($) => $.seat_offers.apply.error_failed);
  };

  const handleSubmit = (event: FormEvent) => {
    event.preventDefault();
    if (!canSubmit || !attestation.valid) return;
    setServerError(null);
    apply
      .mutateAsync({
        offerId: offer.id,
        body: {
          template_ref: templateRef.trim(),
          runtime_id: needsRuntime && runtimeId !== SEAT_OFFER_UNSET ? runtimeId : "",
          ...(attestation.document ? { attestation: attestation.document } : {}),
        },
      })
      .then(
        (applied) => {
          if (applied) {
            setResult(applied);
            toast.success(t(($) => $.seat_offers.apply.success));
          } else {
            // The server may have filed the proposal even though its reply did not read back.
            const msg = t(($) => $.seat_offers.apply.error_unreadable);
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

  if (result) {
    return (
      <Dialog open onOpenChange={onOpenChange}>
        <DialogContent>
          <DialogHeader>
            <DialogTitle>{t(($) => $.seat_offers.apply.result_title)}</DialogTitle>
          </DialogHeader>
          <p className="text-caption text-muted-foreground">{t(($) => $.seat_offers.apply.result_pending)}</p>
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
            <DialogTitle>{t(($) => $.seat_offers.apply.title, { name: offer.name })}</DialogTitle>
          </DialogHeader>

          <div className="flex flex-col gap-1.5">
            <Label htmlFor="seat-offer-template">{t(($) => $.seat_offers.apply.template_ref)}</Label>
            <Input
              id="seat-offer-template"
              value={templateRef}
              placeholder={t(($) => $.seat_offers.apply.template_ref_placeholder)}
              disabled={apply.isPending}
              onChange={(e) => setTemplateRef(e.target.value)}
            />
          </div>

          {needsRuntime ? (
            <div className="flex flex-col gap-1.5">
              <Label>{t(($) => $.seat_offers.apply.runtime)}</Label>
              <Select
                items={runtimeItems}
                value={runtimeId}
                disabled={apply.isPending}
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
              disabled={apply.isPending}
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
            <Button type="submit" disabled={!canSubmit} aria-busy={apply.isPending}>
              {t(($) => $.seat_offers.apply.submit)}
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  );
}
