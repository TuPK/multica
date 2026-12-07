"use client";

import type { ReactNode } from "react";
import { Empty, EmptyContent, EmptyHeader, EmptyMedia, EmptyTitle } from "@delegora/ui/components/ui/empty";
import { Shield, type IconComponent } from "@delegora/ui/icons";
import { useT } from "../i18n";
import { GovernanceCard } from "./governance-layout";

/** The empty state of a governance tab when no records exist yet. */
export function GovernancePlaceholder({
  icon: Icon = Shield,
  title,
  action,
}: {
  icon?: IconComponent;
  title?: ReactNode;
  action?: ReactNode;
}) {
  const { t } = useT("governance");
  return (
    <GovernanceCard tone="dashed">
      <Empty className="border-0 py-14">
        <EmptyHeader>
          <EmptyMedia variant="icon" className="size-10 rounded-lg text-muted-foreground [&_svg:not([class*='size-'])]:size-5">
            <Icon aria-hidden="true" />
          </EmptyMedia>
          <EmptyTitle className="text-body font-medium text-foreground">
            {title ?? t(($) => $.placeholder.title)}
          </EmptyTitle>
        </EmptyHeader>
        {action ? <EmptyContent className="mt-1 items-center">{action}</EmptyContent> : null}
      </Empty>
    </GovernanceCard>
  );
}
