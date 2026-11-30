"use client";

import { Suspense } from "react";
import { useSearchParams } from "next/navigation";
import { sanitizeNextUrl } from "@multica/core/auth";
import { useConfigStore } from "@multica/core/config";
import { MulticaIcon } from "@multica/ui/components/common/multica-icon";
import { SignupPage } from "@multica/views/auth";
import { useT } from "@multica/views/i18n";
import { setLoggedInCookie } from "@/features/auth/auth-cookie";
import {
  useArrivalAuthRedirect,
  usePostAuthSuccess,
} from "@/features/auth/post-auth-redirect";

function SignupPageContent() {
  const { t } = useT("auth");
  const googleClientId = useConfigStore((state) => state.googleClientId);
  const searchParams = useSearchParams();
  const nextUrl = sanitizeNextUrl(searchParams.get("next"));

  useArrivalAuthRedirect({ nextUrl });
  const handleSuccess = usePostAuthSuccess(nextUrl);

  return (
    <SignupPage
      logo={
        <MulticaIcon mode="intro" size={48} title={t(($) => $.common.brand)} />
      }
      onSuccess={handleSuccess}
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
