"use client";

import { Suspense, useCallback, useRef, useState } from "react";
import { useSearchParams } from "next/navigation";
import { sanitizeNextUrl, useAuthStore } from "@delegora/core/auth";
import { useConfigStore } from "@delegora/core/config";
import { api } from "@delegora/core/api";
import { DelegoraIcon } from "@delegora/ui/components/common/delegora-icon";
import {
  Card,
  CardHeader,
  CardTitle,
  CardDescription,
  CardContent,
} from "@delegora/ui/components/ui/card";
import { Button } from "@delegora/ui/components/ui/button";
import { Loader2 } from "@delegora/ui/icons";
import { CliCallbackError } from "@/features/auth/cli-callback-error";
import { setLoggedInCookie } from "@/features/auth/auth-cookie";
import {
  useArrivalAuthRedirect,
  usePostAuthSuccess,
} from "@/features/auth/post-auth-redirect";
import {
  AUTH_BACKDROP_CLASS,
  LoginPage,
  validateCliCallback,
  buildDesktopCallbackUrl,
  type GoogleOAuthStateMetadata,
} from "@delegora/views/auth";
import { useT } from "@delegora/views/i18n";

function LoginPageContent() {
  const { t } = useT("auth");
  const googleClientId = useConfigStore((state) => state.googleClientId);
  const allowPrivateCliCallback = useConfigStore(
    (state) => state.allowPrivateCliCallback,
  );
  const configStatus = useConfigStore((state) => state.configStatus);
  const user = useAuthStore((s) => s.user);
  const searchParams = useSearchParams();

  const cliCallbackRaw = searchParams.get("cli_callback");
  const cliState = searchParams.get("cli_state") || "";
  const isValidCliCallback =
    cliCallbackRaw !== null &&
    validateCliCallback(cliCallbackRaw, {
      allowPrivateIps: allowPrivateCliCallback,
    });
  const awaitingPrivateCliConfig =
    cliCallbackRaw !== null &&
    !isValidCliCallback &&
    (configStatus === "idle" || configStatus === "loading") &&
    validateCliCallback(cliCallbackRaw, { allowPrivateIps: true });
  const invalidCliCallback =
    cliCallbackRaw !== null && !isValidCliCallback && !awaitingPrivateCliConfig;
  const platform = searchParams.get("platform");
  const desktopNonce = searchParams.get("desktop_nonce") || "";
  const isDesktopHandoff = platform === "desktop" && cliCallbackRaw === null;
  const nextUrl = sanitizeNextUrl(searchParams.get("next"));

  const [desktopToken, setDesktopToken] = useState<string | null>(null);
  const [desktopError, setDesktopError] = useState("");
  const desktopHandoffStartedRef = useRef(false);

  const handleAlreadyAuthenticated = useCallback(() => {
    if (!isDesktopHandoff) return false;
    if (desktopHandoffStartedRef.current) return true;
    desktopHandoffStartedRef.current = true;
    api
      .issueCliToken()
      .then(({ token }) => {
        setDesktopToken(token);
        window.location.href = buildDesktopCallbackUrl(token, desktopNonce);
      })
      .catch((err) => {
        setDesktopError(
          err instanceof Error
            ? err.message
            : t(($) => $.web.desktop_handoff.prepare_failed),
        );
      });
    return true;
  }, [desktopNonce, isDesktopHandoff, t]);

  useArrivalAuthRedirect({
    nextUrl,
    skipRedirect: cliCallbackRaw !== null,
    onAlreadyAuthenticated: handleAlreadyAuthenticated,
  });

  const handleSuccess = usePostAuthSuccess(nextUrl, {
    disabled: isDesktopHandoff,
  });

  const googleStatePayload: GoogleOAuthStateMetadata = {
    ...(platform === "desktop" ? { platform: "desktop" as const } : {}),
    ...(platform === "desktop" && desktopNonce ? { desktopNonce } : {}),
    ...(nextUrl ? { next: nextUrl } : {}),
    ...(cliCallbackRaw && isValidCliCallback
      ? { cliCallback: cliCallbackRaw }
      : {}),
    ...(cliCallbackRaw && isValidCliCallback && cliState
      ? { cliState }
      : {}),
  };

  if (awaitingPrivateCliConfig) {
    return (
      <div className={AUTH_BACKDROP_CLASS}>
        <Card className="w-full max-w-sm shadow-sm">
          <CardContent className="flex justify-center py-8">
            <Loader2 className="h-6 w-6 animate-spin text-muted-foreground" />
          </CardContent>
        </Card>
      </div>
    );
  }

  if (invalidCliCallback) return <CliCallbackError />;

  if (isDesktopHandoff && user) {
    if (desktopError) {
      return (
        <div className={AUTH_BACKDROP_CLASS}>
          <Card className="w-full max-w-sm shadow-sm">
            <CardHeader className="text-center">
              <CardTitle className="text-display-sm">
                {t(($) => $.web.desktop_handoff.failed_title)}
              </CardTitle>
              <CardDescription>{desktopError}</CardDescription>
            </CardHeader>
          </Card>
        </div>
      );
    }
    return (
      <div className={AUTH_BACKDROP_CLASS}>
        <Card className="w-full max-w-sm shadow-sm">
          <CardHeader className="text-center">
            <CardTitle className="text-display-sm">
              {t(($) => $.web.desktop_handoff.opening_title)}
            </CardTitle>
            <CardDescription>
              {desktopToken
                ? t(($) => $.web.desktop_handoff.opening_description)
                : t(($) => $.web.desktop_handoff.preparing)}
            </CardDescription>
          </CardHeader>
          <CardContent className="flex justify-center">
            {desktopToken ? (
              <Button
                variant="outline"
                onClick={() => {
                  window.location.href = buildDesktopCallbackUrl(
                    desktopToken,
                    desktopNonce,
                  );
                }}
              >
                {t(($) => $.web.desktop_handoff.open_button)}
              </Button>
            ) : (
              <Loader2 className="h-6 w-6 animate-spin text-muted-foreground" />
            )}
          </CardContent>
        </Card>
      </div>
    );
  }

  return (
    <LoginPage
      logo={
        <DelegoraIcon mode="intro" size={48} title={t(($) => $.common.brand)} />
      }
      ssoEnabled
      onSuccess={handleSuccess}
      google={
        googleClientId
          ? {
              clientId: googleClientId,
              redirectUri: `${window.location.origin}/auth/callback`,
              statePayload: googleStatePayload,
            }
          : undefined
      }
      cliCallback={
        cliCallbackRaw && isValidCliCallback
          ? { url: cliCallbackRaw, state: cliState }
          : undefined
      }
      onTokenObtained={setLoggedInCookie}
    />
  );
}

export default function Page() {
  return (
    <Suspense fallback={null}>
      <LoginPageContent />
    </Suspense>
  );
}
