import { app, BrowserWindow, ipcMain, Notification, shell, Tray, Menu, nativeImage } from "electron";
import { autoUpdater } from "electron-updater";
import { mkdtemp, mkdir, readFile, unlink, writeFile } from "node:fs/promises";
import { homedir, tmpdir } from "node:os";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";
import { CHANNELS, type ConnectState } from "../shared/ipc";
import { pickLocale } from "../shared/locale";
import { STRINGS } from "../shared/strings";
import { TOOLS } from "../shared/tool-catalog";
import { CLI_FILE_NAME, cliEnv, createCliRunner, ensureCli, readCliVersion, runProcess } from "./cli";
import { Controller } from "./controller";
import { detectTools } from "./detect";
import { safeExternalUrl } from "./external";
import { linuxAutostartEntry, linuxAutostartPath } from "./login-item";
import { loadSettings, saveSettings } from "./settings";
import { trayMenuItems } from "./tray-menu";
import { appUpdateAction, updaterChannel, UPDATE_CHECK_INTERVAL_MS } from "./updates";

const here = dirname(fileURLToPath(import.meta.url));
// Packaged builds ship resources next to the app; a dev run reads the source tree.
const resourcesDir = app.isPackaged ? process.resourcesPath : join(here, "..", "..", "resources");
const hiddenStart = process.argv.includes("--hidden");
const APP_DOWNLOADS = "https://delegora.io.vn/downloads/app";
const DOWNLOAD_PAGE = "https://delegora.io.vn/downloads";

let quitting = false;
let mainWindow: BrowserWindow | null = null;
let tray: Tray | null = null;

function createWindow(): BrowserWindow {
  const win = new BrowserWindow({
    width: 620,
    height: 680,
    show: !hiddenStart,
    title: "Delegora Connect",
    webPreferences: {
      preload: join(here, "../preload/index.js"),
      sandbox: true,
      contextIsolation: true,
    },
  });
  win.on("close", (event) => {
    // Closing the window keeps the app in the tray, so the daemon's setup stays reachable.
    if (!quitting) {
      event.preventDefault();
      win.hide();
    }
  });
  const rendererUrl = process.env["ELECTRON_RENDERER_URL"];
  if (rendererUrl) void win.loadURL(rendererUrl);
  else void win.loadFile(join(here, "../renderer/index.html"));
  return win;
}

function showWindow(): void {
  if (!mainWindow) return;
  if (mainWindow.isMinimized()) mainWindow.restore();
  mainWindow.show();
  mainWindow.focus();
}

/** Starts the app at login. Linux has no system API for it, so it uses an autostart entry. */
async function applyStartAtLogin(on: boolean, home: string): Promise<void> {
  if (process.platform === "linux") {
    const path = linuxAutostartPath(home);
    if (on) {
      await mkdir(dirname(path), { recursive: true });
      await writeFile(path, linuxAutostartEntry(process.execPath));
    } else {
      await unlink(path).catch(() => undefined);
    }
    return;
  }
  app.setLoginItemSettings({ openAtLogin: on, args: ["--hidden"] });
}

/** Whether this build is signed. scripts/package.mjs records it in release.json beside the app. */
async function isSignedBuild(): Promise<boolean> {
  try {
    const info = JSON.parse(await readFile(join(resourcesDir, "release.json"), "utf8")) as { signed?: boolean };
    return info.signed === true;
  } catch {
    return false;
  }
}

async function checkAppUpdate(controller: Controller): Promise<void> {
  const settings = controller.snapshot.settings;
  const action = appUpdateAction({
    autoUpdate: settings.autoUpdate,
    platform: process.platform,
    signed: await isSignedBuild(),
    linuxFormat: process.env["APPIMAGE"] ? "appimage" : "other",
  });
  try {
    const result = await autoUpdater.checkForUpdates();
    const version = result?.updateInfo?.version;
    if (!version || version === app.getVersion()) return;
    // With "install" the updater downloads the release and installs it on quit.
    if (action === "install") return;
    const text = STRINGS[controller.snapshot.locale];
    const note = new Notification({
      title: text.appName,
      body: text.statusUpdateAvailable.replace("{version}", version),
    });
    note.on("click", () => {
      if (action === "download_page") void shell.openExternal(DOWNLOAD_PAGE);
      else showWindow();
    });
    note.show();
  } catch (error) {
    // A failed check keeps the app running; the next check tries again.
    console.warn("app update check failed", error);
  }
}

