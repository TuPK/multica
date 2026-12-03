"use client";

import { useEffect, useState } from "react";
import { Card, CardContent } from "@delegora/ui/components/ui/card";
import { Button } from "@delegora/ui/components/ui/button";
import { api } from "@delegora/core/api";
import { useAuthStore } from "@delegora/core/auth";
import { useFeatureEnabled } from "@delegora/core/config";
import { ZALO_CHANNEL_FLAG } from "@delegora/core/feature-flags";
import { useNavigation } from "../navigation";
import { useT } from "../i18n";

type RedeemState =
  | { kind: "idle" }
  | { kind: "redeeming" }
  | { kind: "done"; workspaceId: string; installationId: string }
  | { kind: "needs-auth" }
  | { kind: "error"; reason: string };

/**
 * ZaloBindPage is the destination of the bot's one-time "link your account"
 * URL (`/zalo/bind?token=<raw>`). Auth is required before redeeming: the
 * redeemer's Delegora identity comes from the session, never the token.
 */
export function ZaloBindPage({ token }: { token: string | null }) {
  const { t } = useT("common");
  const zaloEnabled = useFeatureEnabled(ZALO_CHANNEL_FLAG, false);
  const user = useAuthStore((s) => s.user);
  const isAuthLoading = useAuthStore((s) => s.isLoading);
  const navigation = useNavigation();
  const [state, setState] = useState<RedeemState>({ kind: "idle" });

  useEffect(() => {
    if (!zaloEnabled) return;
    if (!token) {
      setState({ kind: "error", reason: "missing_token" });
      return;
    }
    if (isAuthLoading) return;
    if (!user) {
      setState({ kind: "needs-auth" });
      return;
    }
    if (state.kind !== "idle" && state.kind !== "needs-auth") return;
    setState({ kind: "redeeming" });
    (async () => {
      try {
        const resp = await api.redeemZaloBindingToken(token);
        if (!resp.workspace_id || !resp.installation_id || !resp.zalo_user_id) {
          throw new Error("Zalo binding returned a malformed response");
        }
        setState({
          kind: "done",
          workspaceId: resp.workspace_id,
          installationId: resp.installation_id,
        });
      } catch (e) {
        setState({ kind: "error", reason: redemptionFailureReason(e) });
      }
    })();
  }, [zaloEnabled, token, user, isAuthLoading, state.kind]);

  if (!zaloEnabled) {
    return (
      <div className="mx-auto flex min-h-screen w-full max-w-md flex-col items-center justify-center p-4 sm:p-6">
        <Card className="w-full">
          <CardContent className="space-y-3">
            <h1 className="text-title font-semibold">{t(($) => $.zalo_bind.page_title)}</h1>
            <p className="text-body text-muted-foreground">{t(($) => $.zalo_bind.unavailable)}</p>
          </CardContent>
        </Card>
      </div>
    );
  }

  return (
    <div className="mx-auto flex min-h-screen w-full max-w-md flex-col items-center justify-center p-4 sm:p-6">
      <Card className="w-full">
        <CardContent className="space-y-4">
          <h1 className="text-title font-semibold">{t(($) => $.zalo_bind.page_title)}</h1>
          {state.kind === "idle" || state.kind === "redeeming" ? (
            <p className="text-body text-muted-foreground">{t(($) => $.zalo_bind.redeeming)}</p>
          ) : state.kind === "needs-auth" ? (
            <>
              <p className="text-body text-muted-foreground">
                {t(($) => $.zalo_bind.needs_auth_description)}
              </p>
              <Button
                size="sm"
                onClick={() =>
                  navigation.push(
                    `/login?next=${encodeURIComponent(
                      `/zalo/bind?token=${encodeURIComponent(token ?? "")}`,
                    )}`,
                  )
                }
              >
                {t(($) => $.zalo_bind.sign_in)}
              </Button>
            </>
          ) : state.kind === "done" ? (
            <>
              <p className="text-body font-medium">{t(($) => $.zalo_bind.done_title)}</p>
              <p className="text-caption text-muted-foreground">
                {t(($) => $.zalo_bind.done_description)}
              </p>
            </>
          ) : (
            <>
              <p className="text-body font-medium">{t(($) => $.zalo_bind.error_title)}</p>
              <p className="text-caption text-muted-foreground">
                {(() => {
                  switch (state.reason) {
                    case "missing_token":
                      return t(($) => $.zalo_bind.error_missing_token);
                    case "expired":
                      return t(($) => $.zalo_bind.error_expired);
                    case "already_bound":
                      return t(($) => $.zalo_bind.error_already_bound);
                    case "not_member":
                      return t(($) => $.zalo_bind.error_not_member);
                    default:
                      return t(($) => $.zalo_bind.error_unknown);
                  }
                })()}
              </p>
              <p className="text-micro text-muted-foreground">
                {t(($) => $.zalo_bind.error_admin_hint)}
              </p>
            </>
          )}
        </CardContent>
      </Card>
    </div>
  );
}

function redemptionFailureReason(err: unknown): string {
  const msg = err instanceof Error ? err.message : "";
  const lower = msg.toLowerCase();
  if (lower.includes("invalid") || lower.includes("expired") || lower.includes("410")) {
    return "expired";
  }
  if (
    lower.includes("already linked") ||
    lower.includes("already bound") ||
    lower.includes("409")
  ) {
    return "already_bound";
  }
  if (lower.includes("workspace member") || lower.includes("403")) {
    return "not_member";
  }
  return "unknown";
}
