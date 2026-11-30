"use client";

import { buttonVariants } from "@delegora/ui/components/ui/button";
import { useWorkspacePaths } from "@delegora/core/paths";
import { useT } from "../i18n";
import { AppLink } from "../navigation";

/** Stands in for an add action the workspace's plan does not include. */
export function UpgradeToAddLink() {
  const { t } = useT("billing");
  const paths = useWorkspacePaths();
  return (
    <AppLink href={`${paths.settings()}?tab=billing`} className={buttonVariants({ size: "xs", variant: "outline" })}>
      {t(($) => $.paid_feature.upgrade_to_add)}
    </AppLink>
  );
}
