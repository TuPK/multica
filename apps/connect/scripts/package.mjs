#!/usr/bin/env node
// Builds Delegora Connect for one platform and architecture, and assembles a release
// from those builds.
//
//   node scripts/package.mjs build --os mac --arch arm64 --version 1.261216.70 --out dist/mac-arm64
//   node scripts/package.mjs assemble --version 1.261216.70 --out release dist/mac-arm64 dist/win-x64
//
// build: compiles the delegora CLI for the target and bundles it into resources/cli, writes
// resources/release.json (the app reads its signed flag from it), runs electron-vite, then
// electron-builder for that one target. Renames electron-builder's update feed to the name
// the app's updater reads (TARGETS), and writes release-entry.json beside the installers.
// Run `pnpm catalog:build` first: the CLI embeds generated catalog data.
//
// assemble: checks that every target of the release was built, copies the installers and
// feeds into one directory, and writes release.json (read by the web app) and SHA256SUMS
// (checked by scripts/release/sync-app-downloads.sh).
//
// Signing: with CSC_LINK, Windows is signed, and macOS is signed and notarized when the
// notarization credentials are set. Without CSC_LINK, macOS is signed ad hoc and Windows is
// left unsigned.

import { spawnSync } from "node:child_process";
import { createHash } from "node:crypto";
import {
  copyFileSync,
  existsSync,
  mkdirSync,
  mkdtempSync,
  readFileSync,
  readdirSync,
  renameSync,
  rmSync,
  statSync,
  writeFileSync,
} from "node:fs";
import { tmpdir } from "node:os";
import { dirname, join, resolve } from "node:path";
import { parseArgs } from "node:util";
import { fileURLToPath, pathToFileURL } from "node:url";

const here = dirname(fileURLToPath(import.meta.url));
const appDir = resolve(here, "..");
const serverDir = resolve(appDir, "..", "..", "server");

// Every release ships these six packages (spec D16). `manifest` is the name the app's
// updater reads for that platform: updaterChannel() in src/main/updates.ts gives the
// channel for the two that need one, and electron-updater adds the platform suffix.
export const TARGETS = [
  { os: "mac", arch: "arm64", exts: ["dmg", "zip"], primary: "dmg", manifest: "latest-mac.yml" },
  { os: "mac", arch: "x64", exts: ["dmg", "zip"], primary: "dmg", manifest: "latest-x64-mac.yml" },
  { os: "win", arch: "x64", exts: ["exe"], primary: "exe", manifest: "latest.yml" },
  { os: "win", arch: "arm64", exts: ["exe"], primary: "exe", manifest: "latest-arm64.yml" },
  { os: "linux", arch: "x64", exts: ["AppImage", "deb"], primary: "AppImage", manifest: "latest-linux.yml" },
  { os: "linux", arch: "arm64", exts: ["AppImage", "deb"], primary: "AppImage", manifest: "latest-linux-arm64.yml" },
];

const BUILDER_OS_FLAG = { mac: "--mac", win: "--win", linux: "--linux" };
const GO_OS = { mac: "darwin", win: "windows", linux: "linux" };
const GO_ARCH = { x64: "amd64", arm64: "arm64" };

export function findTarget(os, arch) {
  const target = TARGETS.find((t) => t.os === os && t.arch === arch);
  if (!target) throw new Error(`unsupported target ${os}/${arch}`);
  return target;
}

export function notarizationConfigured(env) {
  const appleId = env.APPLE_ID && env.APPLE_APP_SPECIFIC_PASSWORD && env.APPLE_TEAM_ID;
  const apiKey = env.APPLE_API_KEY && env.APPLE_API_KEY_ID && env.APPLE_API_ISSUER;
  return Boolean(appleId || apiKey);
}

// Whether the installer for this platform is signed (and, on macOS, notarized). The app
// relies on this to decide whether it may install an update itself.
export function isSigned(os, env) {
  if (os === "linux") return false;
  if (os === "win") return Boolean(env.CSC_LINK);
  return Boolean(env.CSC_LINK) && notarizationConfigured(env);
}

