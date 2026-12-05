"use client";

import { useState } from "react";
import { useIntents } from "@delegora/core/durable/intents";
import { useWorkspaceId } from "@delegora/core/hooks";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from "@delegora/ui/components/ui/dropdown-menu";
import { cn } from "@delegora/ui/lib/utils";
import { useT } from "../../i18n";
import { BOTTOM_BAR_ITEM_CLASS } from "../../layout/bottom-bar-styles";
import { IntentDetailDialog } from "./intent-detail-dialog";
import { useEffectsEnabled } from "./use-effects-enabled";

/**
 * The history of the workspace's intents with their states, in the bottom bar beside Ask Delegora.
 * Its list opens on click; choosing an item opens that intent's details. Renders nothing while
 * durable effects is off.
 */
export function IntentHistoryButton() {
  const enabled = useEffectsEnabled();
  if (!enabled) return null;
  return <IntentHistoryMenu />;
}

function IntentHistoryMenu() {
  const { t } = useT("durable");
  const wsId = useWorkspaceId();
  const intents = useIntents(wsId, "");
  const [detailId, setDetailId] = useState<string | null>(null);
  const all = intents.data ?? [];
  const detail = all.find((intent) => intent.id === detailId) ?? null;

  return (
    <>
      <DropdownMenu>
        <DropdownMenuTrigger className={cn(BOTTOM_BAR_ITEM_CLASS)}>{t(($) => $.bar.history)}</DropdownMenuTrigger>
        <DropdownMenuContent align="end" side="top" sideOffset={8} className="max-h-96 max-w-80 min-w-56 overflow-y-auto">
          {intents.isSuccess && all.length === 0 && (
            <DropdownMenuItem disabled>{t(($) => $.bar.history_empty)}</DropdownMenuItem>
          )}
          {all.map((intent) => (
            <DropdownMenuItem key={intent.id} onClick={() => setDetailId(intent.id)}>
              <span className="min-w-0 truncate">{intent.preview.title || intent.target}</span>
              <span className="shrink-0 text-caption text-muted-foreground">
                {t(($) => $.intent.state[intent.state])}
              </span>
            </DropdownMenuItem>
          ))}
        </DropdownMenuContent>
      </DropdownMenu>
      <IntentDetailDialog intent={detail} onClose={() => setDetailId(null)} />
    </>
  );
}
