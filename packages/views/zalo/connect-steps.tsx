"use client";

import { useState } from "react";
import { useQueryClient } from "@tanstack/react-query";
import { toast } from "sonner";
import { api } from "@delegora/core/api";
import { zaloKeys } from "@delegora/core/zalo";
import { Button } from "@delegora/ui/components/ui/button";
import { DialogFooter } from "@delegora/ui/components/ui/dialog";
import { Input } from "@delegora/ui/components/ui/input";
import { Label } from "@delegora/ui/components/ui/label";
import { CheckCircle2 } from "@delegora/ui/icons";
import { useT } from "../i18n";

export function ZaloConnectSteps({
  wsId,
  agentId,
  onClose,
  onBusyChange,
}: {
  wsId: string;
  agentId: string;
  onClose: () => void;
  onBusyChange?: (busy: boolean) => void;
}) {
  const { t } = useT("common");
  const qc = useQueryClient();
  const [botToken, setBotToken] = useState("");
  const [submitting, setSubmitting] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [connectedBotName, setConnectedBotName] = useState<string | null>(null);
  const [installed, setInstalled] = useState(false);

  const [linkToken, setLinkToken] = useState("");
  const [linking, setLinking] = useState(false);
  const [linkError, setLinkError] = useState<string | null>(null);
  const [linked, setLinked] = useState(false);

  const handleInstall = async (event: React.FormEvent) => {
    event.preventDefault();
    const trimmed = botToken.trim();
    if (!trimmed || submitting) return;
    setSubmitting(true);
    onBusyChange?.(true);
    setError(null);
    try {
      const installation = await api.registerZaloBot(wsId, agentId, {
        bot_token: trimmed,
      });
      if (!installation.id || installation.status !== "active") {
        throw new Error(t(($) => $.zalo_connect.connect_failed));
      }
      await qc.invalidateQueries({ queryKey: zaloKeys.installations(wsId) });
      toast.success(t(($) => $.zalo_connect.connect_success));
      setConnectedBotName(installation.bot_name || null);
      setInstalled(true);
    } catch (reason) {
      setError(
        reason instanceof Error && reason.message
          ? reason.message
          : t(($) => $.zalo_connect.connect_failed),
      );
    } finally {
      setSubmitting(false);
      onBusyChange?.(false);
    }
  };

  const handleRedeem = async (event: React.FormEvent) => {
    event.preventDefault();
    const trimmed = linkToken.trim();
    if (!trimmed || linking) return;
    setLinking(true);
    onBusyChange?.(true);
    setLinkError(null);
    try {
      const resp = await api.redeemZaloBindingToken(trimmed);
      if (!resp.workspace_id || !resp.installation_id || !resp.zalo_user_id) {
        throw new Error(t(($) => $.zalo_connect.link_failed));
      }
      await qc.invalidateQueries({
        queryKey: zaloKeys.jobNoticePreference(wsId),
      });
      setLinked(true);
      toast.success(t(($) => $.zalo_connect.link_done));
    } catch (reason) {
      setLinkError(
        reason instanceof Error && reason.message
          ? reason.message
          : t(($) => $.zalo_connect.link_failed),
      );
    } finally {
      setLinking(false);
      onBusyChange?.(false);
    }
  };

  return (
    <div className="flex min-w-0 flex-col gap-4">
      <section
        data-testid="zalo-step-1"
        className="flex min-w-0 flex-col gap-1 rounded-lg border border-surface-border bg-surface p-3"
      >
        <h3 className="text-body font-medium text-foreground">
          {t(($) => $.zalo_connect.step_1_title)}
        </h3>
        <p className="text-caption text-muted-foreground break-words">
          {t(($) => $.zalo_connect.step_1_description)}
        </p>
      </section>

      <section
        data-testid="zalo-step-2"
        className="flex min-w-0 flex-col gap-3 rounded-lg border border-surface-border bg-surface p-3"
      >
        <h3 className="text-body font-medium text-foreground">
          {t(($) => $.zalo_connect.step_2_title)}
        </h3>
        <form onSubmit={handleInstall} className="grid min-w-0 gap-3" aria-busy={submitting}>
          <div className="space-y-1.5">
            <Label htmlFor="zalo-bot-token">
              {t(($) => $.zalo_connect.bot_token_label)}
            </Label>
            <Input
              id="zalo-bot-token"
              type="password"
              autoComplete="off"
              spellCheck={false}
              required
              disabled={submitting || installed}
              placeholder={t(($) => $.zalo_connect.bot_token_placeholder)}
              value={botToken}
              onChange={(event) => setBotToken(event.target.value)}
            />
          </div>
          {error ? (
            <p role="alert" className="text-caption text-destructive break-words">
              {error}
            </p>
          ) : null}
          <p
            data-testid="zalo-infrastructure-notice"
            className="text-caption text-muted-foreground break-words"
          >
            {t(($) => $.zalo_connect.infrastructure_notice)}
          </p>
          {!installed ? (
            <div className="flex flex-wrap justify-end gap-2">
              <Button
                type="submit"
                disabled={submitting || !botToken.trim()}
              >
                {submitting
                  ? t(($) => $.zalo_connect.connecting)
                  : t(($) => $.zalo_connect.connect_action)}
              </Button>
            </div>
          ) : (
            <p className="flex items-center gap-1.5 text-caption font-medium text-foreground">
              <CheckCircle2 className="size-4 shrink-0" aria-hidden="true" />
              <span>{t(($) => $.zalo_connect.connect_success)}</span>
            </p>
          )}
        </form>
      </section>

      <section
        data-testid="zalo-step-3"
        className="flex min-w-0 flex-col gap-3 rounded-lg border border-surface-border bg-surface p-3"
      >
        <h3 className="text-body font-medium text-foreground">
          {t(($) => $.zalo_connect.step_3_title)}
        </h3>
        {installed && connectedBotName ? (
          <p className="text-caption font-medium text-foreground break-words">
            {t(($) => $.zalo_connect.step_3_connected_bot, {
              name: connectedBotName,
            })}
          </p>
        ) : null}
        <p className="text-caption text-muted-foreground break-words">
          {t(($) => $.zalo_connect.step_3_description)}
        </p>
        {installed && !linked ? (
          <form onSubmit={handleRedeem} className="grid min-w-0 gap-2" aria-busy={linking}>
            <div className="space-y-1.5">
              <Label htmlFor="zalo-link-token">
                {t(($) => $.zalo_connect.link_token_label)}
              </Label>
              <Input
                id="zalo-link-token"
                type="text"
                autoComplete="off"
                spellCheck={false}
                disabled={linking}
                placeholder={t(($) => $.zalo_connect.link_token_placeholder)}
                value={linkToken}
                onChange={(event) => setLinkToken(event.target.value)}
              />
            </div>
            {linkError ? (
              <p role="alert" className="text-caption text-destructive break-words">
                {linkError}
              </p>
            ) : null}
            <div className="flex flex-wrap justify-end gap-2">
              <Button
                type="submit"
                size="sm"
                variant="outline"
                disabled={linking || !linkToken.trim()}
              >
                {linking
                  ? t(($) => $.zalo_connect.linking)
                  : t(($) => $.zalo_connect.link_action)}
              </Button>
            </div>
          </form>
        ) : linked ? (
          <p className="flex items-center gap-1.5 text-caption font-medium text-foreground">
            <CheckCircle2 className="size-4 shrink-0" aria-hidden="true" />
            <span>{t(($) => $.zalo_connect.link_done)}</span>
          </p>
        ) : null}
      </section>

      <DialogFooter>
        <Button
          type="button"
          variant="outline"
          disabled={submitting || linking}
          onClick={onClose}
        >
          {t(($) => $.zalo_connect.close)}
        </Button>
      </DialogFooter>
    </div>
  );
}