// The electron-builder flags for one target. Without a certificate, macOS is ad-hoc signed
// and Windows does not search the certificate store.
export function builderArgs({ os, arch, version, outDir }, env) {
  const args = [BUILDER_OS_FLAG[os], `--${arch}`, "--publish", "never"];
  args.push(`-c.extraMetadata.version=${version}`, `-c.directories.output=${outDir}`);
  if (os === "mac" && !env.CSC_LINK) args.push("-c.mac.identity=-");
  return args;
}

// Checks the per-target entries of one release and lays out its release.json. Returns the
// errors instead of throwing, so the caller can list every problem at once.
export function assembleRelease(entries, version) {
  const errors = [];
  const byTarget = new Map();
  for (const entry of entries) {
    const key = `${entry.os}-${entry.arch}`;
    if (!TARGETS.some((t) => t.os === entry.os && t.arch === entry.arch)) {
      errors.push(`unknown target ${key}`);
      continue;
    }
    if (entry.version !== version) {
      errors.push(`${key} was built for ${entry.version}, not ${version}`);
    }
    byTarget.set(key, entry);
  }

  const platforms = [];
  for (const target of TARGETS) {
    const key = `${target.os}-${target.arch}`;
    const entry = byTarget.get(key);
    if (!entry) {
      errors.push(`missing ${key}`);
      continue;
    }
    for (const ext of target.exts) {
      if (!entry.files.some((f) => f.endsWith(`.${ext}`))) errors.push(`${key} has no .${ext}`);
    }
    if (!entry.files.includes(target.manifest)) errors.push(`${key} has no ${target.manifest}`);
    platforms.push({
      os: target.os,
      arch: target.arch,
      signed: entry.signed === true,
      primary: entry.files.find((f) => f.endsWith(`.${target.primary}`)) ?? null,
      files: [...entry.files].sort(),
    });
  }
  return { errors, release: { version, platforms } };
}

function run(command, args, options = {}) {
  const result = spawnSync(command, args, {
    stdio: "inherit",
    // pnpm is a .cmd file on Windows, which only runs through the shell. The
    // shell joins args without quoting, so other commands must not use it.
    shell: process.platform === "win32" && command === "pnpm",
    ...options,
  });
  if (result.status !== 0) {
    throw new Error(`${command} ${args.join(" ")} failed (exit ${result.status ?? result.signal})`);
  }
}

function buildCli({ os, arch, version }, env) {
  const exe = os === "win" ? "delegora.exe" : "delegora";
  const work = mkdtempSync(join(tmpdir(), "connect-cli-"));
  try {
    const source = join(work, exe);
    run("go", ["build", "-trimpath", "-ldflags", `-s -w -X main.version=${version}`, "-o", source, "./cmd/delegora"], {
      cwd: serverDir,
      env: { ...env, CGO_ENABLED: "0", GOOS: GO_OS[os], GOARCH: GO_ARCH[arch] },
    });
    run(process.execPath, [join(here, "bundle-cli.mjs")], {
      cwd: appDir,
      env: { ...env, DELEGORA_CLI_SOURCE: source },
    });
  } finally {
    rmSync(work, { recursive: true, force: true });
  }
}

// An empty secret (CSC_LINK set to "") must count as unset: electron-builder resolves an
// empty certificate path to the project directory and fails.
export function withoutEmptyValues(env) {
  return Object.fromEntries(Object.entries(env).filter(([, value]) => value !== ""));
}

