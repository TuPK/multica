#!/usr/bin/env node
import { execFileSync } from "node:child_process";
import { createHash } from "node:crypto";
import { chmod, mkdir, readFile, rename, rm, writeFile } from "node:fs/promises";
import { homedir } from "node:os";
import { dirname, join } from "node:path";
import { fileURLToPath, pathToFileURL } from "node:url";

const PLATFORM_KEYS = {
  "linux-x64": "linux-amd64",
  "linux-arm64": "linux-arm64",
  "darwin-x64": "darwin-amd64",
  "darwin-arm64": "darwin-arm64",
  "win32-x64": "windows-amd64",
};

const notRun = (reason) => ({ ok: false, status: "NOT_RUN", class: "tooling", reason });
const sha256 = (buf) => createHash("sha256").update(buf).digest("hex");

function versionMatches(file, version) {
  try {
    const out = execFileSync(file, ["--version"], { timeout: 10_000, encoding: "utf8" });
    return (out.split("\n")[0] ?? "").includes(`open-code-review ${version} `);
  } catch {
    return false;
  }
}

async function readIfExists(file) {
  try {
    return await readFile(file);
  } catch {
    return null;
  }
}

export async function ensureOcrBinary({ pin, home, platform, arch, releaseBase } = {}) {
  try {
    pin ??= JSON.parse(await readFile(join(dirname(fileURLToPath(import.meta.url)), "ocr-pin.json"), "utf8"));
    const key = PLATFORM_KEYS[`${platform ?? process.platform}-${arch ?? process.arch}`];
    const entry = key && pin.platforms?.[key];
    if (!entry) return notRun(`unsupported platform ${platform ?? process.platform}-${arch ?? process.arch}`);

    const target = join(home ?? homedir(), ".delegora", "tools", "ocr", pin.version, entry.asset);
    const part = `${target}.part`;

    const cached = await readIfExists(target);
    if (cached) {
      if (sha256(cached) === entry.sha256 && versionMatches(target, pin.version)) {
        return { ok: true, path: target, downloaded: false };
      }
      await rm(target, { force: true });
    }

    await mkdir(dirname(target), { recursive: true });
    try {
      const res = await fetch(`${releaseBase ?? pin.releaseBase}/${entry.asset}`, { signal: AbortSignal.timeout(300_000) });
      if (!res.ok) throw new Error(`download failed: HTTP ${res.status}`);
      await writeFile(part, Buffer.from(await res.arrayBuffer()));
    } catch (err) {
      await rm(part, { force: true });
      return notRun(`download failed: ${err?.message ?? err}`);
    }

    // Verify the checksum before the file can be executed or chmod-ed.
    if (sha256(await readFile(part)) !== entry.sha256) {
      await rm(part, { force: true });
      return notRun("checksum mismatch");
    }
    // The .part name keeps a partial download from ever being mistaken for a cached binary.
    await rename(part, target);
    if (process.platform !== "win32") await chmod(target, 0o755);
    if (!versionMatches(target, pin.version)) {
      await rm(target, { force: true });
      return notRun(`downloaded binary does not report open-code-review ${pin.version}`);
    }
    return { ok: true, path: target, downloaded: true };
  } catch (err) {
    return notRun(String(err?.message ?? err));
  }
}

if (import.meta.url === pathToFileURL(process.argv[1] ?? "").href) {
  console.log(JSON.stringify(await ensureOcrBinary()));
}
