import { useState } from "react";
import { Card } from "@astryxdesign/core/Card";
import { Divider } from "@astryxdesign/core/Divider";
import { Heading } from "@astryxdesign/core/Heading";
import { StatusDot } from "@astryxdesign/core/StatusDot";
import {
  Table,
  TableBody,
  TableCell,
  TableHeader,
  TableHeaderCell,
  TableRow,
} from "@astryxdesign/core/Table";
import { Text } from "@astryxdesign/core/Text";
import { Button } from "@astryxdesign/core/Button";
import { TabList, Tab } from "@astryxdesign/core/TabList";
import { ExternalLink, FileText, RefreshCw, X } from "@delegora/ui/icons";
import { EmptyState } from "../components/EmptyState";
import { ErrorState } from "../components/ErrorState";
import { LoadingState } from "../components/LoadingState";
import { MetadataList, MetadataListItem } from "../components/MetadataList";
import { PageHeader } from "../components/PageHeader";
import { StatusBadge } from "../components/StatusBadge";
import { PlatformApiError } from "../api/client";
import { useEinvoices, useMe, type EinvoiceFilterState } from "../api/hooks";
import { isSafeHttpsUrl, type Einvoice } from "../api/schemas";
import type { StaffRole } from "../components/types";
import { formatMinorAmount } from "../money";
import { t } from "../i18n";
import { DATA_TABLE_CARD_CLASS } from "../components/tableLayout";

interface EinvoiceFailuresProps {
  userRole?: StaffRole;
}

const STATE_TABS: { value: EinvoiceFilterState; label: string }[] = [
  { value: "", label: "Needs attention" },
  { value: "failed", label: "Failed" },
  { value: "needs_info", label: "Needs info" },
  { value: "pending", label: "Pending" },
  { value: "issued", label: "Issued" },
];

function formatDateTime(value: string): string {
  return value ? new Date(value).toLocaleString() : "-";
}

function getErrorMessage(err: unknown, fallback: string): string {
  if (err instanceof PlatformApiError || err instanceof Error) {
    return err.message;
  }
  return fallback;
}

function einvoiceRowKey(item: Einvoice): string {
  return `${item.order_id}-${item.revision}`;
}

/**
 * Staff triage queue of e-invoice issuance records (defaulting to failed and
 * needs_info). Uses Astryx alert-rail queue summary and on-demand inspector.
 */
