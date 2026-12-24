#!/usr/bin/env node
// node e2e/sdlc-audit/build-fixture.mjs <out>: a git repository of the demo project with
// the tags v1.0.0 and v1.1.0. The commit ids are the same on every machine.
import { execFileSync } from "node:child_process";
import { cpSync, existsSync, mkdirSync, readdirSync, rmSync, writeFileSync } from "node:fs";
import { dirname, join, resolve } from "node:path";
import { fileURLToPath } from "node:url";
import { dossier } from "./dossier.mjs";

const here = dirname(fileURLToPath(import.meta.url));

export function build(out) {
  if (existsSync(out) && readdirSync(out).length) throw new Error(`${out} is not empty`);
  mkdirSync(out, { recursive: true });
  const git = (date, ...args) =>
    execFileSync("git", ["-c", "commit.gpgsign=false", "-c", "tag.gpgsign=false", "-c", "core.autocrlf=false", "-c", "core.hooksPath=/dev/null", ...args], {
      cwd: out,
      encoding: "utf8",
      env: {
        ...process.env,
        GIT_CONFIG_GLOBAL: "/dev/null",
        GIT_AUTHOR_NAME: "Demo", GIT_AUTHOR_EMAIL: "demo@example.com", GIT_AUTHOR_DATE: date,
        GIT_COMMITTER_NAME: "Demo", GIT_COMMITTER_EMAIL: "demo@example.com", GIT_COMMITTER_DATE: date,
      },
    });
  git("", "init", "-q", "-b", "main");
  for (const [dir, version, date] of [["v1", "1.0.0", "2025-03-01T00:00:00Z"], ["v2", "1.1.0", "2025-09-01T00:00:00Z"]]) {
    for (const name of readdirSync(out)) if (name !== ".git") rmSync(join(out, name), { recursive: true });
    cpSync(join(here, "fixture", dir), out, { recursive: true });
    for (const [name, content] of Object.entries(dossier(version))) {
      const file = join(out, "dossier", name);
      mkdirSync(dirname(file), { recursive: true });
      writeFileSync(file, content);
    }
    git(date, "add", "-A");
    git(date, "commit", "-q", "-m", `Release ${version}`);
    git(date, "tag", `v${version}`);
  }
  return out;
}

if (process.argv[1] && resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
  if (!process.argv[2]) {
    console.error("usage: build-fixture.mjs <out>");
    process.exit(1);
  }
  console.log(build(resolve(process.argv[2])));
}
