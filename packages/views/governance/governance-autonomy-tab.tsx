"use client";

import { useQuery } from "@tanstack/react-query";
import { canGovern, type AutonomyLevel } from "@delegora/core/governance";
import { squadListOptions } from "@delegora/core/workspace/queries";
import type { Squad } from "@delegora/core/types";
import { useWorkspaceId } from "@delegora/core/hooks";
import { useCurrentMember } from "@delegora/core/permissions";
import { Layers, Lock, Shield, Users } from "@delegora/ui/icons";
import { cn } from "@delegora/ui/lib/utils";
import { useT } from "../i18n";
import { GovernancePoliciesSection } from "./governance-policies-section";
import { AUTONOMY_LEVEL_KEYS } from "./autonomy-levels";
import {
  GovernanceCard,
  GovernanceCountBadge,
  GovernanceReadOnlyBanner,
  GovernanceSection,
  GovernanceTabBody,
} from "./governance-layout";
import { SquadAutonomyEditor } from "./squad-autonomy-editor";
import { SquadEnvelopeControl } from "../durable/outcomes/envelope-dialog";

/**
 * The i18n key of the autonomy note (spec 4.3). The note must stay on this tab:
 * it is what stops L3 being read as "unsupervised".
 */
export const AUTONOMY_NOTE_KEY = "autonomy.note";

const LEVELS: readonly AutonomyLevel[] = [0, 1, 2, 3];

const LEVEL_ACCENT: Record<AutonomyLevel, string> = {
  0: "bg-muted-foreground/70",
  1: "bg-info",
  2: "bg-brand",
  3: "bg-success",
};

/**
 * The Autonomy tab (spec 4.3): what each level allows, each squad's level with
 * the reason of its last change, and the standing approvals (spec 4.4).
 * Owners and admins change levels and policies; everyone else reads them.
 */
export function GovernanceAutonomyTab() {
  const { t } = useT("governance");
  const wsId = useWorkspaceId();
  const { role } = useCurrentMember(wsId);
  const editable = canGovern(role);
  const { data: squads = [] } = useQuery(squadListOptions(wsId));
  const live = squads.filter((squad) => !squad.archived_at);

  return (
    <GovernanceTabBody className="gap-8">
      <GovernanceCard tone="muted" className="p-4 sm:p-5">
        <div className="flex items-start gap-3">
          <div className="flex size-8 shrink-0 items-center justify-center rounded-lg bg-surface text-muted-foreground ring-1 ring-surface-border">
            <Shield aria-hidden="true" className="size-4" />
          </div>
          <div className="flex min-w-0 flex-1 flex-col gap-1.5">
            <p className="text-body font-semibold text-foreground">{t(($) => $.autonomy.platform_scope)}</p>
            <p className="text-label leading-relaxed text-muted-foreground">{t(($) => $.autonomy.note)}</p>
          </div>
        </div>
      </GovernanceCard>

      <GovernanceSection
        icon={Layers}
        ariaLabel={t(($) => $.autonomy.levels_heading)}
        title={t(($) => $.autonomy.levels_heading)}
      >
        <ol className="grid grid-cols-1 gap-3 md:grid-cols-2">
          {LEVELS.map((level) => (
            <li key={level} className="min-w-0">
              <GovernanceCard className="flex h-full flex-col gap-2.5 p-4 sm:p-5">
                <div className="flex items-center justify-between gap-3">
                  <span className="text-body font-semibold text-foreground">
                    {`L${level} ${t(($) => $.autonomy.levels[AUTONOMY_LEVEL_KEYS[level]].name)}`}
                  </span>
                  <div className="flex shrink-0 items-center gap-1" aria-hidden="true">
                    {LEVELS.map((step) => (
                      <span
                        key={step}
                        className={cn(
                          "h-1.5 w-4 rounded-xs",
                          step <= level ? LEVEL_ACCENT[level] : "bg-muted",
                        )}
                      />
                    ))}
                  </div>
                </div>
                <p className="text-label leading-relaxed text-muted-foreground">
                  {t(($) => $.autonomy.levels[AUTONOMY_LEVEL_KEYS[level]].body)}
                </p>
              </GovernanceCard>
            </li>
          ))}
        </ol>

        <div className="flex items-start gap-2.5 rounded-xl border border-surface-border bg-muted/25 px-4 py-3 text-label text-muted-foreground">
          <Lock aria-hidden="true" className="mt-0.5 size-4 shrink-0 text-muted-foreground" />
          <p className="min-w-0 flex-1 leading-relaxed">{t(($) => $.autonomy.boss_only_note)}</p>
        </div>
      </GovernanceSection>

      <GovernanceSection
        icon={Users}
        ariaLabel={t(($) => $.autonomy.squads_heading)}
        title={t(($) => $.autonomy.squads_heading)}
        badge={<GovernanceCountBadge count={live.length} />}
      >
        {!editable ? <GovernanceReadOnlyBanner>{t(($) => $.autonomy.read_only)}</GovernanceReadOnlyBanner> : null}
        {live.length === 0 ? (
          <GovernanceCard tone="muted" className="px-4 py-4">
            <p className="text-label text-muted-foreground">{t(($) => $.autonomy.squads_empty)}</p>
          </GovernanceCard>
        ) : (
          <GovernanceCard className="overflow-hidden">
            <ul className="flex flex-col divide-y divide-surface-border">
              {live.map((squad) => (
                <SquadAutonomyRow key={squad.id} wsId={wsId} squad={squad} editable={editable} />
              ))}
            </ul>
          </GovernanceCard>
        )}
      </GovernanceSection>

      <GovernancePoliciesSection wsId={wsId} editable={editable} squads={live} />
    </GovernanceTabBody>
  );
}

/** One squad's row on the Autonomy tab: its name, its level and change form, and its range. */
function SquadAutonomyRow({ wsId, squad, editable }: { wsId: string; squad: Squad; editable: boolean }) {
  return (
    <li className="flex flex-col gap-3.5 p-4 sm:p-5">
      <span className="min-w-0 break-words text-body font-semibold text-foreground">{squad.name}</span>
      <SquadAutonomyEditor wsId={wsId} squad={squad} editable={editable} />
      <SquadEnvelopeControl wsId={wsId} squadId={squad.id} editable={editable} />
    </li>
  );
}
