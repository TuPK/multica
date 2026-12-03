import { useState } from "react";
import { Banner } from "@astryxdesign/core/Banner";
import { Button } from "@astryxdesign/core/Button";
import { Card } from "@astryxdesign/core/Card";
import { Dialog, DialogHeader } from "@astryxdesign/core/Dialog";
import { Heading } from "@astryxdesign/core/Heading";
import { NumberInput } from "@astryxdesign/core/NumberInput";
import { Selector } from "@astryxdesign/core/Selector";
import {
  Table,
  TableBody,
  TableCell,
  TableHeader,
  TableHeaderCell,
  TableRow,
} from "@astryxdesign/core/Table";
import { Text } from "@astryxdesign/core/Text";
import { TextInput } from "@astryxdesign/core/TextInput";
import { Server } from "@delegora/ui/icons";
import { getApiErrorMessage, PlatformApiError } from "../api/client";
import {
  useFleetNodes,
  useModelCaps,
  useRemoveFleetNode,
  useSetModelCap,
  useStopFleetNode,
} from "../api/hooks";
import type { FleetNode, ModelCap, ModelCapKind } from "../api/schemas";
import { EmptyState } from "../components/EmptyState";
import { ErrorState } from "../components/ErrorState";
import { LoadingState } from "../components/LoadingState";
import { PageHeader } from "../components/PageHeader";
import { RowActions } from "../components/RowActions";
import { StatusBadge } from "../components/StatusBadge";
import { DATA_TABLE_CARD_CLASS } from "../components/tableLayout";
import type { StaffRole } from "../components/types";
import { t } from "../i18n";

const MICRO_USD_PER_USD = 1_000_000;
const UUID_PATTERN = /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i;

type SettableCapKind = Exclude<ModelCapKind, "unknown">;

const CAP_KIND_LABELS: Record<ModelCapKind, string> = {
  global_daily: "Global daily",
  workspace_monthly_default: "Workspace monthly default",
  workspace_monthly: "Workspace monthly",
  unknown: "Unknown",
};

const SETTABLE_CAP_KINDS: Array<{ value: SettableCapKind; label: string }> = [
  { value: "global_daily", label: CAP_KIND_LABELS.global_daily },
  { value: "workspace_monthly_default", label: CAP_KIND_LABELS.workspace_monthly_default },
  { value: "workspace_monthly", label: CAP_KIND_LABELS.workspace_monthly },
];

const usdFormatter = new Intl.NumberFormat("en-US", {
  style: "currency",
  currency: "USD",
  minimumFractionDigits: 2,
  maximumFractionDigits: 6,
});

function formatMicroUsd(microUsd: number): string {
  return usdFormatter.format(microUsd / MICRO_USD_PER_USD);
}

/**
 * Maps fleet API status codes to short translated messages without exposing raw server error text.
 */
export function getFleetErrorMessage(err: unknown, fallback: string): string {
  if (err instanceof PlatformApiError) {
    switch (err.status) {
      case 400:
        return t("Check the fields and try again.");
      case 403:
        return t("Your staff role cannot change managed machines.");
      case 404:
        return t("This machine no longer exists.");
      case 409:
        return t("The machine is not in a state that allows this.");
      case 502:
        return t("The machine host could not complete the call. Try again.");
      case 503:
        return t("Managed machines are not configured on this server.");
      default:
        break;
    }
  }
  return getApiErrorMessage(err, fallback);
}

function usdCapError(value: number | null): string | null {
  if (value === null || !Number.isFinite(value) || value <= 0) {
    return t("Enter a positive USD amount.");
  }
  if (Math.round(value * MICRO_USD_PER_USD) <= 0) {
    return t("Enter a positive USD amount.");
  }
  return null;
}

function errorStatus(message: string | null, showErrors: boolean) {
  return showErrors && message ? { type: "error" as const, message } : undefined;
}

export interface FleetProps {
  userRole: StaffRole;
}

