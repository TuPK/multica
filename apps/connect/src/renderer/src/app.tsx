import { useEffect, useState } from "react";
import type { ConnectState } from "../../shared/ipc";
import { STRINGS } from "../../shared/strings";
import { SignInScreen } from "./screens/sign-in";
import { StatusScreen } from "./screens/status";
import { ToolsScreen } from "./screens/tools";

export function App() {
  const [state, setState] = useState<ConnectState | null>(null);

  useEffect(() => {
    const stop = window.connect.onState(setState);
    void window.connect.getState().then(setState);
    return stop;
  }, []);

  if (!state) return null;
  const t = STRINGS[state.locale];

  return (
    <main lang={state.locale}>
      <h1>{t.appName}</h1>
      {state.error && (
        <div className="banner error" role="alert">
          {state.error}
        </div>
      )}
      {state.notice && (
        <div className="banner" role="status">
          {state.notice}
        </div>
      )}
      {state.screen === "sign_in" && <SignInScreen t={t} state={state} />}
      {state.screen === "tools" && <ToolsScreen t={t} state={state} />}
      {state.screen === "status" && <StatusScreen t={t} state={state} />}
    </main>
  );
}