function buildTray(locale: ConnectState["locale"]): void {
  const image = nativeImage.createFromPath(join(resourcesDir, "tray.png"));
  tray = new Tray(image.isEmpty() ? nativeImage.createEmpty() : image);
  const text = STRINGS[locale];
  const menu = Menu.buildFromTemplate(
    trayMenuItems(text).map((item) => ({
      label: item.label,
      click: () => {
        if (item.action === "quit") {
          quitting = true;
          app.quit();
        } else {
          showWindow();
        }
      },
    })),
  );
  tray.setToolTip(text.appName);
  tray.setContextMenu(menu);
  tray.on("click", showWindow);
}

function validToolIds(value: unknown): string[] {
  if (!Array.isArray(value)) return [];
  const known = new Set(TOOLS.map((tool) => tool.id));
  return value.filter((id): id is string => typeof id === "string" && known.has(id));
}

async function start(): Promise<void> {
  const home = homedir();
  const bundled = join(resourcesDir, "cli", CLI_FILE_NAME);
  const cliPath = await ensureCli(bundled, home);
  const env = cliEnv(home);
  const run = createCliRunner(cliPath, env);
  const settingsPath = join(app.getPath("userData"), "settings.json");
  const locale = pickLocale(app.getLocale());

  const controller = new Controller({
    locale,
    run,
    toolDeps: {
      platform: process.platform,
      async download(url) {
        const response = await fetch(url);
        if (!response.ok) throw new Error(`HTTP ${response.status}`);
        return Buffer.from(await response.arrayBuffer());
      },
      async saveScript(name, data) {
        const dir = await mkdtemp(join(tmpdir(), "delegora-connect-"));
        const path = join(dir, name);
        await writeFile(path, data, { mode: 0o700 });
        return path;
      },
      run: (file, args, options) => runProcess(file, args, env, options),
      detect: () => detectTools(run),
    },
    bundledVersion: (await readCliVersion(cliPath)) ?? "",
    loadSettings: () => loadSettings(settingsPath),
    saveSettings: (settings) => saveSettings(settingsPath, settings),
    applySettings: async (settings) => {
      autoUpdater.autoDownload = settings.autoUpdate;
      await applyStartAtLogin(settings.startAtLogin, home);
    },
    openExternal: (url) => {
      const safe = safeExternalUrl(url);
      if (safe) void shell.openExternal(safe);
    },
  });

  controller.subscribe((state) => {
    for (const win of BrowserWindow.getAllWindows()) win.webContents.send(CHANNELS.state, state);
  });

  ipcMain.handle(CHANNELS.getState, () => controller.snapshot);
  ipcMain.handle(CHANNELS.signIn, () => controller.startSignIn());
  ipcMain.handle(CHANNELS.setUpTools, (_event, ids: unknown) => controller.setUpTools(validToolIds(ids)));
  ipcMain.handle(CHANNELS.cancel, () => controller.cancel());
  ipcMain.handle(CHANNELS.refresh, () => controller.refresh());
  ipcMain.handle(CHANNELS.setSetting, (_event, key: unknown, value: unknown) => {
    if ((key === "autoUpdate" || key === "startAtLogin") && typeof value === "boolean") {
      return controller.setSetting(key, value);
    }
    return undefined;
  });
  ipcMain.handle(CHANNELS.updateDaemon, () => controller.updateDaemon());
  ipcMain.handle(CHANNELS.signOut, () => controller.signOut());
  ipcMain.handle(CHANNELS.openExternal, (_event, url: unknown) => {
    const safe = safeExternalUrl(url);
    if (safe) void shell.openExternal(safe);
  });
  ipcMain.handle(CHANNELS.goTo, (_event, screen: unknown) => controller.goTo(screen === "status" ? "status" : "tools"));

  autoUpdater.autoInstallOnAppQuit = true;
  autoUpdater.autoDownload = controller.snapshot.settings.autoUpdate;
  const channel = updaterChannel(process.platform, process.arch);
  if (channel) {
    autoUpdater.channel = channel;
    autoUpdater.allowDowngrade = false;
  }
  autoUpdater.setFeedURL({ provider: "generic", url: APP_DOWNLOADS });

  mainWindow = createWindow();
  buildTray(locale);
  await controller.start();
  setTimeout(() => void checkAppUpdate(controller), 30_000);
  setInterval(() => void checkAppUpdate(controller), UPDATE_CHECK_INTERVAL_MS);
}

// A second launch focuses the running app instead of starting another copy.
if (!app.requestSingleInstanceLock()) {
  app.quit();
} else {
  app.on("second-instance", showWindow);
  app.on("before-quit", () => {
    quitting = true;
  });
  void app.whenReady().then(start);
}
