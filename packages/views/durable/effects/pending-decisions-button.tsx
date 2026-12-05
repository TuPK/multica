"use client";

import { useState } from "react";
import { useIntents } from "@delegora/core/durable/intents";
import { useWorkspaceId } from "@delegora/core/hooks";
import { Dialog, DialogContent, DialogHeader, DialogTitle } from "@delegora/ui/components/ui/dialog";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from "@delegora/ui/components/ui/dropdown-menu";
import { cn } from "@delegora/ui/lib/utils";
import { useT } from "../../i18n";
import { BOTTOM_BAR_ITEM_CLASS } from "../../layout/bottom-bar-styles";
import { IntentCard } from "./intent-card";
import { useEffectsEnabled } from "./use-effects-enabled";

/**
 * The count of decisions waiting for a person, in the bottom bar beside Ask Delegora. Its list
 * opens on click; choosing an item opens that decision's details to approve or reject it.
 * Renders nothing while durable effects is off or no decision waits.
 */
export function PendingDecisionsButton() {
  const enabled = useEffectsEnabled();
  if (!enabled) return null;
  return <PendingDecisionsMenu />;
}

function PendingDecisionsMenu() {
  const { t } = useT("durable");
  const wsId = useWorkspaceId();
  const intents = useIntents(wsId, "pending");
  const [detailId, setDetailId] = useState<string | null>(null);
  const pending = intents.data ?? [];
  if (pending.length === 0) return null;

  const detail = pending.find((intent) => intent.id === detailId) ?? null;
  const label = t(($) => $.bar.waiting, { count: pending.length });

  return (
    <>
      <DropdownMenu>
        <DropdownMenuTrigger aria-label={label} className={cn(BOTTOM_BAR_ITEM_CLASS, "text-foreground")}>
          <span aria-hidden className="size-2 shrink-0 rounded-full bg-warning" />
          {label}
        </DropdownMenuTrigger>
        <DropdownMenuContent align="end" side="top" sideOffset={8} className="max-w-80 min-w-56">
          {pending.map((intent) => (
            <DropdownMenuItem key={intent.id} onClick={() => setDetailId(intent.id)}>
              <span className="min-w-0 truncate">{intent.preview.title || intent.target}</span>
              <span className="shrink-0 text-caption text-muted-foreground">
                {t(($) => $.intent.kind[intent.preview.kind])}
              </span>
            </DropdownMenuItem>
          ))}
        </DropdownMenuContent>
      </DropdownMenu>
      <Dialog
        open={detail !== null}
        onOpenChange={(next) => {
          if (!next) setDetailId(null);
        }}
      >
        <DialogContent className="max-h-[85vh] overflow-y-auto sm:max-w-xl">
          <DialogHeader>
            <DialogTitle>{t(($) => $.intent.title)}</DialogTitle>
          </DialogHeader>
          {detail && <IntentCard intent={detail} onDecided={() => setDetailId(null)} />}
        </DialogContent>
      </Dialog>
    </>
  );
}
