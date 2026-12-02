import { useEffect, useState } from "react";
import { Banner } from "@astryxdesign/core/Banner";
import { Button } from "@astryxdesign/core/Button";
import { Card } from "@astryxdesign/core/Card";
import { Dialog, DialogHeader } from "@astryxdesign/core/Dialog";
import { NumberInput } from "@astryxdesign/core/NumberInput";
import { TextInput } from "@astryxdesign/core/TextInput";
import {
  Table,
  TableBody,
  TableCell,
  TableHeader,
  TableHeaderCell,
  TableRow,
} from "@astryxdesign/core/Table";
import { Text } from "@astryxdesign/core/Text";
import { Coins } from "@delegora/ui/icons";
import { EmptyState } from "../components/EmptyState";
import { ErrorState } from "../components/ErrorState";
import { LoadingState } from "../components/LoadingState";
import { PageHeader } from "../components/PageHeader";
import { StatusBadge } from "../components/StatusBadge";
import {
  useCloseManagedAgentPeriod,
  useManagedAgentMargin,
  useSetManagedAgentInfra,
} from "../api/hooks";
import type { ManagedAgentMarginRow } from "../api/schemas";
import { formatMinorAmount } from "../money";
import { t } from "../i18n";
import { DATA_TABLE_CARD_CLASS } from "../components/tableLayout";
import { errorStatus, getManagedAgentErrorMessage } from "./ManagedAgentDialogs";

const PERIOD_PATTERN = /^\d{4}-(0[1-9]|1[0-2])$/;

/** The UTC month the report opens on, as `YYYY-MM`. */
function currentUtcPeriod(): string {
  return new Date().toISOString().slice(0, 7);
}

/** An infra cost is a whole number of 0 or more. A missing value is an error because the save needs one. */
function infraError(value: number | null): string | null {
  if (value === null) return t("Enter the infra cost.");
  return Number.isInteger(value) && value >= 0 ? null : t("Enter a whole number of 0 or more.");
}

function formatVnd(value: number): string {
  return formatMinorAmount(value, "vnd");
}

/** The margin is a ratio of profit to revenue, shown as a percentage with one decimal. */
function formatMargin(ratio: number): string {
  return `${(ratio * 100).toLocaleString(undefined, { minimumFractionDigits: 1, maximumFractionDigits: 1 })}%`;
}

function DashOr({ value, format }: { value: number | null; format: (value: number) => string }) {
  return (
    <Text type="supporting" hasTabularNumbers className="whitespace-nowrap">
      {value === null ? "-" : format(value)}
    </Text>
  );
}

interface InfraCellProps {
  row: ManagedAgentMarginRow;
  period: string;
  onError: (message: string) => void;
}

/**
 * The infra cost of one row. An open row takes an input and a save action; a
 * closed row shows the saved value. The draft starts from the saved value, and the
 * parent keys this cell by the saved value so a refetch replaces the draft.
 */
function InfraCell({ row, period, onError }: InfraCellProps) {
  const setInfra = useSetManagedAgentInfra();
  const [draft, setDraft] = useState<number | null>(row.infra_cost_vnd);
  const [showError, setShowError] = useState(false);
  const label = row.workspace_name || row.workspace_id;

  if (row.status === "closed") {
    return row.infra_cost_vnd === null ? (
      <Text type="supporting" className="whitespace-nowrap">{t("Not entered")}</Text>
    ) : (
      <Text type="supporting" hasTabularNumbers className="whitespace-nowrap">
        {formatVnd(row.infra_cost_vnd)}
      </Text>
    );
  }

  const save = async () => {
    if (setInfra.isPending) return;
    setShowError(true);
    if (infraError(draft) !== null || draft === null) return;
    try {
      await setInfra.mutateAsync({ period, agentId: row.agent_id, infra_cost_vnd: draft });
      setShowError(false);
    } catch (err: unknown) {
      onError(getManagedAgentErrorMessage(err, t("Failed to save the infra cost")));
    }
  };

  return (
    <div className="flex flex-col gap-1">
      {row.infra_cost_vnd === null && <Text type="supporting">{t("Not entered")}</Text>}
      <div className="flex items-center gap-2">
        <NumberInput
          id={`infra-${row.agent_id}`}
          label={t("Infra cost for {0}", label)}
          isLabelHidden
          isIntegerOnly
          value={draft}
          onChange={(value) => setDraft(value)}
          isDisabled={setInfra.isPending}
          status={errorStatus(infraError(draft), showError)}
          width={140}
        />
        <Button
          type="button"
          label={t("Save")}
          variant="secondary"
          size="sm"
          isLoading={setInfra.isPending}
          aria-busy={setInfra.isPending}
          isDisabled={setInfra.isPending}
          onClick={() => void save()}
        />
      </div>
    </div>
  );
}

interface ClosePeriodDialogProps {
  period: string;
  isOpen: boolean;
  onOpenChange: (open: boolean) => void;
  /** Called with the count the server returned, once the period is closed. */
  onClosed: (closed: number) => void;
}

