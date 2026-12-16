import { format } from "../../../shared/locale";
import type { ConnectState, SettingsView } from "../../../shared/ipc";
import type { Strings } from "../../../shared/strings";

interface Props {
  t: Strings;
  state: ConnectState;
}

function Switch({ t, label, on, onChange }: { t: Strings; label: string; on: boolean; onChange: (on: boolean) => void }) {
  return (
    <div className="switch">
      <span>{label}</span>
      <button role="switch" aria-label={label} aria-checked={on} onClick={() => onChange(!on)}>
        {on ? t.switchOn : t.switchOff}
      </button>
    </div>
  );
}

export function StatusScreen({ t, state }: Props) {
  const daemon = state.daemon;
  const setting = (key: keyof SettingsView) => (value: boolean) => void window.connect.setSetting(key, value);

  let connection = t.connectionOff;
  if (daemon.running) connection = daemon.busy ? t.connectionBusy : t.connectionOn;

  return (
    <section>
      <h2>{t.statusTools}</h2>
      <div className="row">
        <div className="name">{connection}</div>
        {!daemon.running && (
          <button disabled={state.busy} onClick={() => void window.connect.setUpTools([])}>
            {t.connectionStart}
          </button>
        )}
      </div>
      {daemon.version && <p>{format(t.statusAppVersion, { version: daemon.version })}</p>}

      {daemon.updateAvailable && (
        <div className="banner">
          {format(t.statusUpdateAvailable, { version: daemon.updateAvailable })}{" "}
          <button className="primary" disabled={state.busy} onClick={() => void window.connect.updateDaemon()}>
            {t.statusUpdateNow}
          </button>
        </div>
      )}

      <div className="actions">
        <button onClick={() => void window.connect.goTo("tools")}>{t.statusAddTool}</button>
      </div>

      <Switch t={t} label={t.statusAutoUpdate} on={state.settings.autoUpdate} onChange={setting("autoUpdate")} />
      <Switch t={t} label={t.statusStartAtLogin} on={state.settings.startAtLogin} onChange={setting("startAtLogin")} />

      <div className="actions">
        {state.appOrigin && (
          <button className="primary" onClick={() => void window.connect.openExternal(state.appOrigin!)}>
            {t.statusOpenDelegora}
          </button>
        )}
        <button onClick={() => void window.connect.signOut()}>{t.statusSignOut}</button>
      </div>
      <p>{t.statusNote}</p>
    </section>
  );
}
