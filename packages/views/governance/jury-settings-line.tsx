"use client";

import { parseWorkspaceJurySettings } from "@delegora/core/durable/jury";
import { useCurrentWorkspace } from "@delegora/core/paths";
import { Users } from "@delegora/ui/icons";
import { useT } from "../i18n";
import { GovernanceCard, GovernanceStatusPill } from "./governance-layout";

/**
 * Read-only summary of the workspace's disagreement jury settings on Governance → Controls
 * (durable spec 8.2): pool size, configured work-class prefixes, and the spec's activation rule.
 */
export function JurySettingsLine() {
  const { t } = useT("durable");
  const workspace = useCurrentWorkspace();
  const { jury_pool, jury_work_classes } = parseWorkspaceJurySettings(workspace?.settings ?? {});

  return (
    <section className="flex min-w-0 flex-col" aria-labelledby="governance-jury-heading">
      <GovernanceCard className="flex h-full flex-col overflow-hidden">
        <div className="flex items-center gap-2 border-b border-surface-border bg-muted/25 px-5 py-3.5">
          <Users aria-hidden="true" className="size-4 shrink-0 text-muted-foreground" />
          <h2 id="governance-jury-heading" className="text-title-sm font-semibold text-foreground">
            {t(($) => $.outcomes.jury.controls.heading)}
          </h2>
        </div>

        <div className="flex flex-1 flex-col gap-3 p-5">
          <div className="flex flex-wrap items-center gap-2">
            <GovernanceStatusPill tone={jury_pool.length >= 2 ? "brand" : "neutral"} dot>
              {jury_pool.length === 0
                ? t(($) => $.outcomes.jury.controls.empty)
                : t(($) => $.outcomes.jury.controls.pool, { count: jury_pool.length })}
            </GovernanceStatusPill>
          </div>
          {jury_work_classes.length > 0 ? (
            <p className="rounded-lg border border-surface-border bg-muted/25 px-3 py-2 font-mono text-caption text-muted-foreground break-words">
              {t(($) => $.outcomes.jury.controls.work_classes_label, {
                classes: jury_work_classes.join(", "),
              })}
            </p>
          ) : null}
          <p className="text-caption leading-relaxed text-muted-foreground">
            {t(($) => $.outcomes.jury.controls.rule)}
          </p>
        </div>
      </GovernanceCard>
    </section>
  );
}
