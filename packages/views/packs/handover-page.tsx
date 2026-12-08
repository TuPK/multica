"use client";

import { useQuery } from "@tanstack/react-query";
import { useWorkspaceId } from "@delegora/core/hooks";
import { useWorkspacePaths } from "@delegora/core/paths";
import type { IssueRouteRef } from "@delegora/core/paths";
import { issueHandoverOptions } from "@delegora/core/packs/fork";
import { Button } from "@delegora/ui/components/ui/button";
import { AppLink } from "../navigation";
import { useT } from "../i18n";
import { HandoverBody } from "./handover-panel";

export interface HandoverPageProps {
  /** The request's identifier (MUL-12) or its id, as the route carries it. */
  issueRef: string;
}

/**
 * The handover sheet on its own page, for printing: one column, no side navigation. The only controls are a link back
 * to the request and the print button, and both are hidden in print.
 */
export function HandoverPage({ issueRef }: HandoverPageProps) {
  const { t } = useT("issues");
  const wsId = useWorkspaceId();
  const wsPaths = useWorkspacePaths();
  const { data: sheet, isPending } = useQuery(issueHandoverOptions(wsId, issueRef));

  if (isPending) return null;
  if (!sheet) {
    return (
      <main className="mx-auto w-full max-w-2xl px-4 py-8">
        <p className="text-body text-muted-foreground">{t(($) => $.handover.not_found)}</p>
      </main>
    );
  }

  const back = wsPaths.issueDetail((sheet.work.identifier || issueRef) as IssueRouteRef);
  return (
    <main className="mx-auto flex w-full max-w-2xl flex-col gap-6 px-4 py-8 print:max-w-none print:px-0 print:py-0">
      <header className="flex items-center justify-between gap-3 print:hidden">
        <AppLink href={back} className="text-sm text-muted-foreground hover:text-foreground">
          {t(($) => $.handover.back)}
        </AppLink>
        <Button variant="outline" size="sm" onClick={() => window.print()}>
          {t(($) => $.handover.print)}
        </Button>
      </header>
      <h1 className="text-lg font-medium text-foreground">
        {t(($) => $.handover.title)}
        {sheet.work.identifier ? ` · ${sheet.work.identifier}` : ""}
      </h1>
      <p className="text-foreground">{sheet.work.title}</p>
      <HandoverBody sheet={sheet} />
    </main>
  );
}
