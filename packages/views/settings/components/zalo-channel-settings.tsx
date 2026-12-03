"use client";

import { useQuery } from "@tanstack/react-query";
import { toast } from "sonner";
import {
  useUpdateZaloJobNoticePreference,
  zaloJobNoticePreferenceOptions,
} from "@delegora/core/zalo";
import { Button } from "@delegora/ui/components/ui/button";
import { Switch } from "@delegora/ui/components/ui/switch";
import { AlertCircle } from "@delegora/ui/icons";
import { useT } from "../../i18n";
import { SettingsCard, SettingsRow, SettingsSection } from "./settings-layout";
import type { ChannelConnection } from "./use-messaging-channels";

export interface ZaloChannelSettingsProps {
  wsId: string;
  zaloEnabled: boolean;
  connections: ChannelConnection[];
  canConnect: boolean;
  onOpenConnect: () => void;
}

export function ZaloChannelSettings({
  wsId,
  zaloEnabled,
  connections,
  canConnect,
  onOpenConnect,
}: ZaloChannelSettingsProps) {
  const { t } = useT("settings");
  const prefQuery = useQuery(
    zaloJobNoticePreferenceOptions(wsId, !!wsId && zaloEnabled),
  );
  const mutation = useUpdateZaloJobNoticePreference(wsId);

  if (!zaloEnabled) return null;

  const zaloConnections = connections.filter(
    (entry): entry is Extract<ChannelConnection, { channel: "zalo" }> =>
      entry.channel === "zalo",
  );
  const erroredInstallation = zaloConnections.find(
    (entry) => entry.installation.delivery_state === "error",
  )?.installation;

  const pref = prefQuery.data;

  const updatePreference = (next: {
    enabled: boolean;
    include_summary: boolean;
  }) => {
    void mutation.mutateAsync(next).catch((error) => {
      toast.error(
        error instanceof Error && error.message
          ? error.message
          : t(($) => $.zalo.job_notice_save_failed),
      );
    });
  };

  return (
    <SettingsSection title={t(($) => $.zalo.job_notice_title)}>
      <SettingsCard>
        {erroredInstallation ? (
          <div
            role="alert"
            className="flex min-w-0 items-start gap-2.5 px-4 py-3.5 text-caption text-destructive"
          >
            <AlertCircle className="mt-0.5 size-4 shrink-0" aria-hidden="true" />
            <div className="min-w-0 flex-1 space-y-0.5">
              <p className="font-medium">
                {t(($) => $.zalo.delivery_error_title)}
              </p>
              <p className="break-words text-muted-foreground">
                {erroredInstallation.last_delivery_error ||
                  t(($) => $.zalo.delivery_error_fallback)}
              </p>
            </div>
          </div>
        ) : null}

        {prefQuery.isPending ? (
          <div className="px-4 py-3.5 text-caption text-muted-foreground">
            {t(($) => $.integrations.status_loading)}
          </div>
        ) : prefQuery.isError ? (
          <div className="flex flex-wrap items-center justify-between gap-2 px-4 py-3.5">
            <span role="alert" className="text-caption text-muted-foreground">
              {t(($) => $.integrations.status_unknown)}
            </span>
            <Button
              size="xs"
              variant="outline"
              onClick={() => void prefQuery.refetch()}
            >
              {t(($) => $.lark.install_retry)}
            </Button>
          </div>
        ) : pref?.linked ? (
          <>
            <SettingsRow
              anchor="zalo-job-notice-enabled"
              label={t(($) => $.zalo.job_notice_enabled_label)}
            >
              <Switch
                checked={pref.enabled}
                disabled={mutation.isPending}
                onCheckedChange={(checked) =>
                  updatePreference({
                    enabled: checked,
                    include_summary: pref.include_summary,
                  })
                }
                aria-label={t(($) => $.zalo.job_notice_enabled_label)}
              />
            </SettingsRow>
            <SettingsRow
              anchor="zalo-job-notice-summary"
              label={t(($) => $.zalo.job_notice_summary_label)}
              description={t(($) => $.zalo.job_notice_summary_description)}
            >
              <Switch
                checked={pref.include_summary}
                disabled={!pref.enabled || mutation.isPending}
                onCheckedChange={(checked) =>
                  updatePreference({
                    enabled: pref.enabled,
                    include_summary: checked,
                  })
                }
                aria-label={t(($) => $.zalo.job_notice_summary_label)}
              />
            </SettingsRow>
          </>
        ) : (
          <SettingsRow
            anchor="zalo-connect"
            label={t(($) => $.zalo.not_linked_label)}
          >
            <Button
              size="sm"
              variant="outline"
              disabled={!canConnect}
              onClick={onOpenConnect}
            >
              {t(($) => $.zalo.connect_action)}
            </Button>
          </SettingsRow>
        )}
      </SettingsCard>
    </SettingsSection>
  );
}
