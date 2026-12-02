import { useState } from "react";
import { Banner } from "@astryxdesign/core/Banner";
import { Button } from "@astryxdesign/core/Button";
import { Card } from "@astryxdesign/core/Card";
import { DateTimeInput, type ISODateTimeString } from "@astryxdesign/core/DateTimeInput";
import { Heading } from "@astryxdesign/core/Heading";
import { NumberInput } from "@astryxdesign/core/NumberInput";
import {
  Table,
  TableBody,
  TableCell,
  TableHeader,
  TableHeaderCell,
  TableRow,
} from "@astryxdesign/core/Table";
import { Text } from "@astryxdesign/core/Text";
import { Tag } from "@delegora/ui/icons";
import { EmptyState } from "../components/EmptyState";
import { ErrorState } from "../components/ErrorState";
import { LoadingState } from "../components/LoadingState";
import { PageHeader } from "../components/PageHeader";
import { StatusBadge } from "../components/StatusBadge";
import { useCreateManagedAgentPricing, useManagedAgentPricing } from "../api/hooks";
import type { ManagedAgentPricing } from "../api/schemas";
import { formatMinorAmount } from "../money";
import { t } from "../i18n";
import { DATA_TABLE_CARD_CLASS } from "../components/tableLayout";
import { errorStatus, getManagedAgentErrorMessage } from "./ManagedAgentDialogs";

// FX and the multiplier are stored with at most this many decimal places.
const RATE_DECIMALS = 4;

/**
 * Turns the DateTimeInput value into RFC 3339 in UTC. The input has no zone, so
 * its value is read as UTC. Returns null for an empty or unreadable value.
 */
function utcInputToRfc3339(value: string): string | null {
  const trimmed = value.trim();
  if (!trimmed) return null;
  if (/^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}(:\d{2})?$/.test(trimmed)) {
    return `${trimmed.length === 16 ? `${trimmed}:00` : trimmed}Z`;
  }
  const parsed = new Date(trimmed);
  return Number.isNaN(parsed.getTime()) ? null : parsed.toISOString();
}

/** A non-negative number with at most four decimal places. An empty field is valid and sends null. */
function rateError(value: number | null): string | null {
  if (value === null) return null;
  if (!Number.isFinite(value) || value < 0) return t("Enter a number of 0 or more.");
  const scaled = value * 10 ** RATE_DECIMALS;
  return Math.abs(scaled - Math.round(scaled)) > 1e-6 ? t("Use at most four decimal places.") : null;
}

/** A whole number of 0 or more. An empty field is valid and sends null. */
function wholeError(value: number | null): string | null {
  if (value === null) return null;
  return Number.isInteger(value) && value >= 0 ? null : t("Enter a whole number of 0 or more.");
}

function formatRate(value: number): string {
  return value.toLocaleString(undefined, { maximumFractionDigits: RATE_DECIMALS });
}

function formatVnd(value: number): string {
  return formatMinorAmount(value, "vnd");
}

/** A value that is not set shows a dash and the word "Not set"; it never shows zero. */
function NotSet() {
  return (
    <Text type="supporting" color="secondary">
      - <span>{t("Not set")}</span>
    </Text>
  );
}

function ValueCell({ value, format }: { value: number | null; format: (value: number) => string }) {
  if (value === null) return <NotSet />;
  return (
    <Text type="supporting" hasTabularNumbers className="whitespace-nowrap">
      {format(value)}
    </Text>
  );
}

const EMPTY_FORM = {
  effectiveFrom: "",
  fx: null,
  multiplier: null,
  floor: null,
  monthlyFee: null,
  noticeDays: null,
};

