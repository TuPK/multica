"use client";

import { useState } from "react";
import { toast } from "sonner";
import { errorCode } from "@delegora/core/api";
import {
  EFFECT_CLASSES,
  EFFECT_SOURCES,
  useEffectsInfinite,
  useUndoEffect,
  type Effect,
  type EffectClass,
  type EffectSource,
} from "@delegora/core/durable/effects";
import { useWorkspaceId } from "@delegora/core/hooks";
import { Button } from "@delegora/ui/components/ui/button";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@delegora/ui/components/ui/select";
import { AlertCircle, Info, Loader2, ShieldCheck, Zap, type IconComponent } from "@delegora/ui/icons";
import {
  GovernanceCard,
  GovernanceCountBadge,
  GovernanceTabBody,
} from "../../governance/governance-layout";
import { GovernancePlaceholder } from "../../governance/governance-placeholder";
import { useT } from "../../i18n";
import { EffectRow } from "./effect-row";

/**
 * The effect log (durable spec 4.7): what the platform controlled, and apart from it what
 * agents only declared. A declared effect was recorded, not stopped, so it is set apart rather
 * than read as controlled. Undo is offered only inside the window the server opens.
 */
export function GovernanceEffectsTab() {
  const { t } = useT("durable");
  const { t: tGov } = useT("governance");
  const wsId = useWorkspaceId();
  const [effectClass, setEffectClass] = useState("all");
  const [source, setSource] = useState("all");
  const log = useEffectsInfinite(wsId, {
    limit: 100,
    effect_class: effectClass === "all" ? undefined : (effectClass as EffectClass),
    source: source === "all" ? undefined : (source as EffectSource),
  });
  const undo = useUndoEffect(wsId);

  const effects: Effect[] = log.data?.pages.flat() ?? [];
  const controlled = effects.filter((e) => e.source !== "declared");
  const declared = effects.filter((e) => e.source === "declared");

  const onUndo = (id: string) => {
    undo.mutateAsync(id).then(
      (result) => {
        if (result) toast.success(t(($) => $.effects.undo_done));
        else toast.error(t(($) => $.effects.undo_failed));
      },
      (err: unknown) => {
        toast.error(
          errorCode(err) === "undo_window_closed"
            ? t(($) => $.effects.undo_closed)
            : t(($) => $.effects.undo_failed),
        );
      },
    );
  };

  const classItems = [
    { value: "all", label: t(($) => $.outcomes.tab.all) },
    ...EFFECT_CLASSES.map((value) => ({ value, label: t(($) => $.intent.effect_class[value]) })),
  ];
  const sourceItems = [
    { value: "all", label: t(($) => $.outcomes.tab.all) },
    ...EFFECT_SOURCES.map((value) => ({ value, label: t(($) => $.intent.source[value]) })),
  ];

  return (
    <GovernanceTabBody>
      <GovernanceCard className="p-4">
        <div className="flex flex-wrap items-end gap-3">
          <div className="flex w-full flex-col gap-1.5 sm:w-52">
            <span className="text-caption font-medium text-muted-foreground">
              {t(($) => $.effects.class_filter)}
            </span>
            <Select
              items={classItems}
              value={effectClass}
              onValueChange={(next) => {
                if (next) setEffectClass(next);
              }}
            >
              <SelectTrigger aria-label={t(($) => $.effects.class_filter)} className="w-full bg-background">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                {classItems.map((item) => (
                  <SelectItem key={item.value} value={item.value}>
                    {item.label}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
          </div>

          <div className="flex w-full flex-col gap-1.5 sm:w-52">
            <span className="text-caption font-medium text-muted-foreground">
              {t(($) => $.effects.source_filter)}
            </span>
            <Select
              items={sourceItems}
              value={source}
              onValueChange={(next) => {
                if (next) setSource(next);
              }}
            >
              <SelectTrigger aria-label={t(($) => $.effects.source_filter)} className="w-full bg-background">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                {sourceItems.map((item) => (
                  <SelectItem key={item.value} value={item.value}>
                    {item.label}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
          </div>
        </div>
      </GovernanceCard>

      {log.isError ? (
        <GovernanceCard className="flex items-center gap-2.5 px-4 py-3.5 text-caption text-destructive">
          <AlertCircle aria-hidden="true" className="size-4 shrink-0" />
          <p role="alert">{t(($) => $.effects.load_failed)}</p>
        </GovernanceCard>
      ) : !log.isPending && effects.length === 0 ? (
        <GovernancePlaceholder icon={Zap} title={t(($) => $.effects.empty)} />
      ) : (
        <>
          <EffectSection
            id="effects-controlled"
            icon={ShieldCheck}
            title={t(($) => $.effects.controlled)}
            effects={controlled}
            onUndo={onUndo}
            undoing={undo.isPending}
          />
          <EffectSection
            id="effects-declared"
            icon={Info}
            title={t(($) => $.effects.declared)}
            hint={t(($) => $.effects.declared_hint)}
            effects={declared}
            tone="dashed"
          />
          {log.hasNextPage ? (
            <div className="flex justify-center">
              <Button
                type="button"
                variant="outline"
                size="sm"
                disabled={log.isFetching}
                aria-busy={log.isFetching || undefined}
                onClick={() => void log.fetchNextPage()}
              >
                {log.isFetching ? <Loader2 className="animate-spin motion-reduce:animate-none" /> : null}
                {tGov(($) => $.log.load_more)}
              </Button>
            </div>
          ) : null}
        </>
      )}
    </GovernanceTabBody>
  );
}

function EffectSection({
  id,
  icon: Icon,
  title,
  hint,
  effects,
  onUndo,
  undoing,
  tone = "default",
}: {
  id: string;
  icon: IconComponent;
  title: string;
  hint?: string;
  effects: Effect[];
  onUndo?: (id: string) => void;
  undoing?: boolean;
  tone?: "default" | "dashed";
}) {
  const headingId = `${id}-heading`;
  return (
    <section aria-labelledby={headingId} className="flex flex-col gap-3">
      <GovernanceCard tone={tone} className="overflow-hidden">
        <div className="flex flex-col gap-1 border-b border-surface-border bg-muted/25 px-4 py-3 sm:px-5">
          <div className="flex items-center justify-between gap-2">
            <div className="flex min-w-0 items-center gap-2">
              <Icon aria-hidden="true" className="size-4 shrink-0 text-muted-foreground" />
              <h2 id={headingId} className="text-title-sm font-semibold text-foreground">
                {title}
              </h2>
            </div>
            <GovernanceCountBadge count={effects.length} />
          </div>
          {hint ? <p className="text-caption leading-relaxed text-muted-foreground">{hint}</p> : null}
        </div>
        {effects.length > 0 ? (
          <ul className="flex flex-col divide-y divide-surface-border">
            {effects.map((effect) => (
              <EffectRow
                key={effect.id}
                effect={effect}
                onUndo={onUndo}
                undoing={undoing}
                className="px-4 py-3.5 sm:px-5"
              />
            ))}
          </ul>
        ) : null}
      </GovernanceCard>
    </section>
  );
}
