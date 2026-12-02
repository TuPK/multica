import { useState } from "react";
import { Banner } from "@astryxdesign/core/Banner";
import { Button } from "@astryxdesign/core/Button";
import { Dialog, DialogHeader } from "@astryxdesign/core/Dialog";
import {
  Table,
  TableBody,
  TableCell,
  TableHeader,
  TableHeaderCell,
  TableRow,
} from "@astryxdesign/core/Table";
import { Text } from "@astryxdesign/core/Text";
import { getRefundErrorMessage } from "../api/client";
import {
  useCancelRefund,
  useCompleteRefund,
  useOrderRefunds,
  useRecordOrderRefund,
} from "../api/hooks";
import type { CompleteRefundResult, Order, Refund } from "../api/schemas";
import { ErrorState } from "../components/ErrorState";
import { LoadingState } from "../components/LoadingState";
import { MetadataList, MetadataListItem } from "../components/MetadataList";
import { RowActions } from "../components/RowActions";
import { StatusBadge } from "../components/StatusBadge";
import { formatMinorAmount } from "../money";
import { t } from "../i18n";
import { CompleteRefundForm, CompleteRefundOutcome, RecordRefundForm } from "./RefundForms";

/** Roles that hold payment_refund.manage; admin and support cannot even read refunds. */
export function canManageRefunds(role: string | undefined): boolean {
  return role === "system_admin" || role === "billing";
}

type Mode = { kind: "list" } | { kind: "record" } | { kind: "complete"; refund: Refund } | { kind: "cancel"; refund: Refund };

interface OrderRefundsDialogProps {
  /** The order whose refunds are shown; null keeps the dialog closed. */
  order: Order | null;
  /** The role of the signed-in staff member. Without payment_refund.manage nothing renders. */
  role: string | undefined;
  onClose: () => void;
}

function formatTime(value: string | null): string {
  return value ? new Date(value).toLocaleString() : "-";
}

/** Refund records of one paid order: list, record, complete with the transfer reference, cancel. */
export function OrderRefundsDialog({ order, role, onClose }: OrderRefundsDialogProps) {
  if (order === null || !canManageRefunds(role)) return null;
  return <OrderRefundsPanel key={order.id} order={order} onClose={onClose} />;
}

