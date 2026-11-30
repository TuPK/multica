"use client";

import { useState } from "react";
import { Button } from "@delegora/ui/components/ui/button";
import { useAuthStore } from "@delegora/core/auth";
import { useT } from "../i18n";
import { useLogout } from "../auth/use-logout";

/**
 * Shown in place of the dashboard to a signed-in user whose public signup is
 * not approved yet (pending) or was refused (rejected). The server refuses
 * workspace requests for these users; this screen only explains the state.
 */
export function SignupApprovalScreen({ status }: { status: "pending" | "rejected" }) {
  const { t } = useT("signup");
  const logout = useLogout();
  const refreshMe = useAuthStore((s) => s.refreshMe);
  const [checking, setChecking] = useState(false);

  const checkAgain = async () => {
    setChecking(true);
    try {
      await refreshMe();
    } finally {
      setChecking(false);
    }
  };

  const pending = status === "pending";

  return (
    <div className="flex min-h-svh flex-col items-center justify-center gap-4 px-4 py-12 text-center">
      <h1 className="text-lg font-semibold">
        {pending ? t(($) => $.pending.title) : t(($) => $.rejected.title)}
      </h1>
      <p className="max-w-md text-sm text-muted-foreground">
        {pending ? t(($) => $.pending.description) : t(($) => $.rejected.description)}
      </p>
      <div className="flex gap-2">
        {pending && (
          <Button onClick={checkAgain} disabled={checking}>
            {t(($) => $.pending.check_again)}
          </Button>
        )}
        <Button variant="outline" onClick={() => logout()}>
          {t(($) => $.sign_out)}
        </Button>
      </div>
    </div>
  );
}
