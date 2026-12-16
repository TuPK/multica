import type { Strings } from "../shared/strings";

export type TrayAction = "open" | "quit";

export interface TrayMenuItem {
  label: string;
  action: TrayAction;
}

/**
 * The tray menu. The app keeps running in the tray after its window closes,
 * so the user can reopen the status screen or quit from there.
 */
export function trayMenuItems(text: Pick<Strings, "appName" | "statusOpenDelegora" | "trayQuit">): TrayMenuItem[] {
  return [
    { label: text.appName, action: "open" },
    { label: text.statusOpenDelegora, action: "open" },
    { label: text.trayQuit, action: "quit" },
  ];
}
