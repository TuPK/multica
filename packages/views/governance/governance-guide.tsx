"use client";

import { Button } from "@delegora/ui/components/ui/button";
import { cn } from "@delegora/ui/lib/utils";
import { PAGE_GUTTER } from "../layout/page-header";
import { useT } from "../i18n";
import { GOVERNANCE_CONTAINER } from "./governance-layout";
import { useGuideDismissed } from "./governance-preferences";

/**
 * A short guide to what Governance is for, shown until the viewer dismisses it. It names only
 * the tabs that exist for this company, so a line appears only when its durable tab is on.
 */
export function GovernanceGuide({ outcomesOn, effectsOn }: { outcomesOn: boolean; effectsOn: boolean }) {
  const { t } = useT("governance");
  const [dismissed, setDismissed] = useGuideDismissed();
  if (dismissed || (!outcomesOn && !effectsOn)) {
    return null;
  }
  return (
    <section
      aria-label={t(($) => $.guide.title)}
      className="shrink-0 border-b border-surface-border bg-background"
    >
      <div className={cn(PAGE_GUTTER, GOVERNANCE_CONTAINER, "flex flex-col gap-2 py-3")}>
        <p className="text-heading">{t(($) => $.guide.title)}</p>
        <ul className="flex flex-col gap-1 text-caption text-muted-foreground">
          {outcomesOn ? <li>{t(($) => $.guide.outcomes)}</li> : null}
          {effectsOn ? <li>{t(($) => $.guide.effects)}</li> : null}
          <li>{t(($) => $.guide.log)}</li>
        </ul>
        <Button variant="outline" size="sm" className="self-start" onClick={() => setDismissed(true)}>
          {t(($) => $.guide.dismiss)}
        </Button>
      </div>
    </section>
  );
}
