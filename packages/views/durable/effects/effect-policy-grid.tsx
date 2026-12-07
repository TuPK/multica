"use client";

import { toast } from "sonner";
import {
  DECISIONS,
  useEffectPolicy,
  useSaveEffectPolicyOverride,
  type Decision,
  type PolicyCell,
} from "@delegora/core/durable/effects";
import { canGovern } from "@delegora/core/governance";
import { useWorkspaceId } from "@delegora/core/hooks";
import { useCurrentMember } from "@delegora/core/permissions";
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
import { AlertCircle, Lock, SlidersHorizontal } from "@delegora/ui/icons";
import {
  GovernanceCard,
  GovernanceReadOnlyBanner,
  GovernanceStatusPill,
} from "../../governance/governance-layout";
import { useT } from "../../i18n";

const LEVELS = [0, 1, 2, 3] as const;

// The reasons the server gives for a locked decision (durable spec 4.3).
const LOCK_REASONS = ["loosen_needs_l3", "never_allow", "no_cell", "invalid_decision"] as const;
type LockReason = (typeof LOCK_REASONS)[number];

function isLockReason(value: string): value is LockReason {
  return (LOCK_REASONS as readonly string[]).includes(value);
}

// One row of the table per effect class, and write split by its reversibility (durable spec 4.3).
type RowKey = "read" | "write_internal" | "write_reversible" | "write_compensable" | "send" | "share" | "delete" | "spend";

function rowKeyOf(cell: Pick<PolicyCell, "effect_class" | "reversibility">): RowKey | null {
  if (cell.effect_class === "write") {
    if (cell.reversibility === "reversible") return "write_reversible";
    if (cell.reversibility === "compensable") return "write_compensable";
    return null;
  }
  return cell.effect_class;
}

const ROW_ORDER: RowKey[] = ["read", "write_internal", "write_reversible", "write_compensable", "send", "share", "delete", "spend"];

/**
 * The effect policy as a grid: a row per effect class, a column per autonomy level (durable
 * spec 4.3). Every choice and every lock comes from the server; a decision the server marks
 * not allowed is disabled and its reason is written under the cell, so nobody can loosen a
 * cell past what the policy allows.
 */
