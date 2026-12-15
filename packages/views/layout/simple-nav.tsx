"use client";

import type { ReactNode } from "react";
import { useWorkspacePaths } from "@delegora/core/paths";
import { TruncatedTooltip } from "@delegora/ui/components/common/truncated-tooltip";
import { cn } from "@delegora/ui/lib/utils";
import { useT } from "../i18n";
import { AppLink, useNavigation } from "../navigation";
import { AccountMenu } from "./account-menu";
import { isPathWithin } from "./panel-nav";
import { routeIconForPath } from "./route-icon-components";

interface SimpleNavItem {
  href: string;
  label: string;
}

function useSimpleNavItems(): SimpleNavItem[] {
  const { t } = useT("layout");
  const p = useWorkspacePaths();
  return [
    { href: p.home(), label: t(($) => $.nav.home) },
    { href: p.tasks(), label: t(($) => $.nav.tasks) },
    { href: p.team(), label: t(($) => $.nav.team) },
  ];
}

/**
 * Simple-mode left navigation rail (`md` and up): replaces `AppRail` with
 * only Home, My tasks, and the account menu.
 */
export function SimpleNav({
  topSlot,
  className,
}: {
  topSlot?: ReactNode;
  className?: string;
}) {
  const { t } = useT("layout");
  const { pathname } = useNavigation();
  const items = useSimpleNavItems();

  return (
    <nav
      aria-label={t(($) => $.rail.label)}
      data-slot="simple-nav"
      data-testid="simple-nav"
      className={cn(
        "flex h-full w-14 shrink-0 flex-col items-center overflow-y-auto overflow-x-hidden pt-[15px] pb-2.5 [scrollbar-width:none]",
        className,
      )}
    >
      {topSlot}
      <ul className="flex flex-col items-center gap-1">
        {items.map((item) => {
          const Icon = routeIconForPath(item.href);
          const active = isPathWithin(pathname, item.href);
          return (
            <li key={item.href}>
              <TruncatedTooltip content={item.label} side="right">
                <AppLink
                  href={item.href}
                  newTabTitle={item.label}
                  draggable={false}
                  aria-label={item.label}
                  aria-current={active ? "page" : undefined}
                  className="group relative flex size-12 flex-col items-center justify-center gap-1 rounded-rail-item text-rail-item transition-colors outline-none hover:bg-rail-item-hover hover:text-rail-item-active-foreground focus-visible:outline-2 focus-visible:outline-solid focus-visible:outline-ring aria-[current=page]:bg-rail-item-active aria-[current=page]:font-medium aria-[current=page]:text-rail-item-active-foreground"
                >
                  <Icon className="size-5" aria-hidden />
                  <span className="max-w-full truncate px-0.5 text-micro leading-[14px]">
                    {item.label}
                  </span>
                </AppLink>
              </TruncatedTooltip>
            </li>
          );
        })}
      </ul>
      <div className="mt-auto flex flex-col items-center gap-1 pt-2">
        <AccountMenu />
      </div>
    </nav>
  );
}

/**
 * Simple-mode bottom navigation bar below `md`: places Home, My tasks, and
 * the account menu along the bottom edge on narrow/phone viewports.
 */
export function SimpleBottomNav({ className }: { className?: string }) {
  const { t } = useT("layout");
  const { pathname } = useNavigation();
  const items = useSimpleNavItems();

  return (
    <nav
      aria-label={t(($) => $.rail.label)}
      data-slot="simple-bottom-nav"
      data-testid="simple-bottom-nav"
      className={cn(
        "flex h-14 shrink-0 items-center justify-around gap-1 border-t border-surface-border bg-app-shell px-2 md:hidden",
        className,
      )}
    >
      {items.map((item) => {
        const Icon = routeIconForPath(item.href);
        const active = isPathWithin(pathname, item.href);
        return (
          <AppLink
            key={item.href}
            href={item.href}
            newTabTitle={item.label}
            draggable={false}
            aria-label={item.label}
            aria-current={active ? "page" : undefined}
            className="flex min-w-0 flex-1 flex-col items-center justify-center gap-0.5 rounded-lg py-1 text-muted-foreground transition-colors outline-none hover:text-foreground focus-visible:outline-2 focus-visible:outline-solid focus-visible:outline-ring aria-[current=page]:font-medium aria-[current=page]:text-foreground"
          >
            <Icon className="size-5" aria-hidden />
            <span className="max-w-full truncate px-1 text-caption leading-tight">
              {item.label}
            </span>
          </AppLink>
        );
      })}
      <div className="flex shrink-0 items-center justify-center px-1">
        <AccountMenu side="top" align="end" />
      </div>
    </nav>
  );
}
