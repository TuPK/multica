import { useId, useState } from "react";
import { Banner } from "@astryxdesign/core/Banner";
import { Button } from "@astryxdesign/core/Button";
import { Switch } from "@astryxdesign/core/Switch";
import { Text } from "@astryxdesign/core/Text";
import { TextArea } from "@astryxdesign/core/TextArea";
import { TextInput } from "@astryxdesign/core/TextInput";
import { currencyExponent, formatMinorAmount, parseMinorAmount } from "../money";
import { t } from "../i18n";
import type { Refund, CompleteRefundResult } from "../api/schemas";

/** Forms shared by the order refund panel and the notice refund dialog. */

export interface RecordRefundValues {
  amount: number;
  reason: string;
  externalRef: string;
}

interface RecordRefundFormProps {
  currency: string;
  /** The most the refund may be, in minor units: what is left of the order or of the transfer. */
  max: number;
  /** Ask for the bank transfer reference together with the amount and reason. */
  requireExternalRef?: boolean;
  submitLabel: string;
  isPending: boolean;
  error: string | null;
  onSubmit: (values: RecordRefundValues) => void;
  onBack: () => void;
}

/** Amount (never above `max`) and a required reason, optionally with the transfer reference. */
export function RecordRefundForm({
  currency,
  max,
  requireExternalRef = false,
  submitLabel,
  isPending,
  error,
  onSubmit,
  onBack,
}: RecordRefundFormProps) {
  const amountId = useId();
  const refId = useId();
  const [amountText, setAmountText] = useState("");
  const [reason, setReason] = useState("");
  const [externalRef, setExternalRef] = useState("");

  const amount = parseMinorAmount(amountText, currency);
  let amountError: string | null = null;
  if (amountText.trim() !== "") {
    if (amount === null) {
      amountError =
        currencyExponent(currency) === 0
          ? t("Enter a whole number above zero.")
          : t("Enter an amount above zero with at most {0} decimal places.", currencyExponent(currency));
    } else if (amount > max) {
      amountError = t("The amount is more than the {0} that can still be refunded.", formatMinorAmount(max, currency));
    }
  }
  const refMissing = requireExternalRef && externalRef.trim() === "";
  const canSubmit = amount !== null && amount <= max && reason.trim() !== "" && !refMissing && !isPending;

  return (
    <form
      className="flex flex-col gap-4"
      onSubmit={(event) => {
        event.preventDefault();
        if (!canSubmit || amount === null) return;
        onSubmit({ amount, reason: reason.trim(), externalRef: externalRef.trim() });
      }}
    >
      <TextInput
        id={amountId}
        label={t("Refund amount ({0})", currency.toUpperCase())}
        description={t("At most {0}", formatMinorAmount(max, currency))}
        inputMode={currencyExponent(currency) === 0 ? "numeric" : "decimal"}
        isRequired
        width="100%"
        value={amountText}
        onChange={(value) => setAmountText(value)}
        status={amountError ? { type: "error", message: amountError } : undefined}
        isDisabled={isPending}
      />
      <TextArea
        label={t("Reason")}
        isRequired
        rows={3}
        width="100%"
        value={reason}
        onChange={(value) => setReason(value)}
        isDisabled={isPending}
      />
      {requireExternalRef && (
        <TextInput
          id={refId}
          label={t("Bank transfer reference")}
          isRequired
          width="100%"
          value={externalRef}
          onChange={(value) => setExternalRef(value)}
          isDisabled={isPending}
        />
      )}
      {error && <Banner role="alert" status="error" title={error} />}
      <div className="flex justify-end gap-2">
        <Button type="button" label={t("Back")} variant="secondary" isDisabled={isPending} onClick={onBack} />
        <Button
          type="submit"
          label={submitLabel}
          variant="primary"
          isDisabled={!canSubmit}
          isLoading={isPending}
          aria-busy={isPending}
        />
      </div>
    </form>
  );
}

export interface CompleteRefundValues {
  externalRef: string;
  /** Set only for the refund that makes an order fully refunded. */
  revokeEntitlement?: boolean;
  revokeReason?: string;
}

