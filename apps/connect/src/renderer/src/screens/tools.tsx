import { useState } from "react";
import { format } from "../../../shared/locale";
import type { ConnectState, ToolState, ToolView } from "../../../shared/ipc";
import type { Strings } from "../../../shared/strings";

interface Props {
  t: Strings;
  state: ConnectState;
}

function stateLabel(t: Strings, state: ToolState): string {
  switch (state) {
    case "missing":
      return t.stateMissing;
    case "installing":
      return t.stateInstalling;
    case "needs_login":
      return t.stateNeedsLogin;
    case "ready":
      return t.stateReady;
    case "failed":
      return t.stateFailed;
  }
}

export function ToolsScreen({ t, state }: Props) {
  const [chosen, setChosen] = useState<Set<string>>(new Set());
  const featured = state.tools.filter((tool) => tool.featured);
  const others = state.tools.filter((tool) => !tool.featured);

  const toggle = (id: string) =>
    setChosen((current) => {
      const next = new Set(current);
      if (next.has(id)) next.delete(id);
      else next.add(id);
      return next;
    });

  const row = (tool: ToolView) => {
    const canInstall = tool.installable && tool.state !== "ready";
    return (
      <div className="row" key={tool.id}>
        {canInstall && (
          <input
            type="checkbox"
            id={`tool-${tool.id}`}
            checked={chosen.has(tool.id)}
            disabled={state.busy}
            onChange={() => toggle(tool.id)}
            aria-label={`${t.toolsInstall} ${tool.name}`}
          />
        )}
        <div className="name">
          <label htmlFor={canInstall ? `tool-${tool.id}` : undefined}>{tool.name}</label>
          {tool.installable && tool.state !== "ready" && <div className="sub">{format(t.toolsAccount, { name: tool.name })}</div>}
          {tool.detail && <div className="sub">{tool.detail}</div>}
        </div>
        <span className={`state ${tool.state}`}>{stateLabel(t, tool.state)}</span>
        {!tool.installable && tool.docsUrl && (
          <button onClick={() => void window.connect.openExternal(tool.docsUrl!)}>{t.toolsGuide}</button>
        )}
      </div>
    );
  };

  return (
    <section>
      <h2>{t.toolsTitle}</h2>
      <p>{t.toolsBody}</p>
      {featured.map(row)}

      <details>
        <summary>{t.toolsOther}</summary>
        <h2>{t.toolsOtherTitle}</h2>
        {others.map(row)}
      </details>

      <div className="actions">
        <button className="primary" disabled={state.busy} onClick={() => void window.connect.setUpTools([...chosen])}>
          {chosen.size > 0 ? t.toolsInstall : t.toolsContinue}
        </button>
        {state.busy && <button onClick={() => void window.connect.cancel()}>{t.cancel}</button>}
      </div>
    </section>
  );
}
