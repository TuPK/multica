"use client";

import type { ReactNode } from "react";
import type { IconComponent } from "@delegora/ui/icons";
import { cn } from "@delegora/ui/lib/utils";

/**
 * Compact status or origin pill shared between workflow list cards and the
 * workflow detail drawer. Keeps AA contrast across light and dark themes.
 */
export function WorkflowStatusPill({
  tone = "neutral",
  dot = false,
  icon: Icon,
  children,
  className,
}: {
  tone?: "brand" | "neutral";
  dot?: boolean;
  icon?: IconComponent;
  children: ReactNode;
  className?: string;
}) {
  return (
    <span
      className={cn(
        "inline-flex w-fit max-w-full items-center gap-1.5 rounded-md border px-2 py-0.5 text-caption font-medium",
        tone === "brand" && "border-brand/25 bg-brand/10 text-brand",
        tone === "neutral" && "border-surface-border bg-muted/60 text-muted-foreground",
        className,
      )}
    >
      {dot ? (
        <span
          aria-hidden="true"
          className={cn(
            "size-1.5 shrink-0 rounded-full",
            tone === "brand" ? "bg-brand" : "bg-muted-foreground",
          )}
        />
      ) : null}
      {Icon ? <Icon aria-hidden="true" className="size-3 shrink-0" /> : null}
      <span className="min-w-0 break-words">{children}</span>
    </span>
  );
}
