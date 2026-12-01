"use client";

import { useState, useEffect, useCallback, useRef, type ReactNode } from "react";
import {
  CardHeader,
  CardTitle,
  CardDescription,
  CardContent,
  CardFooter,
} from "@delegora/ui/components/ui/card";
import { Alert, AlertDescription } from "@delegora/ui/components/ui/alert";
import { Input } from "@delegora/ui/components/ui/input";
import { Button } from "@delegora/ui/components/ui/button";
import { Label } from "@delegora/ui/components/ui/label";
import { useAuthStore } from "@delegora/core/auth";
import { paths } from "@delegora/core/paths";
import { api } from "@delegora/core/api";
import type { User } from "@delegora/core/types";
import { openExternal } from "../platform";
import {
  validateCliCallback,
  formatCliCallbackHost,
  redirectToCliCallback,
} from "./cli-callback";
import { CliAuthorizeCard } from "./cli-authorize-card";
import {
  AuthErrorWithLink,
  AuthGoogleButton,
  AuthWaitingCard,
  AuthScreenShell,
  AuthSwitchLink,
  DefaultAuthLogo,
  MfaStepCard,
  VerifyCodeStepCard,
  startGoogleOAuthLogin,
  useEmailOtpFlow,
  type CliCallbackConfig,
  type GoogleAuthConfig,
} from "./email-auth-parts";

export { validateCliCallback, formatCliCallbackHost, redirectToCliCallback };

interface LoginPageProps {
  /** Logo element rendered above the title; defaults to the Delegora mark. */
  logo?: ReactNode;
  /** Called after successful login. The workspace list is seeded into React
   *  Query before this fires, so the caller can compute a destination URL. */
  onSuccess: () => void;
  /** Google OAuth config. Omit to disable Google login. */
  google?: GoogleAuthConfig;
  /** CLI callback config for authorizing CLI tools. */
  cliCallback?: CliCallbackConfig;
  /** Called after a token is obtained (e.g. to set cookies). */
  onTokenObtained?: () => void;
  /** Override Google login handler (e.g. desktop opens browser externally). When provided, renders the Google button even if `google` config is omitted. */
  onGoogleLogin?: () => void;
  /** Optional slot rendered at the bottom of the sign-in card. */
  extra?: ReactNode;
  /** Whether workspace SSO discovery is enabled on the email step (web only). */
  ssoEnabled?: boolean;
  /** Optional handler to switch inline to sign-up (e.g. Desktop). */
  onSignupClick?: () => void;
  /** Route for the sign-up link when using standard link navigation. */
  signupHref?: string;
}

