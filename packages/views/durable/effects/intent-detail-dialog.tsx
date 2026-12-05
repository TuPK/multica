"use client";

import type { Intent } from "@delegora/core/durable/intents";
import { Dialog, DialogContent, DialogHeader, DialogTitle } from "@delegora/ui/components/ui/dialog";
import { useTimeAgo } from "../../i18n/use-time-ago";
import { useT } from "../../i18n";
import { IntentCard } from "./intent-card";
import { IntentPreview } from "./intent-preview";

/**
 * The details of one intent in a popup. A waiting intent opens as its decision card, to approve
 * or reject it. A decided one is read only: what was decided, and the note that came with it.
 */
export function IntentDetailDialog({ intent, onClose }: { intent: Intent | null; onClose: () => void }) {
  const { t } = useT("durable");
  return (
    <Dialog
      open={intent !== null}
      onOpenChange={(next) => {
        if (!next) onClose();
      }}
    >
      <DialogContent className="max-h-[85vh] overflow-y-auto sm:max-w-xl">
        {intent && (
          <>
            <DialogHeader>
              <DialogTitle>{t(($) => $.intent.state[intent.state])}</DialogTitle>
            </DialogHeader>
            {intent.state === "pending" ? (
              <IntentCard intent={intent} onDecided={onClose} />
            ) : (
              <IntentReadOnly intent={intent} />
            )}
          </>
        )}
      </DialogContent>
    </Dialog>
  );
}

function IntentReadOnly({ intent }: { intent: Intent }) {
  const { t } = useT("durable");
  const timeAgo = useTimeAgo();
  return (
    <article className="flex flex-col gap-3 rounded-lg border bg-card p-4">
      <header className="flex flex-wrap items-center gap-x-2 gap-y-1 text-caption text-muted-foreground">
        <span>{t(($) => $.intent.kind[intent.preview.kind])}</span>
        <span aria-hidden>·</span>
        <span>{t(($) => $.intent.effect_class[intent.effect_class])}</span>
        <span aria-hidden>·</span>
        <span>{t(($) => $.intent.source[intent.source])}</span>
      </header>

      <IntentPreview intent={intent} />

      {intent.rationale ? (
        <div className="rounded-md bg-muted/50 px-3 py-2 text-caption">
          <p className="text-muted-foreground">{t(($) => $.intent.rationale)}</p>
          <p className="mt-0.5 whitespace-pre-wrap break-words text-foreground">{intent.rationale}</p>
        </div>
      ) : null}

      {intent.decision_note ? (
        <div className="rounded-md bg-muted/50 px-3 py-2 text-caption">
          <p className="text-muted-foreground">{t(($) => $.intent.decision_note)}</p>
          <p className="mt-0.5 whitespace-pre-wrap break-words text-foreground">{intent.decision_note}</p>
        </div>
      ) : null}

      <p className="text-caption text-muted-foreground">
        {t(($) => $.intent.created, { when: timeAgo(intent.created_at) })}
      </p>
    </article>
  );
}
