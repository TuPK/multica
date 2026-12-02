import assert from "node:assert/strict";
import { existsSync, readFileSync } from "node:fs";
import { describe, it } from "node:test";
import { INSTALL_ORIGIN, installCommands } from "./install.ts";

const publicDir = new URL("../../public/", import.meta.url);

describe("installCommands", () => {
  it("gives each operating system exactly one command", () => {
    assert.deepEqual(Object.keys(installCommands).sort(), ["linux", "macos", "windows"]);
  });

  it("uses the shell installer on macOS and Linux and the PowerShell installer on Windows", () => {
    assert.equal(installCommands.macos.command, `curl -fsSL ${INSTALL_ORIGIN}/install.sh | sh`);
    assert.equal(installCommands.linux.command, installCommands.macos.command);
    assert.equal(installCommands.windows.command, `irm ${INSTALL_ORIGIN}/install.ps1 | iex`);
  });

  it("links to a script that is served from public/", () => {
    for (const { scriptPath } of Object.values(installCommands)) {
      assert.ok(existsSync(new URL(`.${scriptPath}`, publicDir)), `${scriptPath} is missing from public/`);
    }
  });

  it("makes both scripts download from the origin that serves the archives", () => {
    for (const file of ["install.sh", "install.ps1"]) {
      const text = readFileSync(new URL(file, publicDir), "utf8");
      assert.ok(text.includes(`${INSTALL_ORIGIN}/downloads`), `${file} must default to ${INSTALL_ORIGIN}/downloads`);
    }
  });
});
