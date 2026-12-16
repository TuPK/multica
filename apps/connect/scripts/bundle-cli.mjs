#!/usr/bin/env node
// Copies the delegora CLI that this app ships into resources/cli/, where
// electron-builder packs it from (see electron-builder.yml, extraResources).
//
// Source: DELEGORA_CLI_SOURCE (a built delegora executable for the target
// platform), default ../../server/bin/delegora (.exe on Windows). Build it with
// `make build` or scripts/build-daemon-clients.sh before packaging.
import { copyFile, mkdir, chmod } from "node:fs/promises";
import { fileURLToPath } from "node:url";
import { dirname, join } from "node:path";

const here = dirname(fileURLToPath(import.meta.url));
const appDir = join(here, "..");
const exe = process.platform === "win32" ? "delegora.exe" : "delegora";
const source =
  process.env.DELEGORA_CLI_SOURCE || join(appDir, "..", "..", "server", "bin", exe);
const destDir = join(appDir, "resources", "cli");
const dest = join(destDir, exe);

await mkdir(destDir, { recursive: true });
await copyFile(source, dest);
if (process.platform !== "win32") await chmod(dest, 0o755);
console.log(`bundled ${source} -> ${dest}`);