function OrderRefundsPanel({ order, onClose }: { order: Order; onClose: () => void }) {
  const refundsQuery = useOrderRefunds(order.id);
  const recordRefund = useRecordOrderRefund();
  const completeRefund = useCompleteRefund();
  const cancelRefund = useCancelRefund();

  const [mode, setMode] = useState<Mode>({ kind: "list" });
  const [error, setError] = useState<string | null>(null);
  const [outcome, setOutcome] = useState<CompleteRefundResult | null>(null);

  const refunds = refundsQuery.data ?? [];
  const total = order.amount + order.vat_amount;
  const live = refunds.filter((r) => r.status !== "canceled").reduce((sum, r) => sum + r.amount, 0);
  const completed = refunds.filter((r) => r.status === "completed").reduce((sum, r) => sum + r.amount, 0);
  const remaining = Math.max(total - live, 0);
  // Only a paid order takes a new refund; a refunded order is already fully refunded.
  const canRecord = order.status === "paid" && remaining > 0;

  const backToList = () => {
    setError(null);
    setMode({ kind: "list" });
  };

  const handleRecord = async (values: { amount: number; reason: string }) => {
    setError(null);
    try {
      await recordRefund.mutateAsync({ orderId: order.id, amount: values.amount, reason: values.reason });
      setOutcome(null);
      setMode({ kind: "list" });
    } catch (err: unknown) {
      setError(getRefundErrorMessage(err, t("Failed to record the refund")));
    }
  };

  const handleComplete = async (
    refund: Refund,
    values: { externalRef: string; revokeEntitlement?: boolean; revokeReason?: string },
  ) => {
    setError(null);
    try {
      const result = await completeRefund.mutateAsync({ refundId: refund.id, ...values });
      setOutcome(result);
      setMode({ kind: "list" });
    } catch (err: unknown) {
      setError(getRefundErrorMessage(err, t("Failed to complete the refund")));
    }
  };

  const handleCancel = async (refund: Refund) => {
    setError(null);
    try {
      await cancelRefund.mutateAsync({ refundId: refund.id });
      setOutcome(null);
      setMode({ kind: "list" });
    } catch (err: unknown) {
      setError(getRefundErrorMessage(err, t("Failed to cancel the refund")));
    }
  };

  const busy = recordRefund.isPending || completeRefund.isPending || cancelRefund.isPending;

  return (
    <Dialog
      isOpen
      onOpenChange={(open) => {
        if (!open && !busy) onClose();
      }}
      purpose="form"
      width={720}
    >
      <DialogHeader title={t("Refunds")} subtitle={order.transfer_code} />

      {mode.kind === "list" && (
        <div className="flex flex-col gap-4">
          <MetadataList columns={3}>
            <MetadataListItem label={t("Order total")} tabular>
              {formatMinorAmount(total, order.currency)}
            </MetadataListItem>
            <MetadataListItem label={t("Recorded refunds")} tabular>
              {formatMinorAmount(live, order.currency)}
            </MetadataListItem>
            <MetadataListItem label={t("Left to refund")} tabular>
              {formatMinorAmount(remaining, order.currency)}
            </MetadataListItem>
          </MetadataList>

          {outcome && <CompleteRefundOutcome result={outcome} />}
          {error && <Banner role="alert" status="error" title={error} />}

          {refundsQuery.isLoading && <LoadingState message={t("Loading refunds...")} />}
          {refundsQuery.isError && (
            <ErrorState
              title={t("Failed to load refunds")}
              message={getRefundErrorMessage(refundsQuery.error, t("An error occurred while loading refunds."))}
              onRetry={refundsQuery.refetch}
            />
          )}
          {!refundsQuery.isLoading && !refundsQuery.isError && refunds.length === 0 && (
            <Text type="supporting" as="p">
              {t("No refunds recorded for this order.")}
            </Text>
          )}
          {!refundsQuery.isLoading && !refundsQuery.isError && refunds.length > 0 && (
            <Table density="compact" dividers="rows">
              <TableHeader>
                <TableRow isHeaderRow>
                  <TableHeaderCell>{t("Amount")}</TableHeaderCell>
                  <TableHeaderCell>{t("Status")}</TableHeaderCell>
                  <TableHeaderCell>{t("Bank transfer reference")}</TableHeaderCell>
                  <TableHeaderCell>{t("Time")}</TableHeaderCell>
                  <TableHeaderCell className="text-right">{t("Actions")}</TableHeaderCell>
                </TableRow>
              </TableHeader>
              <TableBody>
                {refunds.map((refund) => (
                  <TableRow key={refund.id}>
                    <TableCell>
                      <Text type="body" weight="medium" hasTabularNumbers>
                        {formatMinorAmount(refund.amount, refund.currency)}
                      </Text>
                      <div className="max-w-56 truncate" title={refund.reason}>
                        <Text type="supporting">{refund.reason}</Text>
                      </div>
                    </TableCell>
                    <TableCell>
                      <StatusBadge status={refund.status} />
                    </TableCell>
                    <TableCell>
                      <Text type="code">{refund.external_ref || "-"}</Text>
                    </TableCell>
                    <TableCell>
                      <Text type="supporting" hasTabularNumbers className="whitespace-nowrap">
                        {formatTime(refund.completed_at ?? refund.canceled_at ?? refund.recorded_at)}
                      </Text>
                    </TableCell>
                    <TableCell className="text-right">
                      {refund.status === "recorded" && (
                        <RowActions
                          label={t("refund {0}", formatMinorAmount(refund.amount, refund.currency))}
                          actions={[
                            {
                              label: t("Complete"),
                              primary: true,
                              onSelect: () => {
                                setError(null);
                                setMode({ kind: "complete", refund });
                              },
                            },
                            {
                              label: t("Cancel record"),
                              destructive: true,
                              onSelect: () => {
                                setError(null);
                                setMode({ kind: "cancel", refund });
                              },
                            },
                          ]}
                        />
                      )}
                    </TableCell>
                  </TableRow>
                ))}
              </TableBody>
            </Table>
          )}

          <div className="flex justify-end gap-2">
            <Button type="button" label={t("Close")} variant="secondary" onClick={onClose} />
            {canRecord && (
              <Button
                type="button"
                label={t("Record a refund")}
                variant="primary"
                onClick={() => {
                  setError(null);
                  setMode({ kind: "record" });
                }}
              />
            )}
          </div>
        </div>
      )}

      {mode.kind === "record" && (
        <div className="flex flex-col gap-4">
          <Text type="supporting" as="p">
            {t("The system does not send money. Send the refund through the bank, then complete the record with its reference.")}
          </Text>
          <RecordRefundForm
            currency={order.currency}
            max={remaining}
            submitLabel={t("Record")}
            isPending={recordRefund.isPending}
            error={error}
            onSubmit={handleRecord}
            onBack={backToList}
          />
        </div>
      )}

      {mode.kind === "complete" && (
        <CompleteRefundForm
          refund={mode.refund}
          makesOrderFullyRefunded={completed + mode.refund.amount >= total}
          isPending={completeRefund.isPending}
          error={error}
          onSubmit={(values) => handleComplete(mode.refund, values)}
          onBack={backToList}
        />
      )}

      {mode.kind === "cancel" && (
        <div className="flex flex-col gap-4">
          <Text type="body" as="p">
            {t("Cancel the record of {0}? The amount can be refunded again.", formatMinorAmount(mode.refund.amount, mode.refund.currency))}
          </Text>
          {error && <Banner role="alert" status="error" title={error} />}
          <div className="flex justify-end gap-2">
            <Button type="button" label={t("Back")} variant="secondary" isDisabled={cancelRefund.isPending} onClick={backToList} />
            <Button
              type="button"
              label={t("Cancel record")}
              variant="destructive"
              isLoading={cancelRefund.isPending}
              isDisabled={cancelRefund.isPending}
              onClick={() => handleCancel(mode.refund)}
            />
          </div>
        </div>
      )}
    </Dialog>
  );
}