export function EinvoiceFailures({ userRole }: EinvoiceFailuresProps) {
  const { data: me } = useMe();
  const effectiveRole = userRole || me?.role;

  const [activeTab, setActiveTab] = useState<EinvoiceFilterState>("");
  const [selectedKey, setSelectedKey] = useState<string | null>(null);
  const {
    data: einvoices,
    isLoading,
    isFetching,
    isError,
    error,
    refetch,
  } = useEinvoices(activeTab);

  // Role gating: Only billing and system_admin roles can view e-invoice issuance records
  if (effectiveRole && effectiveRole !== "billing" && effectiveRole !== "system_admin") {
    return (
      <div role="region" aria-label={t("Not found")}>
        <ErrorState
          title={t("Not found")}
          message={t("The page you requested was not found or you do not have permission to view it.")}
        />
      </div>
    );
  }

  const items = einvoices ?? [];
  const failedCount = items.filter((item) => item.state === "failed").length;
  const needsInfoCount = items.filter((item) => item.state === "needs_info").length;
  const selectedItem = selectedKey
    ? items.find((item) => einvoiceRowKey(item) === selectedKey) ?? null
    : null;

  return (
    <div className="space-y-6">
      <PageHeader
        title={t("E-invoices")}
        meta={
          !isLoading && !isError ? (
            <span className="tabular-nums">
              {items.length} {items.length === 1 ? "record" : "records"} {t("in current view")}
            </span>
          ) : undefined
        }
        actions={
          items.length > 0 ? (
            <Button
              type="button"
              label={t("Refresh")}
              variant="secondary"
              size="sm"
              icon={<RefreshCw className="size-3.5" aria-hidden="true" />}
              isLoading={isFetching}
              onClick={() => refetch()}
              aria-busy={Boolean(isFetching)}
              className="gap-1.5"
              isDisabled={Boolean(isFetching)}
            />
          ) : undefined
        }
      />

      <>
        <div className="flex flex-wrap items-center justify-between gap-3 border-b border-surface-border">
          <TabList
            role="tablist"
            value={activeTab || "default"}
            onChange={(value) => {
              setActiveTab((value === "default" ? "" : value) as EinvoiceFilterState);
              setSelectedKey(null);
            }}
            aria-label={t("E-invoice state")}
          >
            {STATE_TABS.map((tab) => (
              <Tab key={tab.value || "default"} value={tab.value || "default"} label={t(tab.label)} />
            ))}
          </TabList>

          {activeTab === "" && !isLoading && !isError && items.length > 0 && (
            <div
              aria-label={t("Attention breakdown")}
              className="flex flex-wrap items-center gap-4 pb-2"
            >
              <span className="inline-flex items-center gap-1.5">
                <StatusDot variant="error" label={t("Failed")} aria-hidden="true" />
                <Text type="supporting" hasTabularNumbers>
                  {failedCount} {t("failed")}
                </Text>
              </span>
              <span className="inline-flex items-center gap-1.5">
                <StatusDot variant="warning" label={t("Needs buyer details")} aria-hidden="true" />
                <Text type="supporting" hasTabularNumbers>
                  {needsInfoCount} {t("missing buyer details")}
                </Text>
              </span>
            </div>
          )}
        </div>
      </>

      {isLoading && <LoadingState message={t("Loading e-invoices...")} />}

      {isError && (
        <ErrorState
          title={t("Failed to load e-invoices")}
          message={getErrorMessage(error, t("An error occurred while loading e-invoices."))}
          onRetry={refetch}
        />
      )}

      {!isLoading && !isError && items.length === 0 && (
        <EmptyState
          icon={<FileText className="size-4" />}
          title={t("No e-invoices found")}
          actions={
            activeTab ? (
              <Button
                label={t("View needing attention")}
                variant="secondary"
                size="sm"
                onClick={() => setActiveTab("")}
              />
            ) : (
              <Button
                label={t("Refresh")}
                variant="secondary"
                size="sm"
                onClick={() => refetch()}
              />
            )
          }
        />
      )}

      {!isLoading && !isError && items.length > 0 && (
        <div
          className={
            selectedItem
              ? "grid grid-cols-1 items-start gap-6 xl:grid-cols-[minmax(0,1fr)_24rem]"
              : "grid grid-cols-1"
          }
        >
          <Card padding={0} className={DATA_TABLE_CARD_CLASS}>
            <Table density="compact" dividers="rows" hasHover>
              <TableHeader>
                <TableRow isHeaderRow>
                  <TableHeaderCell className="min-w-44">{t("Order")}</TableHeaderCell>
                  <TableHeaderCell className="min-w-40">{t("Workspace")}</TableHeaderCell>
                  <TableHeaderCell className="min-w-36">{t("State")}</TableHeaderCell>
                  <TableHeaderCell className="min-w-28">{t("Provider")}</TableHeaderCell>
                  <TableHeaderCell className="min-w-40 text-right">{t("Total (incl. VAT)")}</TableHeaderCell>
                  <TableHeaderCell className="min-w-24 text-right">{t("Attempts")}</TableHeaderCell>
                  <TableHeaderCell className="min-w-40">{t("Details")}</TableHeaderCell>
                  <TableHeaderCell className="min-w-44">{t("Updated")}</TableHeaderCell>
                </TableRow>
              </TableHeader>
              <TableBody>
                {items.map((item: Einvoice) => {
                  const rowKey = einvoiceRowKey(item);
                  const isSelected = selectedKey === rowKey;
                  const totalAmount = item.amount + item.vat_amount;
                  const safeUrl =
                    item.state === "issued" && isSafeHttpsUrl(item.lookup_url)
                      ? item.lookup_url.trim()
                      : "";

                  return (
                    <TableRow
                      key={rowKey}
                      data-state={isSelected ? "selected" : undefined}
                      onClick={() => setSelectedKey(isSelected ? null : rowKey)}
                      className="cursor-pointer"
                    >
                      <TableCell>
                        <div
                          className="max-w-44 truncate font-mono text-caption text-foreground"
                          title={item.order_id}
                        >
                          {item.order_id}
                        </div>
                        <Text type="supporting" hasTabularNumbers as="div">
                          {t("rev")} {item.revision}
                        </Text>
                      </TableCell>
                      <TableCell>
                        <div
                          className="max-w-44 truncate font-mono text-caption text-muted-foreground"
                          title={item.workspace_id || undefined}
                        >
                          {item.workspace_id || "-"}
                        </div>
                      </TableCell>
                      <TableCell>
                        <StatusBadge
                          status={item.state}
                          label={item.state === "needs_info" ? t("Needs buyer details") : undefined}
                        />
                      </TableCell>
                      <TableCell>
                        <Text type="body">{item.provider || "-"}</Text>
                      </TableCell>
                      <TableCell className="text-right">
                        <Text type="body" weight="medium" hasTabularNumbers as="div" className="whitespace-nowrap">
                          {formatMinorAmount(totalAmount, item.currency)}
                        </Text>
                        <Text type="supporting" hasTabularNumbers as="div" className="whitespace-nowrap">
                          {t("Net:")} {formatMinorAmount(item.amount, item.currency)} {t("+ VAT:")}{" "}
                          {formatMinorAmount(item.vat_amount, item.currency)}
                        </Text>
                      </TableCell>
                      <TableCell className="text-right">
                        <Text type="body" hasTabularNumbers as="div" className="whitespace-nowrap">
                          {item.attempts}
                        </Text>
                        {item.state === "pending" && item.next_attempt_at ? (
                          <Text type="supporting" hasTabularNumbers as="div" className="whitespace-nowrap">
                            {formatDateTime(item.next_attempt_at)}
                          </Text>
                        ) : null}
                      </TableCell>
                      <TableCell className="text-caption">
                        {item.last_error_code ? (
                          <Text type="code" color="inherit" as="div" className="text-destructive">
                            {item.last_error_code}
                          </Text>
                        ) : null}
                        {item.missing_fields.length > 0 ? (
                          <Text type="supporting" as="div">
                            {item.missing_fields.join(", ")}
                          </Text>
                        ) : null}
                        {item.invoice_number ? (
                          <Text type="code" weight="medium" as="div">
                            {item.invoice_number}
                          </Text>
                        ) : null}
                        {safeUrl ? (
                          <a
                            href={safeUrl}
                            target="_blank"
                            rel="noopener noreferrer"
                            onClick={(e) => e.stopPropagation()}
                            className="inline-flex items-center gap-1 text-brand underline underline-offset-3 hover:opacity-80"
                          >
                            <ExternalLink className="size-3.5" aria-hidden="true" />
                            <span>{t("View")}</span>
                          </a>
                        ) : null}
                        {!item.last_error_code &&
                        item.missing_fields.length === 0 &&
                        !item.invoice_number &&
                        !safeUrl
                          ? "-"
                          : null}
                      </TableCell>
                      <TableCell>
                        <Text type="supporting" hasTabularNumbers className="whitespace-nowrap">
                          {formatDateTime(item.updated_at)}
                        </Text>
                      </TableCell>
                    </TableRow>
                  );
                })}
              </TableBody>
            </Table>
          </Card>

          {selectedItem && (
            <aside aria-label={t("E-invoice details")}>
              <Card padding={5} className="space-y-4">
                <div className="flex items-start justify-between gap-2">
                  <div className="min-w-0 space-y-1">
                    <div className="flex flex-wrap items-center gap-2">
                      <Heading level={2}>{t("E-invoice details")}</Heading>
                      <StatusBadge
                        status={selectedItem.state}
                        label={
                          selectedItem.state === "needs_info"
                            ? t("Needs buyer details")
                            : undefined
                        }
                      />
                    </div>
                    <Text type="code" color="secondary" hasTabularNumbers as="p">
                      {t("rev")} {selectedItem.revision}
                    </Text>
                  </div>
                  <Button
                    label={t("Close details")}
                    variant="ghost"
                    size="sm"
                    isIconOnly
                    icon={<X className="size-4" aria-hidden="true" />}
                    onClick={() => setSelectedKey(null)}
                  />
                </div>

                <Divider />

                <MetadataList columns={1}>
                  <MetadataListItem label={t("Order ID")} mono className="break-all">
                    {selectedItem.order_id}
                  </MetadataListItem>
                  <MetadataListItem label={t("Workspace ID")} mono className="break-all">
                    {selectedItem.workspace_id || "-"}
                  </MetadataListItem>
                  <MetadataListItem label={t("Provider")}>
                    {selectedItem.provider || "-"}
                  </MetadataListItem>
                  <MetadataListItem label={t("Total (incl. VAT)")} tabular>
                    {formatMinorAmount(
                      selectedItem.amount + selectedItem.vat_amount,
                      selectedItem.currency,
                    )}
                  </MetadataListItem>
                  <MetadataListItem label={t("Attempts")} tabular>
                    {selectedItem.attempts}
                  </MetadataListItem>
                  {selectedItem.last_error_code && (
                    <MetadataListItem label={t("Last error code")} mono>
                      <Text type="code" color="inherit" className="text-destructive">
                        {selectedItem.last_error_code}
                      </Text>
                    </MetadataListItem>
                  )}
                  {selectedItem.missing_fields.length > 0 && (
                    <MetadataListItem label={t("Missing fields")}>
                      {selectedItem.missing_fields.join(", ")}
                    </MetadataListItem>
                  )}
                  {selectedItem.invoice_number && (
                    <MetadataListItem label={t("Invoice number")} mono>
                      {selectedItem.invoice_number}
                    </MetadataListItem>
                  )}
                  {selectedItem.next_attempt_at && (
                    <MetadataListItem label={t("Next attempt")} tabular>
                      {formatDateTime(selectedItem.next_attempt_at)}
                    </MetadataListItem>
                  )}
                  <MetadataListItem label={t("Updated")} tabular>
                    {formatDateTime(selectedItem.updated_at)}
                  </MetadataListItem>
                </MetadataList>
              </Card>
            </aside>
          )}
        </div>
      )}
    </div>
  );
}
