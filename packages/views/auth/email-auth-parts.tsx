"use client";

import { useCallback, useEffect, useRef, useState, type ReactNode } from "react";
import { useQueryClient } from "@tanstack/react-query";
import {
  Card,
  CardContent,
  CardDescription,
  CardFooter,
  CardHeader,
  CardTitle,
} from "@delegora/ui/components/ui/card";
import { Button } from "@delegora/ui/components/ui/button";
import { Input } from "@delegora/ui/components/ui/input";
import { Label } from "@delegora/ui/components/ui/label";
import {
  InputOTP,
  InputOTPGroup,
  InputOTPSlot,
} from "@delegora/ui/components/ui/input-otp";
import { DelegoraIcon } from "@delegora/ui/components/common/delegora-icon";
import {
  api,
  errorCode,
  isAccountNotRegisteredError,
  isAccountPendingApprovalError,
  type AuthIntent,
} from "@delegora/core/api";
import { useAuthStore } from "@delegora/core/auth";
import type { User } from "@delegora/core/types";
import { workspaceKeys } from "@delegora/core/workspace/queries";
import { useT } from "../i18n";
import { useOptionalNavigation } from "../navigation";
import { openExternal } from "../platform";
import {
  createGoogleOAuthState,
  type GoogleOAuthStateMetadata,
} from "./google-oauth-state";

export const AUTH_BACKDROP_CLASS =
  "auth-backdrop flex min-h-svh w-full items-center justify-center px-4 py-8";

export interface GoogleAuthConfig {
  clientId: string;
  redirectUri: string;
  /** Metadata stored in browser sessionStorage bound to the random OAuth CSRF state. */
  statePayload?: GoogleOAuthStateMetadata;
}

export interface CliCallbackConfig {
  /** Validated localhost callback URL */
  url: string;
  /** Opaque state to pass back to CLI */
  state: string;
}

export type AuthStep = "email" | "code" | "mfa" | "cli_confirm";

export function AuthScreenShell({ children }: { children: ReactNode }) {
  return (
    <div className={AUTH_BACKDROP_CLASS}>
      <Card className="w-full max-w-sm shadow-sm">{children}</Card>
    </div>
  );
}

export function DefaultAuthLogo() {
  const { t } = useT("auth");
  return (
    <DelegoraIcon
      mode="static"
      size={48}
      title={t(($) => $.common.brand)}
      className="mx-auto"
    />
  );
}

export function startGoogleOAuthLogin(google: GoogleAuthConfig): void {
  const state = createGoogleOAuthState(google.statePayload);
  const params = new URLSearchParams({
    client_id: google.clientId,
    redirect_uri: google.redirectUri,
    response_type: "code",
    scope: "openid email profile",
    access_type: "offline",
    prompt: "select_account",
    state,
  });
  // eslint-disable-next-line no-restricted-syntax -- web OAuth redirect; Desktop passes onGoogleLogin instead
  window.location.href = `https://accounts.google.com/o/oauth2/v2/auth?${params}`;
}

export function AuthGoogleButton({
  label,
  disabled,
  onClick,
}: {
  label: string;
  disabled?: boolean;
  onClick: () => void;
}) {
  return (
    <Button
      type="button"
      variant="outline"
      className="w-full"
      size="lg"
      onClick={onClick}
      disabled={disabled}
    >
      <svg className="mr-2 h-4 w-4" viewBox="0 0 24 24" aria-hidden="true">
        <path
          d="M22.56 12.25c0-.78-.07-1.53-.2-2.25H12v4.26h5.92a5.06 5.06 0 0 1-2.2 3.32v2.77h3.57c2.08-1.92 3.28-4.74 3.28-8.1z"
          fill="#4285F4"
        />
        <path
          d="M12 23c2.97 0 5.46-.98 7.28-2.66l-3.57-2.77c-.98.66-2.23 1.06-3.71 1.06-2.86 0-5.29-1.93-6.16-4.53H2.18v2.84C3.99 20.53 7.7 23 12 23z"
          fill="#34A853"
        />
        <path
          d="M5.84 14.09c-.22-.66-.35-1.36-.35-2.09s.13-1.43.35-2.09V7.07H2.18C1.43 8.55 1 10.22 1 12s.43 3.45 1.18 4.93l2.85-2.22.81-.62z"
          fill="#FBBC05"
        />
        <path
          d="M12 5.38c1.62 0 3.06.56 4.21 1.64l3.15-3.15C17.45 2.09 14.97 1 12 1 7.7 1 3.99 3.47 2.18 7.07l3.66 2.84c.87-2.6 3.3-4.53 6.16-4.53z"
          fill="#EA4335"
        />
      </svg>
      {label}
    </Button>
  );
}

