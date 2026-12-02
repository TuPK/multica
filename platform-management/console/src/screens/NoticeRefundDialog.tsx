import { useState } from "react";
import { Dialog, DialogHeader } from "@astryxdesign/core/Dialog";
import { Text } from "@astryxdesign/core/Text";
import { getRefundErrorMessage } from "../api/client";
import { useCancelRefund, useCompleteRefund, useRecordNoticeRefund } from "../api/hooks";
import type { NoticeDetail, Refund } from "../api/schemas";
import { formatMinorAmount } from "../money";
import { t } from "../i18n";
import { CompleteRefundForm, RecordRefundForm, type RecordRefundValues } from "./RefundForms";

/**
 * Review reasons for which a transfer can be refunded: no paid order owns the money. The
 * server refuses every other reason with notice_not_refundable.
 */
export const REFUNDABLE_NOTICE_REASONS = ["late_payment", "duplicate_payment", "unknown_code"] as const;

export function isRefundableNotice(notice: Pick<NoticeDetail, "state" | "review_reason">): boolean {
  return (
    notice.state === "needs_review" &&
    (REFUNDABLE_NOTICE_REASONS as readonly string[]).includes(notice.review_reason)
  );
}

interface NoticeRefundDialogProps {
  notice: NoticeDetail;
  onClose: () => void;
  /** Called once the refund is recorded and completed. */
  onDone: (refund: Refund) => void;
}

/**
 * Refund of a transfer no order owns. The refund is recorded and completed in one step,
 * because the notice has no refund list to come back to: a record left behind could not
 * be completed or canceled later. When the record is made but completing it fails, the
 * dialog stays on the completion form, and leaving it cancels the record.
 */
export function NoticeRefundDialog({ notice, onClose, onDone }: NoticeRefundDialogProps) {
  const recordRefund = useRecordNoticeRefund();
  const completeRefund = useCompleteRefund();
  const cancelRefund = useCancelRefund();

  const [recorded, setRecorded] = useState<Refund | null>(null);
  const [error, setError] = useState<string | null>(null);

  const busy = recordRefund.isPending || completeRefund.isPending || cancelRefund.isPending;

  const complete = async (refund: Refund, externalRef: string) => {
    try {
      const result = await completeRefund.mutateAsync({ refundId: refund.id, externalRef });
      onDone(result.refund);
    } catch (err: unknown) {
      setRecorded(refund);
      setError(getRefundErrorMessage(err, t("Failed to complete the refund")));
    }
  };

  const handleRecord = async (values: RecordRefundValues) => {
    setError(null);
    let refund: Refund;
    try {
      refund = await recordRefund.mutateAsync({
        noticeId: notice.id,
        amount: values.amount,
        reason: values.reason,
        externalRef: values.externalRef,
      });
    } catch (err: unknown) {
      setError(getRefundErrorMessage(err, t("Failed to record the refund")));
      return;
    }
    await complete(refund, values.externalRef);
  };

  const handleCancelRecord = async () => {
    if (!recorded) return;
    setError(null);
    try {
      await cancelRefund.mutateAsync({ refundId: recorded.id });
      onClose();
    } catch (err: unknown) {
      setError(getRefundErrorMessage(err, t("Failed to cancel the refund")));
    }
  };

  return (
    <Dialog
      isOpen
      onOpenChange={(open) => {
        // Closing with a record left behind would strand it: only the buttons leave that step.
        if (!open && !busy && !recorded) onClose();
      }}
      purpose="form"
      width={560}
    >
      <DialogHeader title={t("Refund notice")} subtitle={notice.transfer_code || undefined} />
      {recorded === null ? (
        <div className="flex flex-col gap-4">
          <Text type="supporting" as="p">
            {t("The system does not send money. Send the refund through the bank first, then enter its reference here.")}
          </Text>
          <RecordRefundForm
            currency={notice.currency}
            max={notice.amount}
            requireExternalRef
            submitLabel={t("Complete refund")}
            isPending={recordRefund.isPending || completeRefund.isPending}
            error={error}
            onSubmit={handleRecord}
            onBack={onClose}
          />
        </div>
      ) : (
        <div className="flex flex-col gap-4">
          <Text type="body" as="p">
            {t("The refund of {0} is recorded but not completed.", formatMinorAmount(recorded.amount, recorded.currency))}
          </Text>
          <CompleteRefundForm
            refund={recorded}
            makesOrderFullyRefunded={null}
            isPending={completeRefund.isPending || cancelRefund.isPending}
            error={error}
            onSubmit={(values) => {
              setError(null);
              void complete(recorded, values.externalRef);
            }}
            onBack={() => void handleCancelRecord()}
            backLabel={t("Cancel record")}
          />
        </div>
      )}
    </Dialog>
  );
}