export function ManagedAgentPricing() {
  const { data: rows = [], isLoading, isError, error, refetch } = useManagedAgentPricing();
  const createPricing = useCreateManagedAgentPricing();

  const [effectiveFrom, setEffectiveFrom] = useState(EMPTY_FORM.effectiveFrom);
  const [fx, setFx] = useState<number | null>(EMPTY_FORM.fx);
  const [multiplier, setMultiplier] = useState<number | null>(EMPTY_FORM.multiplier);
  const [floor, setFloor] = useState<number | null>(EMPTY_FORM.floor);
  const [monthlyFee, setMonthlyFee] = useState<number | null>(EMPTY_FORM.monthlyFee);
  const [noticeDays, setNoticeDays] = useState<number | null>(EMPTY_FORM.noticeDays);
  const [showErrors, setShowErrors] = useState(false);
  const [formError, setFormError] = useState<string | null>(null);
  const [notice, setNotice] = useState<string | null>(null);

  const effectiveIso = utcInputToRfc3339(effectiveFrom);
  const errors = {
    effectiveFrom: effectiveIso === null ? t("Effective from date/time (UTC) is required.") : null,
    fx: rateError(fx),
    multiplier: rateError(multiplier),
    floor: wholeError(floor),
    monthlyFee: wholeError(monthlyFee),
    noticeDays: wholeError(noticeDays),
  };
  const hasErrors = Object.values(errors).some((message) => message !== null);

  const submit = async (e: React.FormEvent) => {
    e.preventDefault();
    if (createPricing.isPending) return;
    setShowErrors(true);
    setFormError(null);
    setNotice(null);
    if (hasErrors || effectiveIso === null) return;
    try {
      const created = await createPricing.mutateAsync({
        effective_from: effectiveIso,
        fx_vnd_per_usd: fx,
        k: multiplier,
        floor_vnd: floor,
        monthly_fee_vnd: monthlyFee,
        notice_days: noticeDays,
      });
      setEffectiveFrom(EMPTY_FORM.effectiveFrom);
      setFx(EMPTY_FORM.fx);
      setMultiplier(EMPTY_FORM.multiplier);
      setFloor(EMPTY_FORM.floor);
      setMonthlyFee(EMPTY_FORM.monthlyFee);
      setNoticeDays(EMPTY_FORM.noticeDays);
      setShowErrors(false);
      setNotice(t("Pricing row added for {0}.", created.effective_from));
    } catch (err: unknown) {
      setFormError(getManagedAgentErrorMessage(err, t("Failed to add the pricing row")));
    }
  };

  return (
    <div className="space-y-6">
      <PageHeader title={t("Managed agent pricing")} />

      <section className="space-y-3">
        <Heading level={2}>{t("Add a pricing row")}</Heading>
        <Card padding={5}>
          <form onSubmit={submit} className="space-y-4">
            <div className="grid gap-4 sm:grid-cols-2 lg:grid-cols-3">
              <DateTimeInput
                id="pricing-effective-from"
                label={t("Effective from (UTC)")}
                isRequired
                width="100%"
                value={(effectiveFrom || undefined) as ISODateTimeString | undefined}
                onChange={(value) => setEffectiveFrom(value ?? "")}
                isDisabled={createPricing.isPending}
                status={errorStatus(errors.effectiveFrom, showErrors)}
              />

              <NumberInput
                id="pricing-fx"
                label={t("FX rate (VND per USD)")}
                value={fx}
                onChange={(value) => setFx(value)}
                isDisabled={createPricing.isPending}
                status={errorStatus(errors.fx, showErrors)}
                width="100%"
              />

              <NumberInput
                id="pricing-multiplier"
                label={t("Multiplier")}
                value={multiplier}
                onChange={(value) => setMultiplier(value)}
                isDisabled={createPricing.isPending}
                status={errorStatus(errors.multiplier, showErrors)}
                width="100%"
              />

              <NumberInput
                id="pricing-floor"
                label={t("Floor (VND)")}
                isIntegerOnly
                value={floor}
                onChange={(value) => setFloor(value)}
                isDisabled={createPricing.isPending}
                status={errorStatus(errors.floor, showErrors)}
                width="100%"
              />

              <NumberInput
                id="pricing-monthly-fee"
                label={t("Monthly fee (VND)")}
                isIntegerOnly
                value={monthlyFee}
                onChange={(value) => setMonthlyFee(value)}
                isDisabled={createPricing.isPending}
                status={errorStatus(errors.monthlyFee, showErrors)}
                width="100%"
              />

              <NumberInput
                id="pricing-notice-days"
                label={t("Notice days")}
                isIntegerOnly
                value={noticeDays}
                onChange={(value) => setNoticeDays(value)}
                isDisabled={createPricing.isPending}
                status={errorStatus(errors.noticeDays, showErrors)}
                width="100%"
              />
            </div>

            <Text type="supporting">{t("Saving adds a new row. Existing rows are never changed.")}</Text>

            {formError && <Banner status="error" role="alert" title={formError} />}
            {notice && <Banner status="info" role="status" title={notice} />}

            <div className="flex justify-end">
              <Button
                type="submit"
                label={t("Add row")}
                variant="primary"
                isLoading={createPricing.isPending}
                aria-busy={createPricing.isPending}
                isDisabled={createPricing.isPending}
              />
            </div>
          </form>
        </Card>
      </section>

      <section className="space-y-3">
        <Heading level={2}>{t("Pricing rows")}</Heading>

        {isLoading && <LoadingState message={t("Loading pricing...")} />}

        {isError && (
          <ErrorState
            title={t("Failed to load pricing")}
            message={error instanceof Error ? error.message : undefined}
            onRetry={refetch}
          />
        )}

        {!isLoading && !isError && rows.length === 0 && (
          <EmptyState
            icon={<Tag className="size-5" aria-hidden="true" />}
            title={t("No pricing rows")}
            description={t("Switching an agent to metering needs a row with every value set.")}
          />
        )}

        {!isLoading && !isError && rows.length > 0 && (
          <Card padding={0} className={DATA_TABLE_CARD_CLASS}>
            <Table density="balanced" dividers="rows" hasHover>
              <TableHeader>
                <TableRow isHeaderRow>
                  <TableHeaderCell className="min-w-44">{t("Effective from (UTC)")}</TableHeaderCell>
                  <TableHeaderCell className="min-w-28">{t("State")}</TableHeaderCell>
                  <TableHeaderCell className="min-w-32 text-right">{t("FX rate (VND per USD)")}</TableHeaderCell>
                  <TableHeaderCell className="min-w-24 text-right">{t("Multiplier")}</TableHeaderCell>
                  <TableHeaderCell className="min-w-28 text-right">{t("Floor")}</TableHeaderCell>
                  <TableHeaderCell className="min-w-28 text-right">{t("Monthly fee")}</TableHeaderCell>
                  <TableHeaderCell className="min-w-28 text-right">{t("Notice days")}</TableHeaderCell>
                </TableRow>
              </TableHeader>
              <TableBody>
                {rows.map((row: ManagedAgentPricing) => (
                  <TableRow key={row.id}>
                    <TableCell>
                      <Text type="code" hasTabularNumbers className="whitespace-nowrap">
                        {row.effective_from}
                      </Text>
                    </TableCell>
                    <TableCell>
                      <StatusBadge status={row.state} />
                    </TableCell>
                    <TableCell className="text-right">
                      <ValueCell value={row.fx_vnd_per_usd} format={formatRate} />
                    </TableCell>
                    <TableCell className="text-right">
                      <ValueCell value={row.k} format={formatRate} />
                    </TableCell>
                    <TableCell className="text-right">
                      <ValueCell value={row.floor_vnd} format={formatVnd} />
                    </TableCell>
                    <TableCell className="text-right">
                      <ValueCell value={row.monthly_fee_vnd} format={formatVnd} />
                    </TableCell>
                    <TableCell className="text-right">
                      <ValueCell value={row.notice_days} format={(days) => t("{0} days", days)} />
                    </TableCell>
                  </TableRow>
                ))}
              </TableBody>
            </Table>
          </Card>
        )}
      </section>
    </div>
  );
}