/**
 * A link to another auth page. Desktop passes onClick to switch screens
 * inline; web uses client-side navigation for href.
 */
function AuthTextLink({
  href,
  onClick,
  children,
}: {
  href: string;
  onClick?: () => void;
  children: ReactNode;
}) {
  const nav = useOptionalNavigation();
  const linkClass =
    "font-medium text-primary underline-offset-4 hover:underline";

  if (onClick) {
    return (
      <button type="button" onClick={onClick} className={linkClass}>
        {children}
      </button>
    );
  }
  return (
    <a
      href={href}
      onClick={(e) => {
        if (!nav) return;
        if (e.metaKey || e.ctrlKey || e.shiftKey || e.altKey || e.button !== 0) {
          return;
        }
        e.preventDefault();
        nav.push(href);
      }}
      className={linkClass}
    >
      {children}
    </a>
  );
}

/** Account-switch prompt (e.g. Sign up / Sign in) below the primary action. */
export function AuthSwitchLink({
  prompt,
  linkText,
  href,
  onClick,
}: {
  prompt: string;
  linkText: string;
  href: string;
  onClick?: () => void;
}) {
  return (
    <p className="w-full pt-1 text-center text-body text-muted-foreground">
      {prompt}{" "}
      <AuthTextLink href={href} onClick={onClick}>
        {linkText}
      </AuthTextLink>
    </p>
  );
}

/** An error message with a link that leads the user to the page that fixes it. */
export function AuthErrorWithLink({
  message,
  linkText,
  href,
  onClick,
}: {
  message: string;
  linkText: string;
  href: string;
  onClick?: () => void;
}) {
  return (
    <p className="text-body text-destructive">
      {message}{" "}
      <AuthTextLink href={href} onClick={onClick}>
        {linkText}
      </AuthTextLink>
    </p>
  );
}

function readErrorCode(err: unknown): string | undefined {
  if (typeof errorCode === "function") {
    const code = errorCode(err);
    if (code) return code;
  }
  if (err && typeof err === "object" && "body" in err) {
    const body = (err as { body?: unknown }).body;
    if (body && typeof body === "object") {
      const code = (body as { code?: unknown }).code;
      if (typeof code === "string" && code.length > 0) return code;
    }
  }
  return undefined;
}

/**
 * The account waits for operator approval, so the user is shown a message and
 * no session is started. `back` returns to the email step when the page offers it.
 */
export function AuthWaitingCard({
  logo,
  title,
  description,
  onBack,
}: {
  logo: ReactNode;
  title: string;
  description: string;
  onBack?: () => void;
}) {
  const { t } = useT("auth");

  return (
    <AuthScreenShell>
      <CardHeader className="text-center">
        {logo && <div className="mx-auto mb-4">{logo}</div>}
        <CardTitle className="text-display-sm">{title}</CardTitle>
        <CardDescription>
          <span role="status">{description}</span>
        </CardDescription>
      </CardHeader>
      {onBack && (
        <CardFooter>
          <Button type="button" variant="ghost" className="w-full" onClick={onBack}>
            {t(($) => $.common.back)}
          </Button>
        </CardFooter>
      )}
    </AuthScreenShell>
  );
}

