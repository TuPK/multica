"use client";

import { useT } from "../i18n";
import { PageHeader } from "../layout/page-header";

/** Simple-mode "Team" page. Team cards are added in the next change. */
export function TeamPage() {
  const { t } = useT("layout");
  return (
    <div className="flex min-h-0 flex-1 flex-col overflow-y-auto">
      <PageHeader>
        <h1 className="text-body font-medium">{t(($) => $.nav.team)}</h1>
      </PageHeader>
    </div>
  );
}