export function LoginPage({
  logo = <DefaultAuthLogo />,
  onSuccess,
  google,
  cliCallback,
  onTokenObtained,
  onGoogleLogin,
  extra,
  ssoEnabled = false,
  onSignupClick,
  signupHref = paths.signup(),
}: LoginPageProps) {
  const [existingUser, setExistingUser] = useState<User | null>(null);
  // Tracks how the existing session was detected so handleCliAuthorize uses the matching
  // token source (cookie -> issueCliToken, localStorage -> stored token,
  // verified -> freshly verified OTP token awaiting explicit CLI confirmation).
  const authSourceRef = useRef<"cookie" | "localStorage" | "verified">("cookie");
  const pendingCliTokenRef = useRef<string | null>(null);
  // The last session ended because the server rejected its credential, not
  // because the user asked to leave.
  const sessionExpired = useAuthStore((state) => state.expired);
  const accessNotAllowed = useAuthStore((state) => state.accessNotAllowed);

  const handleCliToken = useCallback(
    (token: string, user: User) => {
      localStorage.setItem("delegora_token", token);
      api.setToken(token);
      onTokenObtained?.();
      pendingCliTokenRef.current = token;
      authSourceRef.current = "verified";
      setExistingUser(user);
    },
    [onTokenObtained],
  );

  const flow = useEmailOtpFlow({
    intent: "login",
    onSuccess,
    onTokenObtained,
    cliCallback,
    ssoEnabled,
    onCliToken: (token, user) => {
      handleCliToken(token, user);
      flow.setStep("cli_confirm");
      flow.setLoading(false);
    },
  });

  const {
    t,
    tRef,
    step,
    setStep,
    email,
    setEmail,
    code,
    setCode,
    mfaCode,
    setMfaCode,
    ssoStartUrl,
    setSsoStartUrl,
    error,
    setError,
    accountNotRegistered,
    pendingApproval,
    loading,
    sendingCode,
    cooldown,
    returnToEmailStep,
    handleSendCode,
    handleEmailCodeFallback,
    handleVerify,
    handleVerifyMfa,
    handleResend,
  } = flow;

  // Read ?sso_error=<code> once on mount.
  useEffect(() => {
    if (typeof window === "undefined") return;
    const ssoError = new URLSearchParams(window.location.search ?? "").get(
      "sso_error",
    );
    if (ssoError) {
      setError(tRef.current(($) => $.errors.sso_failed));
    }
  }, [setError, tRef]);

  // Check for existing session when CLI callback is present.
  // Prioritises cookie auth (= current browser session) to avoid authorising
  // the CLI with a stale or mismatched localStorage token.
  useEffect(() => {
    if (!cliCallback) return;

    // Snapshot the token before probing. The probe below is *expected* to 401
    // for a token-mode session, and a 401 ends the session — clearing this
    // very key — so reading it after the probe would always come back null.
    const storedToken = localStorage.getItem("delegora_token");
    api.setToken(null);

    api
      .getMe()
      .then((user) => {
        authSourceRef.current = "cookie";
        setExistingUser(user);
        setStep("cli_confirm");
      })
      .catch(() => {
        if (!storedToken) return;

        localStorage.setItem("delegora_token", storedToken);
        api.setToken(storedToken);
        api
          .getMe()
          .then((user) => {
            authSourceRef.current = "localStorage";
            setExistingUser(user);
            setStep("cli_confirm");
          })
          .catch(() => {
            api.setToken(null);
            localStorage.removeItem("delegora_token");
          });
      });
  }, [cliCallback, setStep]);

  const handleCliAuthorize = async () => {
    if (!cliCallback) return;
    flow.setLoading(true);

    try {
      let token: string;

      if (authSourceRef.current === "verified") {
        const verifiedToken = pendingCliTokenRef.current;
        if (!verifiedToken) throw new Error("token missing");
        token = verifiedToken;
      } else if (authSourceRef.current === "localStorage") {
        const stored = localStorage.getItem("delegora_token");
        if (!stored) throw new Error("token missing");
        token = stored;
      } else {
        const res = await api.issueCliToken();
        token = res.token;
      }

      onTokenObtained?.();
      redirectToCliCallback(cliCallback.url, token, cliCallback.state);
    } catch {
      pendingCliTokenRef.current = null;
      setError(t(($) => $.errors.cli_auth_failed));
      setExistingUser(null);
      returnToEmailStep(t(($) => $.errors.cli_auth_failed));
    }
  };

  const handleGoogleLogin = () => {
    if (onGoogleLogin) {
      onGoogleLogin();
      return;
    }
    if (!google) return;
    startGoogleOAuthLogin(google);
  };

  if (step === "cli_confirm" && existingUser && cliCallback) {
    return (
      <CliAuthorizeCard
        logo={logo}
        email={existingUser.email}
        callbackUrl={cliCallback.url}
        loading={loading}
        error={error}
        onAuthorize={handleCliAuthorize}
        secondaryLabel={t(($) => $.cli.different_account)}
        onSecondaryAction={() => {
          pendingCliTokenRef.current = null;
          setExistingUser(null);
          setError("");
          setStep("email");
        }}
      />
    );
  }

  if (pendingApproval) {
    return (
      <AuthWaitingCard
        logo={logo}
        title={t(($) => $.pending.title)}
        description={t(($) => $.pending.description, { email })}
        onBack={() => returnToEmailStep()}
      />
    );
  }

  if (step === "code") {
    return (
      <VerifyCodeStepCard
        logo={logo}
        email={email}
        code={code}
        error={error}
        loading={loading}
        cooldown={cooldown}
        onCodeChange={(value) => {
          setCode(value);
          if (value.length === 6) void handleVerify(value);
        }}
        onResend={() => void handleResend()}
        onBack={() => returnToEmailStep()}
      />
    );
  }

  if (step === "mfa") {
    return (
      <MfaStepCard
        logo={logo}
        mfaCode={mfaCode}
        error={error}
        loading={loading}
        onMfaCodeChange={setMfaCode}
        onSubmit={handleVerifyMfa}
        onBack={() => returnToEmailStep()}
      />
    );
  }

  return (
    <AuthScreenShell>
      <CardHeader className="text-center">
        {logo && <div className="mx-auto mb-4">{logo}</div>}
        <CardTitle className="text-display-sm">
          {t(($) => $.signin.title)}
        </CardTitle>
        <CardDescription>{t(($) => $.signin.description)}</CardDescription>
      </CardHeader>
      <CardContent className="space-y-4">
        {sessionExpired && (
          <Alert>
            <AlertDescription>
              {accessNotAllowed
                ? t(($) => $.errors.access_not_allowed)
                : t(($) => $.errors.session_expired)}
            </AlertDescription>
          </Alert>
        )}
        <form id="login-form" onSubmit={handleSendCode} className="space-y-4">
          <div className="space-y-2">
            <Label htmlFor="login-email">{t(($) => $.common.email)}</Label>
            <Input
              id="login-email"
              type="email"
              placeholder={t(($) => $.common.email_placeholder)}
              value={email}
              onChange={(e) => {
                setEmail(e.target.value);
                if (ssoStartUrl) setSsoStartUrl(null);
              }}
              autoFocus
              required
            />
          </div>
          {accountNotRegistered ? (
            <AuthErrorWithLink
              message={error}
              linkText={t(($) => $.signin.sign_up)}
              href={signupHref}
              onClick={onSignupClick}
            />
          ) : (
            error && <p className="text-body text-destructive">{error}</p>
          )}
        </form>
      </CardContent>
      <CardFooter className="flex flex-col gap-3">
        {ssoStartUrl ? (
          <>
            <Button
              type="button"
              className="w-full"
              size="lg"
              disabled={loading}
              onClick={() => openExternal(ssoStartUrl, { webTarget: "same-tab" })}
            >
              {t(($) => $.signin.sso_continue)}
            </Button>
            <Button
              type="button"
              variant="ghost"
              className="w-full"
              disabled={loading}
              aria-busy={sendingCode || undefined}
              onClick={handleEmailCodeFallback}
            >
              {sendingCode
                ? t(($) => $.signin.sending)
                : t(($) => $.signin.sso_email_instead)}
            </Button>
          </>
        ) : (
          <Button
            type="submit"
            form="login-form"
            className="w-full"
            size="lg"
            disabled={!email || loading}
            aria-busy={loading || undefined}
          >
            {sendingCode
              ? t(($) => $.signin.sending)
              : t(($) => $.signin.continue)}
          </Button>
        )}
        {(google || onGoogleLogin) && (
          <AuthGoogleButton
            label={t(($) => $.signin.google)}
            disabled={loading}
            onClick={handleGoogleLogin}
          />
        )}
        <AuthSwitchLink
          prompt={t(($) => $.signin.no_account)}
          linkText={t(($) => $.signin.sign_up)}
          href={signupHref}
          onClick={onSignupClick}
        />
        {extra && <div className="w-full pt-1 text-center">{extra}</div>}
      </CardFooter>
    </AuthScreenShell>
  );
}
