"use client";

import { Suspense } from "react";
import { useSearchParams } from "next/navigation";
import { sanitizeNextUrl, useAuthStore } from "@delegora/core/auth";
import { useConfigStore } from "@delegora/core/config";
import { DelegoraIcon } from "@delegora/ui/components/common/delegora-icon";
import { SignupPage } from "@delegora/views/auth";
import { useT } from "@delegora/views/i18n";
import { setLoggedInCookie } from "@/features/auth/auth-cookie";
import {
  useArrivalAuthRedirect,
  usePostAuthSuccess,
} from "@/features/auth/post-auth-redirect";

function SignupPageContent() {
  const { t } = useT("auth");
  const googleClientId = useConfigStore((state) => state.googleClientId);
  const user = useAuthStore((state) => state.user);
  const isPendingSignup = user?.approval_status === "pending";
  const searchParams = useSearchParams();
  const nextUrl = sanitizeNextUrl(searchParams.get("next"));

  useArrivalAuthRedirect({ nextUrl, skipRedirect: isPendingSignup });
  const handleSuccess = usePostAuthSuccess(nextUrl);

  return (
    <SignupPage
      logo={
        <DelegoraIcon mode="intro" size={48} title={t(($) => $.common.brand)} />
      }
      onSuccess={handleSuccess}
      pendingEmail={isPendingSignup ? user.email : undefined}
      google={
        googleClientId
          ? {
              clientId: googleClientId,
              redirectUri: `${window.location.origin}/auth/callback`,
              statePayload: nextUrl ? { next: nextUrl } : undefined,
            }
          : undefined
      }
      onTokenObtained={setLoggedInCookie}
    />
  );
}

export default function Page() {
  return (
    <Suspense fallback={null}>
      <SignupPageContent />
    </Suspense>
  );
}