interface CompleteRefundFormProps {
  refund: Refund;
  /**
   * Whether completing this refund makes the order fully refunded: the only case in which
   * the plan can change. Null for a notice refund, which never touches an order.
   */
  makesOrderFullyRefunded: boolean | null;
  isPending: boolean;
  error: string | null;
  onSubmit: (values: CompleteRefundValues) => void;
  onBack: () => void;
  /** Label of the button that leaves the form. Defaults to "Back". */
  backLabel?: string;
}

/** The transfer reference (required) and, for a full order refund, whether the plan is revoked. */
export function CompleteRefundForm({
  refund,
  makesOrderFullyRefunded,
  isPending,
  error,
  onSubmit,
  onBack,
  backLabel,
}: CompleteRefundFormProps) {
  const refId = useId();
  const [externalRef, setExternalRef] = useState(refund.external_ref);
  const [revoke, setRevoke] = useState(true);
  const [keepReason, setKeepReason] = useState("");

  const showRevoke = makesOrderFullyRefunded === true;
  const needsKeepReason = showRevoke && !revoke;
  const canSubmit =
    externalRef.trim() !== "" && (!needsKeepReason || keepReason.trim() !== "") && !isPending;

  return (
    <form
      className="flex flex-col gap-4"
      onSubmit={(event) => {
        event.preventDefault();
        if (!canSubmit) return;
        onSubmit({
          externalRef: externalRef.trim(),
          ...(showRevoke
            ? { revokeEntitlement: revoke, revokeReason: revoke ? undefined : keepReason.trim() }
            : {}),
        });
      }}
    >
      <Text type="body" as="p">
        {t("Amount")}: {formatMinorAmount(refund.amount, refund.currency)}
      </Text>
      <TextInput
        id={refId}
        label={t("Bank transfer reference")}
        isRequired
        width="100%"
        value={externalRef}
        onChange={(value) => setExternalRef(value)}
        isDisabled={isPending}
      />
      {makesOrderFullyRefunded === true && (
        <div className="flex flex-col gap-2">
          <Switch
            label={t("Revoke the plan")}
            labelPosition="start"
            labelSpacing="spread"
            width="100%"
            value={revoke}
            onChange={(checked) => setRevoke(checked)}
            isDisabled={isPending}
          />
          <Text type="supporting" as="p" data-testid="revoke-consequence">
            {revoke
              ? t("The plan goes back to free right away if this is the order of the current period.")
              : t("The plan stays as it is.")}
          </Text>
          {needsKeepReason && (
            <TextArea
              label={t("Reason to keep the plan")}
              isRequired
              rows={2}
              width="100%"
              value={keepReason}
              onChange={(value) => setKeepReason(value)}
              isDisabled={isPending}
            />
          )}
        </div>
      )}
      {makesOrderFullyRefunded === false && (
        <Text type="supporting" as="p" data-testid="revoke-consequence">
          {t("The order is not fully refunded yet, so the plan stays as it is.")}
        </Text>
      )}
      {error && <Banner role="alert" status="error" title={error} />}
      <div className="flex justify-end gap-2">
        <Button type="button" label={backLabel ?? t("Back")} variant="secondary" isDisabled={isPending} onClick={onBack} />
        <Button
          type="submit"
          label={t("Complete refund")}
          variant="primary"
          isDisabled={!canSubmit}
          isLoading={isPending}
          aria-busy={isPending}
        />
      </div>
    </form>
  );
}

const SKIPPED_MESSAGES: Record<string, string> = {
  revoke_requires_current_period: "The plan stays as it is: this is not the order of the current period.",
  revoke_disabled_by_staff: "The plan stays as it is, as you chose.",
  no_subscription: "The plan stays as it is: the workspace has no subscription.",
  subscription_changed: "The plan stays as it is: the subscription changed while the refund was completed.",
};

/** The banner that says what completing a refund did, from the response of the server. */
export function CompleteRefundOutcome({ result }: { result: CompleteRefundResult }) {
  const lines: string[] = [];
  if (result.order_refunded) lines.push(t("The order is now fully refunded."));
  if (result.entitlement_revoked) lines.push(t("The workspace went back to the free plan."));
  const skipped = result.revocation_skipped;
  if (skipped) lines.push(t(SKIPPED_MESSAGES[skipped] ?? "The plan was not revoked."));
  return (
    <Banner
      role="status"
      status={skipped ? "warning" : "success"}
      title={t("The refund is completed.")}
      description={lines.length > 0 ? lines.join(" ") : undefined}
    />
  );
}