export function useEmailOtpFlow({
  intent,
  onSuccess,
  onTokenObtained,
  cliCallback,
  ssoEnabled = false,
  onCliToken,
}: {
  /** "login" for the sign-in screen, "signup" for the sign-up screen. */
  intent: AuthIntent;
  onSuccess: () => void;
  onTokenObtained?: () => void;
  cliCallback?: CliCallbackConfig;
  ssoEnabled?: boolean;
  onCliToken?: (token: string, user: User) => void;
}) {
  const { t } = useT("auth");
  const qc = useQueryClient();
  const [step, setStep] = useState<AuthStep>("email");
  const [email, setEmail] = useState("");
  const [code, setCode] = useState("");
  const [mfaCode, setMfaCode] = useState("");
  // Keep the short-lived MFA challenge token in React state only.
  const [mfaChallenge, setMfaChallenge] = useState<{
    token: string;
    expiresIn: number;
  } | null>(null);
  const [ssoStartUrl, setSsoStartUrl] = useState<string | null>(null);
  const [error, setError] = useState("");
  // The login was refused because no account exists for the address. The
  // email step shows the message with a link to sign-up instead of a code.
  const [accountNotRegistered, setAccountNotRegistered] = useState(false);
  // The account waits for operator approval. The page shows the waiting
  // message in place of the code step.
  const [pendingApproval, setPendingApproval] = useState(false);
  const [loading, setLoading] = useState(false);
  const [sendingCode, setSendingCode] = useState(false);
  const [cooldown, setCooldown] = useState(0);
  const tRef = useRef(t);
  tRef.current = t;

  useEffect(() => {
    if (cooldown <= 0) return;
    const timer = setTimeout(() => setCooldown((c) => c - 1), 1000);
    return () => clearTimeout(timer);
  }, [cooldown]);

  const returnToEmailStep = useCallback((nextError = "") => {
    setStep("email");
    setCode("");
    setMfaCode("");
    setMfaChallenge(null);
    setSsoStartUrl(null);
    setError(nextError);
    setAccountNotRegistered(false);
    setPendingApproval(false);
    setLoading(false);
  }, []);

  const enterMfaStep = useCallback((mfaToken: string, expiresIn: number) => {
    setMfaChallenge({ token: mfaToken, expiresIn });
    setMfaCode("");
    setCode("");
    setStep("mfa");
    setLoading(false);
  }, []);

  const finishNormalLogin = useCallback(async () => {
    // Seed the workspace list into the Query cache so the caller's onSuccess
    // can read it synchronously to compute a destination URL.
    const wsList = await api.listWorkspaces();
    qc.setQueryData(workspaceKeys.list(), wsList);
    onTokenObtained?.();
    onSuccess();
  }, [onSuccess, onTokenObtained, qc]);

  const sendEmailCode = useCallback(async () => {
    setSendingCode(true);
    try {
      await useAuthStore.getState().sendCode(email, intent);
      setSsoStartUrl(null);
      setMfaChallenge(null);
      setMfaCode("");
      setStep("code");
      setCode("");
      setCooldown(60);
    } catch (err) {
      if (isAccountNotRegisteredError(err)) {
        setAccountNotRegistered(true);
        setError(t(($) => $.errors.account_not_registered));
      } else if (isAccountPendingApprovalError(err)) {
        setPendingApproval(true);
      } else {
        setError(
          err instanceof Error
            ? err.message
            : `${t(($) => $.errors.send_failed)} ${t(($) => $.errors.server_unreachable)}`,
        );
      }
    } finally {
      setSendingCode(false);
      setLoading(false);
    }
  }, [email, intent, t]);

  const handleSendCode = useCallback(
    async (e?: React.FormEvent) => {
      e?.preventDefault();
      if (!email) {
        setError(t(($) => $.common.email_required));
        return;
      }
      if (ssoStartUrl) {
        openExternal(ssoStartUrl, { webTarget: "same-tab" });
        return;
      }
      setLoading(true);
      setError("");
      setAccountNotRegistered(false);
      setPendingApproval(false);
      if (ssoEnabled) {
        const discovery = await api
          .discoverSSO(email)
          .catch(() => ({ sso: false, start_url: null }));
        if (discovery.sso && discovery.start_url) {
          setSsoStartUrl(discovery.start_url);
          setLoading(false);
          return;
        }
      }
      await sendEmailCode();
    },
    [email, sendEmailCode, ssoEnabled, ssoStartUrl, t],
  );

  const handleEmailCodeFallback = useCallback(async () => {
    if (!email) {
      setError(t(($) => $.common.email_required));
      return;
    }
    setLoading(true);
    setError("");
    setAccountNotRegistered(false);
    setPendingApproval(false);
    await sendEmailCode();
  }, [email, sendEmailCode, t]);

  const handleVerify = useCallback(
    async (value: string) => {
      if (value.length !== 6) return;
      setLoading(true);
      setError("");
      try {
        if (cliCallback && onCliToken) {
          // CLI path: verify credentials, then require an explicit confirmation
          // step showing the target callback host before redirecting the token.
          const attempt = await api.attemptLoginCode(email, value, intent);
          if (attempt.kind === "mfa") {
            enterMfaStep(attempt.mfaToken, attempt.expiresIn);
            return;
          }
          onCliToken(attempt.token, attempt.user);
          return;
        }

        const result = await useAuthStore.getState().verifyCode(email, value, intent);
        if (result.kind === "mfa") {
          enterMfaStep(result.mfaToken, result.expiresIn);
          return;
        }
        await finishNormalLogin();
      } catch (err) {
        if (isAccountNotRegisteredError(err)) {
          returnToEmailStep(t(($) => $.errors.account_not_registered));
          setAccountNotRegistered(true);
          return;
        }
        if (isAccountPendingApprovalError(err)) {
          returnToEmailStep();
          setPendingApproval(true);
          return;
        }
        setError(
          err instanceof Error
            ? err.message
            : t(($) => $.errors.code_invalid),
        );
        setCode("");
        setLoading(false);
      }
    },
    [email, intent, cliCallback, onCliToken, enterMfaStep, finishNormalLogin, returnToEmailStep, t],
  );

  const handleVerifyMfa = useCallback(
    async (e: React.FormEvent) => {
      e.preventDefault();
      const trimmed = mfaCode.trim();
      if (!trimmed || !mfaChallenge) return;
      setLoading(true);
      setError("");
      try {
        if (cliCallback && onCliToken) {
          const { token, user } = await api.verifyMFALogin(
            mfaChallenge.token,
            trimmed,
          );
          onCliToken(token, user);
          return;
        }
        await useAuthStore
          .getState()
          .verifyMFA(mfaChallenge.token, trimmed);
        await finishNormalLogin();
      } catch (err) {
        const errCode = readErrorCode(err);
        if (errCode === "mfa_token_invalid") {
          returnToEmailStep(t(($) => $.errors.mfa_token_invalid));
          return;
        }
        if (errCode === "mfa_token_failed") {
          returnToEmailStep(t(($) => $.errors.mfa_token_failed));
          return;
        }
        setMfaCode("");
        setLoading(false);
        if (errCode === "invalid_code") {
          setError(t(($) => $.errors.code_invalid));
          return;
        }
        setError(
          err instanceof Error
            ? err.message
            : t(($) => $.errors.code_invalid),
        );
      }
    },
    [
      mfaCode,
      mfaChallenge,
      cliCallback,
      onCliToken,
      finishNormalLogin,
      returnToEmailStep,
      t,
    ],
  );

  const handleResend = useCallback(async () => {
    if (cooldown > 0) return;
    setError("");
    try {
      await useAuthStore.getState().sendCode(email, intent);
      setCooldown(60);
    } catch (err) {
      if (isAccountNotRegisteredError(err)) {
        returnToEmailStep(t(($) => $.errors.account_not_registered));
        setAccountNotRegistered(true);
        return;
      }
      if (isAccountPendingApprovalError(err)) {
        returnToEmailStep();
        setPendingApproval(true);
        return;
      }
      setError(
        err instanceof Error ? err.message : t(($) => $.errors.resend_failed),
      );
    }
  }, [cooldown, email, intent, returnToEmailStep, t]);

  return {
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
    setLoading,
    sendingCode,
    cooldown,
    returnToEmailStep,
    handleSendCode,
    handleEmailCodeFallback,
    handleVerify,
    handleVerifyMfa,
    handleResend,
  };
}

