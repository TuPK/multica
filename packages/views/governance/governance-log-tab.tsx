"use client";

import { useInfiniteQuery } from "@tanstack/react-query";
import { toast } from "sonner";
import {
  GOVERNANCE_ACTOR_TYPES,
  GOVERNANCE_EVENT_KINDS,
  GOVERNANCE_SUBJECT_TYPES,
  governanceEventsOptions,
  parseGovernanceEventFilters,
  useExportGovernanceEvents,
  type GovernanceEvent,
  type GovernanceSubjectType,
} from "@delegora/core/governance";
import { useWorkspaceId } from "@delegora/core/hooks";
import { useActorName } from "@delegora/core/workspace/hooks";
import { Button } from "@delegora/ui/components/ui/button";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@delegora/ui/components/ui/select";
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from "@delegora/ui/components/ui/table";
import { AlertCircle, Download, FileArchive, Loader2, ScrollText } from "@delegora/ui/icons";
import { ExportHistoryDialog } from "../durable/open/export-history-dialog";
import { useLocale, useT } from "../i18n";
import { useNavigation } from "../navigation";
import { GovernanceCard, GovernanceStatusPill, GovernanceTabBody } from "./governance-layout";
import { GovernancePlaceholder } from "./governance-placeholder";
import { saveBlob } from "./save-blob";

const ALL = "";

function knownSubjectType(type: string): GovernanceSubjectType | null {
  return (GOVERNANCE_SUBJECT_TYPES as readonly string[]).includes(type) ? (type as GovernanceSubjectType) : null;
}

/**
 * The governance log: every event that changed how the company is governed,
 * newest first. The filters live in the URL (`kind`, `actor_type`,
 * `subject_type`) so a filtered view can be linked. Pages load on demand, and
 * the CSV export downloads the same filtered log.
 */