export function Fleet({ userRole }: FleetProps) {
  const isSystemAdmin = userRole === "system_admin";

  const nodesQuery = useFleetNodes();
  const capsQuery = useModelCaps();
  const stopNode = useStopFleetNode();
  const removeNode = useRemoveFleetNode();
  const setCap = useSetModelCap();

  const nodes = nodesQuery.data ?? [];
  const caps = capsQuery.data ?? [];

  const [stopTarget, setStopTarget] = useState<FleetNode | null>(null);
  const [removeTarget, setRemoveTarget] = useState<FleetNode | null>(null);
  const [actionError, setActionError] = useState<string | null>(null);
  const [notice, setNotice] = useState<string | null>(null);

  const [capKind, setCapKind] = useState<SettableCapKind>("global_daily");
  const [workspaceId, setWorkspaceId] = useState("");
  const [capUsd, setCapUsd] = useState<number | null>(null);
  const [showCapErrors, setShowCapErrors] = useState(false);
  const [capError, setCapError] = useState<string | null>(null);
  const [capNotice, setCapNotice] = useState<string | null>(null);

  const workspaceIdError =
    capKind === "workspace_monthly" && !UUID_PATTERN.test(workspaceId.trim())
      ? t("Enter the workspace ID as a UUID.")
      : null;
  const amountError = usdCapError(capUsd);
  const hasCapErrors = workspaceIdError !== null || amountError !== null;

  const confirmStop = async () => {
    if (!stopTarget || stopNode.isPending) return;
    setActionError(null);
    setNotice(null);
    try {
      const stopped = await stopNode.mutateAsync({ nodeId: stopTarget.id });
      setNotice(t("Stopped machine {0}.", stopped.name || stopTarget.name));
      setStopTarget(null);
    } catch (err: unknown) {
      setActionError(getFleetErrorMessage(err, t("Failed to stop machine.")));
    }
  };

  const confirmRemove = async () => {
    if (!removeTarget || removeNode.isPending) return;
    setActionError(null);
    setNotice(null);
    try {
      await removeNode.mutateAsync({ nodeId: removeTarget.id });
      setNotice(t("Removed machine {0}. Customer data is kept.", removeTarget.name));
      setRemoveTarget(null);
    } catch (err: unknown) {
      setActionError(getFleetErrorMessage(err, t("Failed to remove machine.")));
    }
  };

  const submitCap = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!isSystemAdmin || setCap.isPending) return;
    setShowCapErrors(true);
    setCapError(null);
    setCapNotice(null);
    if (hasCapErrors || capUsd === null) return;
    const microUsd = Math.round(capUsd * MICRO_USD_PER_USD);
    try {
      await setCap.mutateAsync({
        kind: capKind,
        ...(capKind === "workspace_monthly" ? { workspace_id: workspaceId.trim() } : {}),
        cap_micro_usd: microUsd,
      });
      setCapUsd(null);
      if (capKind === "workspace_monthly") setWorkspaceId("");
      setShowCapErrors(false);
      setCapNotice(t("Saved model cap for {0}.", t(CAP_KIND_LABELS[capKind])));
    } catch (err: unknown) {
      setCapError(getFleetErrorMessage(err, t("Failed to save model cap.")));
    }
  };

  return (
    <div className="space-y-6">
      <PageHeader
        title={t("Managed machines")}
        meta={!nodesQuery.isLoading && !nodesQuery.isError ? t("{0} shown", nodes.length.toLocaleString()) : undefined}
      />

      {actionError && <Banner status="error" role="alert" title={actionError} />}
      {notice && <Banner status="info" role="status" title={notice} />}

      {nodesQuery.isLoading && <LoadingState message={t("Loading managed machines...")} />}

      {nodesQuery.isError && (
        <ErrorState
          title={t("Failed to load managed machines")}
          message={nodesQuery.error instanceof Error ? nodesQuery.error.message : undefined}
          onRetry={nodesQuery.refetch}
        />
      )}

      {!nodesQuery.isLoading && !nodesQuery.isError && nodes.length === 0 && (
        <EmptyState
          icon={<Server className="size-5" aria-hidden="true" />}
          title={t("No managed machines")}
        />
      )}

      {!nodesQuery.isLoading && !nodesQuery.isError && nodes.length > 0 && (
        <Card padding={0} className={DATA_TABLE_CARD_CLASS}>
          <Table density="balanced" dividers="rows" hasHover>
            <TableHeader>
              <TableRow isHeaderRow>
                <TableHeaderCell className="min-w-40">{t("Name")}</TableHeaderCell>
                <TableHeaderCell className="min-w-48">{t("Workspace")}</TableHeaderCell>
                <TableHeaderCell className="min-w-28">{t("Status")}</TableHeaderCell>
                <TableHeaderCell className="min-w-44">{t("Last active")}</TableHeaderCell>
                <TableHeaderCell className="min-w-36 text-right">{t("Month spend (USD)")}</TableHeaderCell>
                {isSystemAdmin && (
                  <TableHeaderCell className="min-w-28 text-right">{t("Action")}</TableHeaderCell>
                )}
              </TableRow>
            </TableHeader>
            <TableBody>
              {nodes.map((node: FleetNode) => (
                <TableRow key={node.id}>
                  <TableCell>
                    <div className="max-w-48 truncate font-medium text-foreground" title={node.name}>
                      {node.name || "-"}
                    </div>
                  </TableCell>
                  <TableCell>
                    <div className="max-w-48 truncate font-mono text-caption text-muted-foreground" title={node.workspace_id}>
                      {node.workspace_id || "-"}
                    </div>
                  </TableCell>
                  <TableCell>
                    <StatusBadge status={node.status} />
                  </TableCell>
                  <TableCell>
                    <Text type="supporting" hasTabularNumbers className="whitespace-nowrap">
                      {node.last_active_at ? new Date(node.last_active_at).toLocaleString() : "-"}
                    </Text>
                  </TableCell>
                  <TableCell className="text-right">
                    <Text type="body" hasTabularNumbers className="whitespace-nowrap">
                      {formatMicroUsd(node.month_cost_micro_usd)}
                    </Text>
                  </TableCell>
                  {isSystemAdmin && (
                    <TableCell className="text-right">
                      <RowActions
                        label={t("machine {0}", node.name || node.id)}
                        actions={[
                          {
                            label: t("Stop"),
                            busy: stopNode.isPending,
                            onSelect: () => {
                              setActionError(null);
                              setStopTarget(node);
                            },
                          },
                          {
                            label: t("Remove"),
                            destructive: true,
                            busy: removeNode.isPending,
                            onSelect: () => {
                              setActionError(null);
                              setRemoveTarget(node);
                            },
                          },
                        ]}
                      />
                    </TableCell>
                  )}
                </TableRow>
              ))}
            </TableBody>
          </Table>
        </Card>
      )}

      <section className="space-y-4">
        <Heading level={2}>{t("Model caps")}</Heading>

        {capError && <Banner status="error" role="alert" title={capError} />}
        {capNotice && <Banner status="info" role="status" title={capNotice} />}

        {isSystemAdmin && (
          <Card padding={5}>
            <form onSubmit={submitCap} className="space-y-4">
              <div className="grid gap-4 sm:grid-cols-2 lg:grid-cols-3">
                <Selector
                  label={t("Cap kind")}
                  width="100%"
                  options={SETTABLE_CAP_KINDS.map((opt) => ({
                    value: opt.value,
                    label: t(opt.label),
                  }))}
                  value={capKind}
                  onChange={(val) => {
                    if (val) {
                      setCapKind(val as SettableCapKind);
                    }
                  }}
                />

                {capKind === "workspace_monthly" && (
                  <TextInput
                    id="fleet-cap-workspace-id"
                    label={t("Workspace ID")}
                    isRequired
                    width="100%"
                    value={workspaceId}
                    onChange={(val) => setWorkspaceId(val)}
                    isDisabled={setCap.isPending}
                    status={errorStatus(workspaceIdError, showCapErrors)}
                  />
                )}

                <NumberInput
                  id="fleet-cap-usd"
                  label={t("Cap (USD)")}
                  isRequired
                  width="100%"
                  value={capUsd}
                  onChange={(val) => setCapUsd(val)}
                  isDisabled={setCap.isPending}
                  status={errorStatus(amountError, showCapErrors)}
                />
              </div>

              <div className="flex flex-wrap items-center justify-between gap-3">
                <Text type="supporting" color="secondary">
                  {t("Amounts are entered in USD and stored as whole micro-USD (1 USD = 1,000,000 micro-USD).")}
                </Text>
                <Button
                  type="submit"
                  label={t("Save cap")}
                  variant="primary"
                  size="sm"
                  isLoading={setCap.isPending}
                  isDisabled={setCap.isPending}
                  aria-busy={setCap.isPending}
                />
              </div>
            </form>
          </Card>
        )}

        {capsQuery.isLoading && <LoadingState message={t("Loading model caps...")} />}

        {capsQuery.isError && (
          <ErrorState
            title={t("Failed to load model caps")}
            message={capsQuery.error instanceof Error ? capsQuery.error.message : undefined}
            onRetry={capsQuery.refetch}
          />
        )}

        {!capsQuery.isLoading && !capsQuery.isError && caps.length === 0 && (
          <EmptyState
            icon={<Server className="size-5" aria-hidden="true" />}
            title={t("No model caps configured")}
          />
        )}

        {!capsQuery.isLoading && !capsQuery.isError && caps.length > 0 && (
          <Card padding={0} className={DATA_TABLE_CARD_CLASS}>
            <Table density="balanced" dividers="rows" hasHover>
              <TableHeader>
                <TableRow isHeaderRow>
                  <TableHeaderCell className="min-w-48">{t("Cap kind")}</TableHeaderCell>
                  <TableHeaderCell className="min-w-48">{t("Workspace")}</TableHeaderCell>
                  <TableHeaderCell className="min-w-36 text-right">{t("Cap (USD)")}</TableHeaderCell>
                  <TableHeaderCell className="min-w-44">{t("Updated at")}</TableHeaderCell>
                </TableRow>
              </TableHeader>
              <TableBody>
                {caps.map((cap: ModelCap, index: number) => (
                  <TableRow key={`${cap.kind}-${cap.workspace_id ?? "global"}-${index}`}>
                    <TableCell>
                      <Text type="body">{t(CAP_KIND_LABELS[cap.kind])}</Text>
                    </TableCell>
                    <TableCell>
                      <div
                        className="max-w-48 truncate font-mono text-caption text-muted-foreground"
                        title={cap.workspace_id ?? undefined}
                      >
                        {cap.workspace_id ?? "-"}
                      </div>
                    </TableCell>
                    <TableCell className="text-right">
                      <Text type="body" hasTabularNumbers className="whitespace-nowrap">
                        {formatMicroUsd(cap.cap_micro_usd)}
                      </Text>
                    </TableCell>
                    <TableCell>
                      <Text type="supporting" hasTabularNumbers className="whitespace-nowrap">
                        {cap.updated_at ? new Date(cap.updated_at).toLocaleString() : "-"}
                      </Text>
                    </TableCell>
                  </TableRow>
                ))}
              </TableBody>
            </Table>
          </Card>
        )}
      </section>

      <Dialog
        isOpen={stopTarget !== null}
        onOpenChange={(open) => {
          if (!open && !stopNode.isPending) setStopTarget(null);
        }}
        purpose="info"
      >
        <DialogHeader
          title={t("Stop machine")}
          subtitle={t("Stop {0}? Running work on this machine will pause. Customer data is kept.", stopTarget?.name ?? "")}
        />
        {actionError && <Banner status="error" role="alert" title={actionError} />}
        <div className="flex justify-end gap-2">
          <Button
            type="button"
            label={t("Cancel")}
            variant="secondary"
            isDisabled={stopNode.isPending}
            onClick={() => setStopTarget(null)}
          />
          <Button
            type="button"
            label={t("Stop machine")}
            variant="primary"
            isLoading={stopNode.isPending}
            isDisabled={stopNode.isPending}
            aria-busy={stopNode.isPending}
            onClick={() => void confirmStop()}
          />
        </div>
      </Dialog>

      <Dialog
        isOpen={removeTarget !== null}
        onOpenChange={(open) => {
          if (!open && !removeNode.isPending) setRemoveTarget(null);
        }}
        purpose="info"
      >
        <DialogHeader
          title={t("Remove machine")}
          subtitle={t("Remove {0}? The machine record will be deleted, and customer data is kept.", removeTarget?.name ?? "")}
        />
        {actionError && <Banner status="error" role="alert" title={actionError} />}
        <div className="flex justify-end gap-2">
          <Button
            type="button"
            label={t("Cancel")}
            variant="secondary"
            isDisabled={removeNode.isPending}
            onClick={() => setRemoveTarget(null)}
          />
          <Button
            type="button"
            label={t("Remove machine")}
            variant="destructive"
            isLoading={removeNode.isPending}
            isDisabled={removeNode.isPending}
            aria-busy={removeNode.isPending}
            onClick={() => void confirmRemove()}
          />
        </div>
      </Dialog>
    </div>
  );
}