export function VerifyCodeStepCard({
  logo,
  email,
  code,
  error,
  loading,
  cooldown,
  onCodeChange,
  onResend,
  onBack,
}: {
  logo: ReactNode;
  email: string;
  code: string;
  error: string;
  loading: boolean;
  cooldown: number;
  onCodeChange: (value: string) => void;
  onResend: () => void;
  onBack: () => void;
}) {
  const { t } = useT("auth");

  return (
    <AuthScreenShell>
      <CardHeader className="text-center">
        {logo && <div className="mx-auto mb-4">{logo}</div>}
        <CardTitle className="text-display-sm">
          {t(($) => $.verify.title)}
        </CardTitle>
        <CardDescription>
          {t(($) => $.verify.description, { email })}
        </CardDescription>
      </CardHeader>
      <CardContent className="flex flex-col items-center gap-4">
        <InputOTP
          autoFocus
          maxLength={6}
          value={code}
          onChange={onCodeChange}
          disabled={loading}
        >
          <InputOTPGroup>
            <InputOTPSlot index={0} />
            <InputOTPSlot index={1} />
            <InputOTPSlot index={2} />
            <InputOTPSlot index={3} />
            <InputOTPSlot index={4} />
            <InputOTPSlot index={5} />
          </InputOTPGroup>
        </InputOTP>
        {error && <p className="text-body text-destructive">{error}</p>}
        <div className="flex items-center gap-2 text-body text-muted-foreground">
          <button
            type="button"
            onClick={onResend}
            disabled={cooldown > 0}
            className="text-primary underline-offset-4 hover:underline disabled:text-muted-foreground disabled:no-underline disabled:cursor-not-allowed"
          >
            {cooldown > 0
              ? t(($) => $.verify.resend_cooldown, { seconds: cooldown })
              : t(($) => $.verify.resend)}
          </button>
        </div>
      </CardContent>
      <CardFooter>
        <Button
          type="button"
          variant="ghost"
          className="w-full"
          onClick={onBack}
        >
          {t(($) => $.common.back)}
        </Button>
      </CardFooter>
    </AuthScreenShell>
  );
}

