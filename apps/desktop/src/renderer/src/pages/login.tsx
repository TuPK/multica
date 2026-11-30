import { useState } from "react";
import { LoginPage, SignupPage } from "@delegora/views/auth";
import { useT } from "@delegora/views/i18n";
import { DragStrip } from "@delegora/views/platform";
import { DelegoraIcon } from "@delegora/ui/components/common/delegora-icon";

export function DesktopLoginPage() {
  const { t } = useT("auth");
  const [mode, setMode] = useState<"login" | "signup">("login");

  const handleSuccess = () => {
    // Auth store update triggers AppContent re-render → shows DesktopShell.
    // Initial workspace navigation happens in routes.tsx via IndexRedirect.
  };

  const handleGoogleLogin = () => {
    // Ask main to mint a one-time nonce and open the web login page in the
    // default browser. The deep-link callback is accepted only with that nonce.
    void window.desktopAPI.startBrowserLogin();
  };

  const logo = (
    <DelegoraIcon mode="intro" size={48} title={t(($) => $.common.brand)} />
  );

  return (
    <div className="flex h-screen flex-col">
      <DragStrip />
      {mode === "signup" ? (
        <SignupPage
          logo={logo}
          onSuccess={handleSuccess}
          onGoogleLogin={handleGoogleLogin}
          onLoginClick={() => setMode("login")}
        />
      ) : (
        <LoginPage
          logo={logo}
          onSuccess={handleSuccess}
          onGoogleLogin={handleGoogleLogin}
          onSignupClick={() => setMode("signup")}
        />
      )}
    </div>
  );
}
