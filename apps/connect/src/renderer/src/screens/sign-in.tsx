import type { ConnectState } from "../../../shared/ipc";
import type { Strings } from "../../../shared/strings";

interface Props {
  t: Strings;
  state: ConnectState;
}

export function SignInScreen({ t, state }: Props) {
  const sign = state.signIn;
  const waiting = sign.phase === "waiting";

  return (
    <section>
      <h2>{t.signInTitle}</h2>
      <p>{t.signInBody}</p>

      {waiting && sign.code && (
        <>
          <p>{t.signInCode}</p>
          <div className="code">{sign.code}</div>
          <div className="actions">
            <button className="primary" onClick={() => sign.url && void window.connect.openExternal(sign.url)}>
              {t.signInOpen}
            </button>
            <button onClick={() => void window.connect.cancel()}>{t.cancel}</button>
          </div>
          <p>{t.signInWaiting}</p>
        </>
      )}

      {sign.phase === "failed" && (
        <>
          <div className="banner error" role="alert">
            {sign.error}
          </div>
          <div className="actions">
            <button className="primary" disabled={state.busy} onClick={() => void window.connect.signIn()}>
              {t.retry}
            </button>
          </div>
        </>
      )}

      {(sign.phase === "idle" || sign.phase === "done") && (
        <div className="actions">
          <button className="primary" disabled={state.busy} onClick={() => void window.connect.signIn()}>
            {t.signInStart}
          </button>
        </div>
      )}
    </section>
  );
}