// Builds one target and returns the entry that assemble needs.
export function build({ os, arch, version, out }, input = process.env) {
  const env = withoutEmptyValues(input);
  const target = findTarget(os, arch);
  const signed = isSigned(os, env);
  const outDir = resolve(appDir, out);
  rmSync(outDir, { recursive: true, force: true });

  mkdirSync(join(appDir, "resources"), { recursive: true });
  writeFileSync(join(appDir, "resources", "release.json"), `${JSON.stringify({ signed })}\n`);
  buildCli({ os, arch, version }, env);

  run("pnpm", ["exec", "electron-vite", "build"], { cwd: appDir, env });
  const builderEnv = env.CSC_LINK ? env : { ...env, CSC_IDENTITY_AUTO_DISCOVERY: "false" };
  run("pnpm", ["exec", "electron-builder", ...builderArgs({ os, arch, version, outDir }, env)], {
    cwd: appDir,
    env: builderEnv,
  });

  // electron-builder writes one feed per build, named after the platform only.
  const feeds = readdirSync(outDir).filter((name) => /^latest.*\.yml$/.test(name));
  if (feeds.length !== 1) throw new Error(`expected one update feed in ${outDir}, found ${feeds.length}`);
  if (feeds[0] !== target.manifest) renameSync(join(outDir, feeds[0]), join(outDir, target.manifest));

  const installers = readdirSync(outDir).filter((name) => {
    if (name === target.manifest) return true;
    return target.exts.some((ext) => name.endsWith(`.${ext}`)) && statSync(join(outDir, name)).isFile();
  });
  // Keep the installers and feed; drop the unpacked app and electron-builder's debug files.
  for (const name of readdirSync(outDir)) {
    if (!installers.includes(name) && name !== "release-entry.json") {
      rmSync(join(outDir, name), { recursive: true, force: true });
    }
  }
  const entry = { os, arch, version, signed, files: installers };
  writeFileSync(join(outDir, "release-entry.json"), `${JSON.stringify(entry, null, 2)}\n`);
  return entry;
}

function sha256(path) {
  return createHash("sha256").update(readFileSync(path)).digest("hex");
}

// Gathers the builds into one release directory: installers, feeds, release.json, SHA256SUMS.
export function assemble({ version, out, buildDirs }) {
  const entries = buildDirs.map((dir) => {
    const file = join(resolve(dir), "release-entry.json");
    if (!existsSync(file)) throw new Error(`no release-entry.json in ${dir}`);
    return { ...JSON.parse(readFileSync(file, "utf8")), dir: resolve(dir) };
  });
  const { errors, release } = assembleRelease(entries, version);
  if (errors.length > 0) throw new Error(`release ${version} is incomplete:\n  ${errors.join("\n  ")}`);

  const outDir = resolve(out);
  mkdirSync(outDir, { recursive: true });
  const seen = new Set();
  for (const entry of entries) {
    for (const file of entry.files) {
      if (seen.has(file)) throw new Error(`two builds produced ${file}`);
      seen.add(file);
      copyFileSync(join(entry.dir, file), join(outDir, file));
    }
  }
  writeFileSync(join(outDir, "release.json"), `${JSON.stringify(release, null, 2)}\n`);

  const names = [...seen, "release.json"].sort();
  const sums = names.map((name) => `${sha256(join(outDir, name))}  ${name}\n`).join("");
  writeFileSync(join(outDir, "SHA256SUMS"), sums);
  return { outDir, names: [...names, "SHA256SUMS"] };
}

function main(argv) {
  const { positionals, values } = parseArgs({
    args: argv.slice(2),
    allowPositionals: true,
    options: {
      os: { type: "string" },
      arch: { type: "string" },
      version: { type: "string" },
      out: { type: "string" },
    },
  });
  const [command, ...dirs] = positionals;
  if (!values.version || !values.out) throw new Error("--version and --out are required");

  if (command === "build") {
    if (!values.os || !values.arch) throw new Error("build needs --os and --arch");
    const entry = build({ os: values.os, arch: values.arch, version: values.version, out: values.out });
    console.log(`built ${entry.os}/${entry.arch}: ${entry.files.join(", ")}`);
  } else if (command === "assemble") {
    if (dirs.length === 0) throw new Error("assemble needs the build directories");
    const { outDir, names } = assemble({ version: values.version, out: values.out, buildDirs: dirs });
    console.log(`assembled ${names.length} files in ${outDir}`);
  } else {
    throw new Error("usage: package.mjs build|assemble --version V --out DIR [...]");
  }
}

if (process.argv[1] && import.meta.url === pathToFileURL(resolve(process.argv[1])).href) {
  try {
    main(process.argv);
  } catch (err) {
    console.error(`[package] ${err.message}`);
    process.exit(1);
  }
}
