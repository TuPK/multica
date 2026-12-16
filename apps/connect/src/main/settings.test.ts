import { mkdtemp, readFile, rm, writeFile } from "node:fs/promises";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { afterEach, beforeEach, describe, expect, it } from "vitest";
import { DEFAULT_SETTINGS, loadSettings, parseSettings, saveSettings } from "./settings";

describe("parseSettings", () => {
  it("turns both switches on when nothing is saved", () => {
    expect(parseSettings(undefined)).toEqual({ autoUpdate: true, startAtLogin: true });
    expect(DEFAULT_SETTINGS).toEqual({ autoUpdate: true, startAtLogin: true });
  });

  it("keeps a saved value and defaults the rest", () => {
    expect(parseSettings({ autoUpdate: false })).toEqual({ autoUpdate: false, startAtLogin: true });
  });

  it("ignores values of the wrong type", () => {
    expect(parseSettings({ autoUpdate: "no", startAtLogin: 0 })).toEqual({ autoUpdate: true, startAtLogin: true });
  });
});

describe("settings file", () => {
  let dir: string;

  beforeEach(async () => {
    dir = await mkdtemp(join(tmpdir(), "connect settings Nguyễn-"));
  });

  afterEach(async () => {
    await rm(dir, { recursive: true, force: true });
  });

  it("returns the defaults when the file is missing", async () => {
    await expect(loadSettings(join(dir, "settings.json"))).resolves.toEqual(DEFAULT_SETTINGS);
  });

  it("returns the defaults when the file is damaged", async () => {
    const path = join(dir, "settings.json");
    await writeFile(path, "{ not json");
    await expect(loadSettings(path)).resolves.toEqual(DEFAULT_SETTINGS);
  });

  it("round-trips a saved choice", async () => {
    const path = join(dir, "Nguyễn Văn A", "settings.json");
    await saveSettings(path, { autoUpdate: false, startAtLogin: false });

    await expect(loadSettings(path)).resolves.toEqual({ autoUpdate: false, startAtLogin: false });
    expect(JSON.parse(await readFile(path, "utf8"))).toEqual({ autoUpdate: false, startAtLogin: false });
  });
});
