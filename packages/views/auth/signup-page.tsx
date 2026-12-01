"use client";

import { useState, type ReactNode } from "react";
import {
  CardHeader,
  CardTitle,
  CardDescription,
  CardContent,
  CardFooter,
} from "@delegora/ui/components/ui/card";
import { Input } from "@delegora/ui/components/ui/input";
import { Button } from "@delegora/ui/components/ui/button";
import { Label } from "@delegora/ui/components/ui/label";
import { paths } from "@delegora/core/paths";
import {
  AuthGoogleButton,
  AuthScreenShell,
  AuthSwitchLink,
  DefaultAuthLogo,
  MfaStepCard,
  VerifyCodeStepCard,
  startGoogleOAuthLogin,
  useEmailOtpFlow,
  type GoogleAuthConfig,
} from "./email-auth-parts";

interface SignupPageProps {
  /** Logo element rendered above the title; defaults to the Delegora mark. */
  logo?: ReactNode;
  /** Called after successful sign-up / account creation. */
  onSuccess: () => void;
  /** Google OAuth config. Omit to disable Google sign-up. */
  google?: GoogleAuthConfig;
  /** Called after a token is obtained (e.g. to set cookies). */
  onTokenObtained?: () => void;
  /** Override Google handler (e.g. desktop opens browser externally). */
  onGoogleLogin?: () => void;
  /** Optional handler to switch inline to sign-in (e.g. Desktop). */
  onLoginClick?: () => void;
  /** Route for the sign-in link when using standard link navigation. */
  loginHref?: string;
  /** Email of an already-signed-in user waiting for signup approval. */
  pendingEmail?: string;
}

export function SignupPage({
  logo = <DefaultAuthLogo />,
  onSuccess,
  google,
  onTokenObtained,
  onGoogleLogin,
  onLoginClick,
  loginHref = paths.login(),
  pendingEmail,
}: SignupPageProps) {
  const [pendingUserEmail, setPendingUserEmail] = useState<string | null>(null);
  const {
    t,
    step,
    email,
    setEmail,
    code,
    setCode,
    mfaCode,
    setMfaCode,
    error,
    loading,
    sendingCode,
    cooldown,
    returnToEmailStep,
    handleSendCode,
    handleVerify,
    handleVerifyMfa,
    handleResend,
  } = useEmailOtpFlow({
    onSuccess,
    onTokenObtained,
    onPendingApproval: (user) => setPendingUserEmail(user.email || email),
  });

  const resolvedPendingEmail = pendingUserEmail ?? pendingEmail;
  if (resolvedPendingEmail) {
    return (
      <AuthScreenShell>
        <CardHeader className="text-center">
          {logo && <div className="mx-auto mb-4">{logo}</div>}
          <CardTitle className="text-display-sm">
            {t(($) => $.signup.pending_title)}
          </CardTitle>
          <CardDescription>
            <span role="status">
              {t(($) => $.signup.pending_description, {
                email: resolvedPendingEmail,
              })}
            </span>
          </CardDescription>
        </CardHeader>
      </AuthScreenShell>
    );
  }

  const handleGoogleLogin = () => {
    if (onGoogleLogin) {
      onGoogleLogin();
      return;
    }
    if (!google) return;
    startGoogleOAuthLogin(google);
  };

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
          {t(($) => $.signup.title)}
        </CardTitle>
        <CardDescription>{t(($) => $.signup.description)}</CardDescription>
      </CardHeader>
      <CardContent className="space-y-4">
        <form id="signup-form" onSubmit={handleSendCode} className="space-y-4">
          <div className="space-y-2">
            <Label htmlFor="signup-email">{t(($) => $.common.email)}</Label>
            <Input
              id="signup-email"
              type="email"
              placeholder={t(($) => $.common.email_placeholder)}
              value={email}
              onChange={(e) => setEmail(e.target.value)}
              autoFocus
              required
            />
          </div>
          {error && <p className="text-body text-destructive">{error}</p>}
        </form>
      </CardContent>
      <CardFooter className="flex flex-col gap-3">
        <Button
          type="submit"
          form="signup-form"
          className="w-full"
          size="lg"
          disabled={!email || loading}
          aria-busy={loading || undefined}
        >
          {sendingCode
            ? t(($) => $.signup.sending)
            : t(($) => $.signup.continue)}
        </Button>
        {(google || onGoogleLogin) && (
          <AuthGoogleButton
            label={t(($) => $.signup.google)}
            disabled={loading}
            onClick={handleGoogleLogin}
          />
        )}
        <AuthSwitchLink
          prompt={t(($) => $.signup.has_account)}
          linkText={t(($) => $.signup.sign_in)}
          href={loginHref}
          onClick={onLoginClick}
        />
      </CardFooter>
    </AuthScreenShell>
  );
}