/** Confirms the close of a period. A refusal keeps the dialog open with the message. */
function ClosePeriodDialog({ period, isOpen, onOpenChange, onClosed }: ClosePeriodDialogProps) {
  const closePeriod = useCloseManagedAgentPeriod();
  const [error, setError] = useState<string | null>(null);

  useEffect(() => {
    if (isOpen) setError(null);
  }, [isOpen]);

  const confirm = async () => {
    if (closePeriod.isPending) return;
    setError(null);
    try {
      const result = await closePeriod.mutateAsync({ period });
      onOpenChange(false);
      onClosed(result.closed);
    } catch (err: unknown) {
      setError(getManagedAgentErrorMessage(err, t("Failed to close the period")));
    }
  };

  return (
    <Dialog
      isOpen={isOpen}
      onOpenChange={(open) => !closePeriod.isPending && onOpenChange(open)}
      purpose="info"
    >
      <div className="flex flex-col gap-4">
        <DialogHeader
          title={t("Close period {0}", period)}
          subtitle={t(
            "Closing freezes the revenue and model cost of every agent in this period and adds the revenue to the workspaces' usage invoices.",
          )}
        />

        {error && <Banner status="error" role="alert" title={error} />}

        <div className="flex justify-end gap-2">
          <Button
            type="button"
            isDisabled={closePeriod.isPending}
            label={t("Cancel")}
            variant="secondary"
            onClick={() => onOpenChange(false)}
          />
          <Button
            type="button"
            label={t("Confirm close")}
            variant="primary"
            isLoading={closePeriod.isPending}
            aria-busy={closePeriod.isPending}
            isDisabled={closePeriod.isPending}
            onClick={() => void confirm()}
          />
        </div>
      </div>
    </Dialog>
  );
}

export function ManagedAgentMargin() {
  const [periodDraft, setPeriodDraft] = useState(currentUtcPeriod);
  // The report loads only for a complete YYYY-MM period.
  const period = PERIOD_PATTERN.test(periodDraft) ? periodDraft : null;
  const { data: rows = [], isLoading, isError, error, refetch } = useManagedAgentMargin(period);

  const [closeOpen, setCloseOpen] = useState(false);
  const [actionError, setActionError] = useState<string | null>(null);
  const [notice, setNotice] = useState<string | null>(null);

  return (
    <div className="space-y-6">
      <PageHeader
        title={t("Managed agent profit")}
        actions={
          <Button
            label={t("Close period")}
            variant="secondary"
            size="sm"
            isDisabled={period === null}
            onClick={() => setCloseOpen(true)}
          />
        }
      />

      <div className="max-w-xs">
        <TextInput
          id="margin-period"
          label={t("Period (UTC, YYYY-MM)")}
          value={periodDraft}
          onChange={(value) => {
            setPeriodDraft(value);
            setActionError(null);
            setNotice(null);
          }}
          status={
            period === null ? { type: "error" as const, message: t("Enter the period as YYYY-MM.") } : undefined
          }
          width="100%"
        />
      </div>

      {actionError && <Banner status="error" role="alert" title={actionError} />}
      {notice && <Banner status="info" role="status" title={notice} />}

      {period !== null && isLoading && <LoadingState message={t("Loading the profit report...")} />}

      {period !== null && isError && (
        <ErrorState
          title={t("Failed to load the profit report")}
          message={error instanceof Error ? error.message : undefined}
          onRetry={refetch}
        />
      )}

      {period !== null && !isLoading && !isError && rows.length === 0 && (
        <EmptyState
          icon={<Coins className="size-5" aria-hidden="true" />}
          title={t("No managed agents in this period")}
        />
      )}

      {period !== null && !isLoading && !isError && rows.length > 0 && (
        <Card padding={0} className={DATA_TABLE_CARD_CLASS}>
          <Table density="balanced" dividers="rows" hasHover>
            <TableHeader>
              <TableRow isHeaderRow>
                <TableHeaderCell className="min-w-44">{t("Workspace")}</TableHeaderCell>
                <TableHeaderCell className="min-w-28">{t("Status")}</TableHeaderCell>
                <TableHeaderCell className="min-w-36 text-right">{t("Revenue (before VAT)")}</TableHeaderCell>
                <TableHeaderCell className="min-w-28 text-right">{t("Model cost")}</TableHeaderCell>
                <TableHeaderCell className="min-w-52">{t("Infra cost")}</TableHeaderCell>
                <TableHeaderCell className="min-w-28 text-right">{t("Profit")}</TableHeaderCell>
                <TableHeaderCell className="min-w-24 text-right">{t("Margin")}</TableHeaderCell>
              </TableRow>
            </TableHeader>
            <TableBody>
              {rows.map((row: ManagedAgentMarginRow) => (
                <TableRow key={row.agent_id}>
                  <TableCell>
                    <div className="max-w-52 truncate font-medium text-foreground" title={row.workspace_name}>
                      {row.workspace_name || row.workspace_id}
                    </div>
                  </TableCell>
                  <TableCell>
                    <StatusBadge status={row.status} />
                  </TableCell>
                  <TableCell className="text-right">
                    <Text type="body" hasTabularNumbers className="whitespace-nowrap">
                      {formatVnd(row.revenue_vnd)}
                    </Text>
                  </TableCell>
                  <TableCell className="text-right">
                    <Text type="body" hasTabularNumbers className="whitespace-nowrap">
                      {formatVnd(row.model_cost_vnd)}
                    </Text>
                  </TableCell>
                  <TableCell>
                    <InfraCell
                      key={`${period}:${row.agent_id}:${row.infra_cost_vnd ?? "unset"}`}
                      row={row}
                      period={period}
                      onError={setActionError}
                    />
                  </TableCell>
                  <TableCell className="text-right">
                    <DashOr value={row.profit_vnd} format={formatVnd} />
                  </TableCell>
                  <TableCell className="text-right">
                    <DashOr value={row.margin} format={formatMargin} />
                  </TableCell>
                </TableRow>
              ))}
            </TableBody>
          </Table>
        </Card>
      )}

      {period !== null && (
        <ClosePeriodDialog
          period={period}
          isOpen={closeOpen}
          onOpenChange={setCloseOpen}
          onClosed={(closed) => {
            setActionError(null);
            setNotice(t("Closed {0} agent periods for {1}.", closed, period));
          }}
        />
      )}
    </div>
  );
}