export function GovernanceLogTab() {
  const { t } = useT("governance");
  const { t: tDurable } = useT("durable");
  const locale = useLocale();
  const wsId = useWorkspaceId();
  const { getActorName } = useActorName();
  const { pathname, searchParams, replace } = useNavigation();
  const filters = parseGovernanceEventFilters(searchParams);
  const log = useInfiniteQuery(governanceEventsOptions(wsId, filters));
  const exportCsv = useExportGovernanceEvents();

  const events = log.data?.pages.flatMap((page) => page.events) ?? [];

  const setFilter = (name: "kind" | "actor_type" | "subject_type", value: string) => {
    const next = new URLSearchParams(searchParams);
    if (value) next.set(name, value);
    else next.delete(name);
    const search = next.toString();
    replace(`${pathname}${search ? `?${search}` : ""}`);
  };

  const kindItems = [
    { value: ALL, label: t(($) => $.log.all) },
    ...GOVERNANCE_EVENT_KINDS.map((kind) => ({ value: kind, label: t(($) => $.log.kind[kind]) })),
  ];
  const actorItems = [
    { value: ALL, label: t(($) => $.log.all) },
    ...GOVERNANCE_ACTOR_TYPES.map((type) => ({ value: type, label: t(($) => $.log.actor_type[type]) })),
  ];
  const subjectItems = [
    { value: ALL, label: t(($) => $.log.all) },
    ...GOVERNANCE_SUBJECT_TYPES.map((type) => ({ value: type, label: t(($) => $.log.subject_type[type]) })),
  ];

  const formatTime = (value: string) => {
    const date = new Date(value);
    if (Number.isNaN(date.getTime())) return "";
    return new Intl.DateTimeFormat(locale, { dateStyle: "medium", timeStyle: "short" }).format(date);
  };

  // A member or agent is named from the directory; anything else reads as its type.
  const actorText = (event: GovernanceEvent) => {
    if ((event.actor_type === "member" || event.actor_type === "agent") && event.actor_id) {
      return getActorName(event.actor_type, event.actor_id);
    }
    return t(($) => $.log.actor_type[event.actor_type]);
  };

  // A subject type this client does not list shows as the server wrote it.
  const subjectText = (type: string) => {
    const known = knownSubjectType(type);
    return known ? t(($) => $.log.subject_type[known]) : type;
  };

  const exportLog = () => {
    exportCsv.mutate(filters, {
      onSuccess: (blob) => saveBlob(blob, `governance-log-${new Date().toISOString().slice(0, 10)}.csv`),
      onError: () => toast.error(t(($) => $.log.export_failed)),
    });
  };

  const filterSelect = (
    label: string,
    value: string,
    items: { value: string; label: string }[],
    name: "kind" | "actor_type" | "subject_type",
    width: string,
  ) => (
    <div className={`flex flex-col gap-1.5 ${width}`}>
      <span className="text-caption font-medium text-muted-foreground">{label}</span>
      <Select items={items} value={value} onValueChange={(next) => setFilter(name, next ?? ALL)}>
        <SelectTrigger aria-label={label} className="w-full bg-background">
          <SelectValue>{items.find((item) => item.value === value)?.label ?? label}</SelectValue>
        </SelectTrigger>
        <SelectContent>
          {items.map((item) => (
            <SelectItem key={item.value} value={item.value}>
              {item.label}
            </SelectItem>
          ))}
        </SelectContent>
      </Select>
    </div>
  );

  return (
    <GovernanceTabBody>
      <GovernanceCard className="p-4">
        <div className="flex flex-col gap-3 lg:flex-row lg:items-end lg:justify-between">
          <div className="grid grid-cols-1 gap-3 sm:flex sm:flex-wrap sm:items-end lg:flex-1">
            {filterSelect(t(($) => $.log.filter_kind), filters.kind ?? ALL, kindItems, "kind", "w-full sm:w-56")}
            {filterSelect(t(($) => $.log.filter_actor), filters.actor_type ?? ALL, actorItems, "actor_type", "w-full sm:w-44")}
            {filterSelect(t(($) => $.log.filter_subject), filters.subject_type ?? ALL, subjectItems, "subject_type", "w-full sm:w-44")}
          </div>
          <div className="flex shrink-0 flex-wrap items-center gap-2">
            <Button
              type="button"
              variant="outline"
              size="sm"
              disabled={exportCsv.isPending}
              aria-busy={exportCsv.isPending || undefined}
              onClick={exportLog}
            >
              {exportCsv.isPending ? <Loader2 className="animate-spin motion-reduce:animate-none" /> : <Download aria-hidden="true" />}
              {t(($) => $.log.export)}
            </Button>
            <ExportHistoryDialog
              trigger={
                <Button type="button" variant="outline" size="sm">
                  <FileArchive aria-hidden="true" />
                  {tDurable(($) => $.open_export.trigger)}
                </Button>
              }
            />
          </div>
        </div>
      </GovernanceCard>

      {log.isError ? (
        <GovernanceCard className="flex items-center gap-2.5 px-4 py-3.5 text-caption text-destructive">
          <AlertCircle aria-hidden="true" className="size-4 shrink-0" />
          <p role="alert">{t(($) => $.log.load_failed)}</p>
        </GovernanceCard>
      ) : null}

      {log.isSuccess && events.length === 0 ? (
        <GovernancePlaceholder icon={ScrollText} title={t(($) => $.log.empty)} />
      ) : null}

      {events.length > 0 ? (
        <GovernanceCard className="overflow-hidden">
          <Table>
            <TableHeader className="bg-muted/35">
              <TableRow className="hover:bg-transparent">
                <TableHead className="h-10 px-4 text-caption font-medium text-muted-foreground">
                  {t(($) => $.log.column_kind)}
                </TableHead>
                <TableHead className="h-10 px-4 text-caption font-medium text-muted-foreground">
                  {t(($) => $.log.column_actor)}
                </TableHead>
                <TableHead className="h-10 px-4 text-caption font-medium text-muted-foreground">
                  {t(($) => $.log.column_subject)}
                </TableHead>
                <TableHead className="h-10 px-4 text-caption font-medium text-muted-foreground">
                  {t(($) => $.log.column_summary)}
                </TableHead>
                <TableHead className="h-10 px-4 text-caption font-medium text-muted-foreground">
                  {t(($) => $.log.column_time)}
                </TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              {events.map((event) => (
                <TableRow key={event.id}>
                  <TableCell className="whitespace-nowrap px-4 py-3">
                    <GovernanceStatusPill tone="neutral">{t(($) => $.log.kind[event.kind])}</GovernanceStatusPill>
                  </TableCell>
                  <TableCell className="whitespace-nowrap px-4 py-3 text-label font-medium text-foreground">
                    {actorText(event)}
                  </TableCell>
                  <TableCell className="whitespace-nowrap px-4 py-3 text-label text-muted-foreground">
                    {subjectText(event.subject_type)}
                  </TableCell>
                  <TableCell className="min-w-64 whitespace-normal break-words px-4 py-3 text-body leading-snug text-foreground">
                    {event.summary}
                  </TableCell>
                  <TableCell className="whitespace-nowrap px-4 py-3 text-caption tabular-nums text-muted-foreground">
                    {formatTime(event.created_at)}
                  </TableCell>
                </TableRow>
              ))}
            </TableBody>
          </Table>
        </GovernanceCard>
      ) : null}

      {log.hasNextPage ? (
        <div className="flex justify-center">
          <Button
            type="button"
            variant="outline"
            size="sm"
            disabled={log.isFetchingNextPage}
            aria-busy={log.isFetchingNextPage || undefined}
            onClick={() => void log.fetchNextPage()}
          >
            {log.isFetchingNextPage ? <Loader2 className="animate-spin motion-reduce:animate-none" /> : null}
            {t(($) => $.log.load_more)}
          </Button>
        </div>
      ) : null}
    </GovernanceTabBody>
  );
}