export function MfaStepCard({
  logo,
  mfaCode,
  error,
  loading,
  onMfaCodeChange,
  onSubmit,
  onBack,
}: {
  logo: ReactNode;
  mfaCode: string;
  error: string;
  loading: boolean;
  onMfaCodeChange: (value: string) => void;
  onSubmit: (e: React.FormEvent) => void;
  onBack: () => void;
}) {
  const { t } = useT("auth");

  return (
    <AuthScreenShell>
      <CardHeader className="text-center">
        {logo && <div className="mx-auto mb-4">{logo}</div>}
        <CardTitle className="text-display-sm">
          {t(($) => $.mfa.title)}
        </CardTitle>
      </CardHeader>
      <CardContent className="space-y-4">
        <form onSubmit={onSubmit} className="space-y-4">
          <div className="space-y-2">
            <Label htmlFor="login-mfa-code">{t(($) => $.mfa.code_label)}</Label>
            <Input
              id="login-mfa-code"
              type="text"
              autoComplete="one-time-code"
              maxLength={32}
              value={mfaCode}
              onChange={(e) => onMfaCodeChange(e.target.value)}
              placeholder={t(($) => $.mfa.code_placeholder)}
              disabled={loading}
              autoFocus
              className="font-mono"
            />
          </div>
          {error && <p className="text-body text-destructive">{error}</p>}
          <Button
            type="submit"
            className="w-full"
            size="lg"
            disabled={!mfaCode.trim() || loading}
            aria-busy={loading || undefined}
          >
            {loading ? t(($) => $.mfa.verifying) : t(($) => $.mfa.verify)}
          </Button>
        </form>
      </CardContent>
      <CardFooter>
        <Button
          type="button"
          variant="ghost"
          className="w-full"
          disabled={loading}
          onClick={onBack}
        >
          {t(($) => $.common.back)}
        </Button>
      </CardFooter>
    </AuthScreenShell>
  );
}