export function EffectPolicyGrid() {
  const { t } = useT("durable");
  const { t: tGov } = useT("governance");
  const wsId = useWorkspaceId();
  const { role } = useCurrentMember(wsId);
  const editable = canGovern(role);
  const policy = useEffectPolicy(wsId);
  const save = useSaveEffectPolicyOverride(wsId);

  const cells = policy.data ?? [];
  const byRow = new Map<RowKey, Map<number, PolicyCell>>();
  for (const cell of cells) {
    const key = rowKeyOf(cell);
    if (!key) continue;
    const levels = byRow.get(key) ?? new Map<number, PolicyCell>();
    levels.set(cell.autonomy_level, cell);
    byRow.set(key, levels);
  }

  const choose = (cell: PolicyCell, decision: Decision) => {
    if (decision === (cell.override ?? cell.default)) return;
    save
      .mutateAsync({
        autonomy_level: cell.autonomy_level,
        effect_class: cell.effect_class,
        reversibility: cell.reversibility,
        decision,
      })
      .then(
        (saved) => {
          if (saved) toast.success(t(($) => $.policy.saved));
          else toast.error(t(($) => $.policy.save_failed));
        },
        () => toast.error(t(($) => $.policy.save_failed)),
      );
  };

  if (policy.isError) {
    return (
      <GovernanceCard className="flex items-center gap-2.5 px-4 py-3.5 text-caption text-destructive">
        <AlertCircle aria-hidden="true" className="size-4 shrink-0" />
        <p role="alert">{t(($) => $.policy.load_failed)}</p>
      </GovernanceCard>
    );
  }

  return (
    <section aria-labelledby="effect-policy-heading" className="flex flex-col gap-3">
      <GovernanceCard className="overflow-hidden">
        <div className="flex items-center gap-2 border-b border-surface-border bg-muted/25 px-5 py-3.5">
          <SlidersHorizontal aria-hidden="true" className="size-4 shrink-0 text-muted-foreground" />
          <h2 id="effect-policy-heading" className="text-title-sm font-semibold text-foreground">
            {t(($) => $.policy.title)}
          </h2>
        </div>

        {!editable ? (
          <div className="border-b border-surface-border px-5 py-3">
            <GovernanceReadOnlyBanner className="border-0 bg-muted/35 p-3">
              {t(($) => $.policy.read_only)}
            </GovernanceReadOnlyBanner>
          </div>
        ) : null}

        <Table>
          <TableHeader className="bg-muted/35">
            <TableRow className="hover:bg-transparent">
              <TableHead className="h-10 min-w-44 px-4 text-caption font-medium text-muted-foreground" />
              {LEVELS.map((level) => (
                <TableHead
                  key={level}
                  className="h-10 min-w-40 px-3 text-caption font-semibold text-foreground"
                >
                  {tGov(($) => $.autonomy.level_tag, { level })}
                </TableHead>
              ))}
            </TableRow>
          </TableHeader>
          <TableBody>
            {ROW_ORDER.filter((key) => byRow.has(key)).map((key) => {
              const rowLabel = t(($) => $.policy.rows[key]);
              const levels = byRow.get(key)!;
              return (
                <TableRow key={key} className="hover:bg-muted/25">
                  <TableCell className="min-w-44 whitespace-normal px-4 py-3.5 align-top text-label font-medium text-foreground">
                    {rowLabel}
                  </TableCell>
                  {LEVELS.map((level) => {
                    const cell = levels.get(level);
                    if (!cell) return <TableCell key={level} className="px-3 py-3.5" />;
                    return (
                      <PolicyCellView
                        key={level}
                        cell={cell}
                        rowLabel={rowLabel}
                        levelLabel={tGov(($) => $.autonomy.level_tag, { level })}
                        editable={editable && !save.isPending}
                        onChoose={(decision) => choose(cell, decision)}
                      />
                    );
                  })}
                </TableRow>
              );
            })}
          </TableBody>
        </Table>
      </GovernanceCard>
    </section>
  );
}

function PolicyCellView({
  cell,
  rowLabel,
  levelLabel,
  editable,
  onChoose,
}: {
  cell: PolicyCell;
  rowLabel: string;
  levelLabel: string;
  editable: boolean;
  onChoose: (decision: Decision) => void;
}) {
  const { t } = useT("durable");
  const value = cell.override ?? cell.default;
  const items = DECISIONS.map((decision) => ({ value: decision, label: t(($) => $.effects.decision[decision]) }));
  const reasons = [...new Set(cell.options.filter((o) => !o.allowed).map((o) => o.reason))].filter(isLockReason);

  return (
    <TableCell className="whitespace-normal px-3 py-3.5 align-top">
      <div className="flex min-w-36 flex-col gap-1.5">
        <Select
          items={items}
          value={value}
          onValueChange={(next) => onChoose(next as Decision)}
          disabled={!editable}
        >
          <SelectTrigger aria-label={`${rowLabel}, ${levelLabel}`} className="w-full bg-background">
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            {DECISIONS.map((decision) => {
              const option = cell.options.find((o) => o.decision === decision);
              return (
                <SelectItem key={decision} value={decision} disabled={option ? !option.allowed : true}>
                  {t(($) => $.effects.decision[decision])}
                </SelectItem>
              );
            })}
          </SelectContent>
        </Select>
        {cell.override !== null ? (
          <GovernanceStatusPill tone="brand">{t(($) => $.policy.changed)}</GovernanceStatusPill>
        ) : null}
        {reasons.map((reason) => (
          <span key={reason} className="flex items-start gap-1 text-micro leading-snug text-muted-foreground">
            <Lock aria-hidden="true" className="mt-0.5 size-3 shrink-0 text-faint-foreground" />
            <span>{t(($) => $.policy.reason[reason])}</span>
          </span>
        ))}
      </div>
    </TableCell>
  );
}
