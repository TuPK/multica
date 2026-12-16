import type { BaseLayoutProps } from "fumadocs-ui/layouts/shared";
import { ArrowUpRight } from "@delegora/ui/icons";
import { DelegoraIcon } from "@delegora/ui/components/common/delegora-icon";
import { DelegoraWordmark } from "@delegora/ui/components/common/delegora-wordmark";

// External links shown at the top of the sidebar (and in the top nav on
// desktop). Leading icon = brand identity (Delegora icon);
// trailing ArrowUpRight = "opens externally" glyph, same pattern as
// `packages/views/layout/help-launcher.tsx` from PR #1560.
const externalLinkText = (label: string) => (
  <span className="inline-flex items-center gap-1">
    {label}
    <ArrowUpRight className="size-3 translate-y-px text-muted-foreground/60" />
  </span>
);

export const baseOptions: BaseLayoutProps = {
  nav: {
    title: (
      <span className="inline-flex items-center gap-2 font-semibold text-base">
        <DelegoraWordmark className="h-4" />
        Docs
      </span>
    ),
  },
  links: [
    {
      icon: <DelegoraIcon />,
      text: externalLinkText("Delegora"),
      url: "https://delegora.io.vn",
      external: true,
    },
  ],
};
