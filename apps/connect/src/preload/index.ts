import { contextBridge, ipcRenderer } from "electron";
import { CHANNELS, type ConnectState, type SettingsView } from "../shared/ipc";

/** The only API the renderer gets. It is a narrow set of named requests. */
const connect = {
  getState: (): Promise<ConnectState> => ipcRenderer.invoke(CHANNELS.getState),
  onState: (listener: (state: ConnectState) => void): (() => void) => {
    const handler = (_event: Electron.IpcRendererEvent, state: ConnectState) => listener(state);
    ipcRenderer.on(CHANNELS.state, handler);
    return () => ipcRenderer.removeListener(CHANNELS.state, handler);
  },
  signIn: (): Promise<void> => ipcRenderer.invoke(CHANNELS.signIn),
  setUpTools: (ids: string[]): Promise<void> => ipcRenderer.invoke(CHANNELS.setUpTools, ids),
  cancel: (): Promise<void> => ipcRenderer.invoke(CHANNELS.cancel),
  refresh: (): Promise<void> => ipcRenderer.invoke(CHANNELS.refresh),
  setSetting: (key: keyof SettingsView, value: boolean): Promise<void> =>
    ipcRenderer.invoke(CHANNELS.setSetting, key, value),
  updateDaemon: (): Promise<void> => ipcRenderer.invoke(CHANNELS.updateDaemon),
  signOut: (): Promise<void> => ipcRenderer.invoke(CHANNELS.signOut),
  openExternal: (url: string): Promise<void> => ipcRenderer.invoke(CHANNELS.openExternal, url),
  goTo: (screen: "tools" | "status"): Promise<void> => ipcRenderer.invoke(CHANNELS.goTo, screen),
};

contextBridge.exposeInMainWorld("connect", connect);

export type ConnectApi = typeof connect;
