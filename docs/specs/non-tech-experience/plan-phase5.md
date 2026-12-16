# Delegora Connect Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** A non-technical user downloads Delegora Connect, signs in, picks AI tools to install, and has a working daemon that stays up to date.

**Architecture:** A thin Electron app (`apps/connect`) that only installs and configures; every daemon action goes through the `delegora` CLI. The download server publishes `version.json`, which the CLI, daemon, app and web read instead of the upstream GitHub releases.

**Tech Stack:** Go (CLI, daemon), Electron + electron-vite + electron-builder + electron-updater, React, `@delegora/ui`, Vitest, nginx, GitHub Actions.

**Spec:** [spec-phase5.md](spec-phase5.md). Read both.

## Global Constraints

- The app only installs and configures the daemon: no issues, chat, teams or other work screens.
- Release version is `1.YYMMDD.M` (M = minute of the UTC day of the built commit), the same for CLI, app and `version.json`.
- Platforms per release: macOS 13+ (arm64, x64; dmg, zip), Windows (x64, arm64; NSIS), Linux (x64, arm64; AppImage, deb). CLI for all six. A missing package fails the release.
- Nothing executable is downloaded from the upstream project. Nothing is installed without a click. A daemon binary is replaced only after SHA-256 matches. No restart while a task is running.
- Install commands are constants in the app, HTTPS from the vendor's domain only, never admin rights.
- User-facing copy never says daemon, runtime or CLI, and exists in every locale in `SUPPORTED_LOCALES`.
- Fork-only code lives in fork-owned files; upstream files get one-line hooks; register with `pnpm sync:register`.
- Default tests never run a real installer or agent CLI.
- Public repository: follow "Public Repository Writing" in `AGENTS.md`.

## Review Focus

1. A home directory or Windows user name with spaces or non-ASCII letters: install, detect and start still work (Tasks 7, 9).
2. The network drops mid-download of a tool or an update: the old binary stays, the step shows retry (Tasks 2, 9).
3. A daemon from the command-line install is already running: no second daemon (Task 10).
4. `version.json` is missing, half-written or lists no file for this platform: no update, no broken download button (Tasks 2, 13).
5. The user closes the app during sign-in or install: the child process is killed and reopening starts clean (Task 9).

Execution order: 1–6 (server, CLI, daemon, web source) have no dependency on the app and ship first. 7–11 build the app. 12–15 release it.

---

### Task 1: Release version and `version.json`

**Files:**
- Create: `scripts/release/version.sh`, `scripts/release/version.test.mjs`
- Modify: `scripts/build-daemon-clients.sh`, `Makefile` (targets that build the landing image), `docker-compose.landing.yml`, `docker-compose.selfhost.yml`, `apps/landing/nginx.conf`

**Interfaces:**
- Produces: `bash scripts/release/version.sh [ref]` prints `1.YYMMDD.M`. `downloads/version.json`:
  `{"version":"1.261216.54","files":[{"name":"delegora-cli-linux-amd64.tar.gz","os":"linux","arch":"amd64","sha256":"<64 hex>"}]}`

- [ ] **Step 1: Failing test** in `version.test.mjs` (`node:test`), using a throwaway git repo with `GIT_COMMITTER_DATE`:
  - commit at `2026-12-16T00:54:00Z` → `1.261216.54`
  - commit at `2026-01-02T00:00:00+07:00` → `1.260101.1020`
- [ ] **Step 2:** `node --test scripts/release/version.test.mjs` → FAIL.
- [ ] **Step 3:** Write `version.sh` from `git log -1 --format=%ct`, formatted in UTC with leading zeros stripped from M. In `build-daemon-clients.sh`, default `VERSION` to this script (keep `dev` when there is no `.git`) and write `version.json` after `checksums.txt`. Pass `CLIENT_VERSION` as a build arg from Make and both compose files. In nginx, add `Access-Control-Allow-Origin: *` and `Cache-Control: no-cache` for `= /downloads/version.json`.
- [ ] **Step 4:** Test passes; `bash scripts/build-daemon-clients.sh /tmp/out` gives six entries whose `sha256` equals `checksums.txt`.
- [ ] **Step 5:** Commit `feat(release): publish the daemon version with the downloads`.

### Task 2: CLI reads updates from Delegora

**Files:**
- Create: `server/internal/cli/update_source_fork.go`, `server/internal/cli/update_source_fork_test.go`
- Modify: `server/internal/cli/update.go` (hooks in `FetchLatestRelease`, `fetchReleaseByTag`, `releaseAssetCandidates`)

**Interfaces:**
- Consumes: `version.json` (Task 1).
- Produces: `fetchDelegoraRelease() (*GitHubRelease, error)` — `TagName` is `"v"+version`; assets are each file plus `checksums.txt`, URLs under `DELEGORA_DOWNLOAD_BASE_URL` (default `https://delegora.io.vn/downloads`). Used only when `DELEGORA_RELEASE_API_BASE_URL` is unset, so existing mirror behaviour and tests stay.

- [ ] **Step 1: Failing tests** against `httptest`:
  - `TestFetchLatestReleaseReadsVersionJSON`: tag `v1.261216.54`, asset URL ends `/delegora-cli-linux-amd64.tar.gz`.
  - `TestFetchReleaseByTagRejectsOtherVersion`: asking `v1.261215.1` returns an error.
  - `TestFetchDelegoraReleaseBadInput`: 404, truncated JSON, empty `files`, non-release `version` each return an error.
  - `TestUpdateViaDownloadRejectsBadChecksum`: executable unchanged.
- [ ] **Step 2:** `cd server && go test ./internal/cli/ -run 'Delegora|VersionJSON|ByTag|BadChecksum'` → FAIL.
- [ ] **Step 3:** Implement. Add candidate `delegora-cli-<goos>-<goarch>.<ext>` to `releaseAssetCandidates`. `UpdateViaDownloadWithTimeout` must be testable against a temporary executable path; if it is not, split out `updateBinaryAt(path, targetVersion string, timeout time.Duration)`.
- [ ] **Step 4:** `go test ./internal/cli/ ./cmd/delegora/` passes.
- [ ] **Step 5:** Commit `feat(cli): update from the Delegora download server`.

### Task 3: Daemon reports updates when auto-update is off

**Files:**
- Modify: `server/internal/daemon/auto_update.go`, `health.go`, `daemon.go` (field)
- Test: `server/internal/daemon/auto_update_notify_fork_test.go`

**Interfaces:**
- Produces: `/health` fields `auto_update_enabled` (bool) and `update_available` (string, omitted when none), e.g. `"v1.261217.10"`.

- [ ] **Step 1: Failing tests**, using the existing fetch and `runUpdateFn` seams:
  - disabled + newer release: `update_available` set, `runUpdateFn` not called.
  - disabled + same version or fetch error: field omitted.
  - enabled + newer + idle: `runUpdateFn` called once.
- [ ] **Step 2:** `go test ./internal/daemon/ -run AutoUpdateNotify` → FAIL.
- [ ] **Step 3:** The loop keeps ticking when pulling is disabled but the running version is a release; it then only records the version (`atomic.Pointer[string]`). Desktop-launched daemons keep skipping.
- [ ] **Step 4:** `go test ./internal/daemon/ -run 'AutoUpdate|Health'` passes.
- [ ] **Step 5:** Commit `feat(daemon): report a waiting update`.

### Task 4: Daemon starts without an AI tool

**Files:**
- Modify: `server/internal/cli/config.go`, `server/cmd/delegora/cmd_config.go`, `server/cmd/delegora/cmd_daemon.go`, `server/internal/daemon/daemon.go`
- Test: `server/internal/daemon/allow_no_agents_fork_test.go`, `server/cmd/delegora/cmd_config_test.go`

**Interfaces:**
- Produces: `CLIConfig.AllowNoAgents bool` (`allow_no_agents`), settable with `delegora config set allow_no_agents true`; it sets `daemon.Overrides.AllowNoAgents`.

- [ ] **Step 1: Failing tests:** with the flag and zero agents, startup succeeds and registers nothing; without it, today's error is returned; when a fake agent appears, the discovery round registers it; `config set/show` round-trips the key.
- [ ] **Step 2:** Run → FAIL.
- [ ] **Step 3:** Extend `startupMayProceedWithoutRuntimes` to also accept `errNoWorkspaceRuntimesRegistered` when the flag is on and no agents exist.
- [ ] **Step 4:** `go test ./internal/daemon/ ./cmd/delegora/` passes.
- [ ] **Step 5:** Commit `feat(daemon): allow starting before an AI tool is installed`.

### Task 5: Machine-readable sign-in

**Files:**
- Modify: `server/cmd/delegora/cmd_login.go`, `cmd_auth_device.go`
- Test: `server/cmd/delegora/cmd_auth_device_test.go`

**Interfaces:**
- Produces: `delegora login --output json` prints one JSON object per stdout line: `{"event":"device_code","url":"…/device?code=…","code":"ABCD-EFGH","expires_in":900}`, then `{"event":"signed_in","name":"…","email":"…"}`, or `{"event":"error","message":"…"}`. It never opens a browser and never waits for workspace creation.

- [ ] **Step 1: Failing tests** for the three events against a stub server; default output unchanged.
- [ ] **Step 2–4:** Run (FAIL), implement, run `go test ./cmd/delegora/ -run 'Auth|Login'` (PASS).
- [ ] **Step 5:** Commit `feat(cli): add JSON output to login`.

### Task 6: Web reads the daemon version from Delegora

**Files:**
- Create: `packages/core/runtimes/latest-version.ts`, `latest-version.test.ts`
- Modify: `packages/views/runtimes/components/update-section.tsx`

**Interfaces:**
- Produces: `fetchLatestDaemonVersion(): Promise<string | null>` (zod + `parseWithFallback`, returns `"v1.261216.54"`, cached 10 minutes).

- [ ] **Step 1: Failing tests:** valid manifest; 404, HTML body and missing `version` give `null`.
- [ ] **Step 2–4:** `pnpm --filter @delegora/core exec vitest run runtimes/latest-version` (FAIL), implement and replace the GitHub fetch, rerun core and `update-section` tests (PASS).
- [ ] **Step 5:** Commit `fix(views): check daemon updates on the Delegora server`.

### Task 7: `apps/connect` scaffold and CLI manager

**Files:**
- Create: `apps/connect/{package.json,tsconfig*.json,electron.vite.config.ts,vitest.config.ts,eslint.config.mjs}`, `src/main/{index.ts,cli.ts,cli.test.ts}`, `src/preload/index.ts`, `src/shared/ipc.ts`, `src/renderer/{index.html,src/main.tsx,src/app.tsx}`, `scripts/bundle-cli.mjs`
- Modify: `.github/ci-paths.json`

**Interfaces:**
- Produces:
  - `ensureCli(bundledPath: string, homeDir: string): Promise<string>` — installs to `~/.delegora/bin/delegora[.exe]`; replaces only an older or unreadable copy.
  - `runCli(args: string[], opts?: {onLine?: (line: string) => void; signal?: AbortSignal}): Promise<{code: number; stdout: string; stderr: string}>` — `execFile` without a shell.
  - `ipc.ts`: `ConnectState`, `ToolState = "missing" | "installing" | "needs_login" | "ready" | "failed"`, and the channel names.

- [ ] **Step 1: Failing tests** with fake binaries (shell script; skip the exec cases on Windows): missing → copied; older → replaced; newer → kept; home `"/tmp/x/Nguyễn Văn A"` works.
- [ ] **Step 2–4:** Scaffold following `apps/desktop` config, `productName: "Delegora Connect"`; implement; `pnpm --filter @delegora/connect test typecheck lint` passes.
- [ ] **Step 5:** Commit `feat(connect): scaffold the setup app`.

### Task 8: Tool catalog and detection

**Files:**
- Create: `apps/connect/src/shared/tool-catalog.ts`, `src/main/detect.ts`, plus `.test.ts` for each; `apps/connect/turbo.json` (input `$TURBO_ROOT$/server/internal/daemon/config.go`)

**Interfaces:**
- Produces:
  - `interface Tool { id: string; command: string; name: string; featured: boolean; install: Partial<Record<NodeJS.Platform, {url: string; shell: "sh" | "bash" | "powershell"}>>; login?: string[]; status?: string[]; docsUrl: string }`
  - `TOOLS: Tool[]`
  - `detectTools(): Promise<string[]>` — ids from `runCli(["daemon","probe-runtimes"])`, field `provider_summary`.

- [ ] **Step 1: Failing tests:**
  - featured ids in order: `claude`, `codex`, `antigravity`, `kiro`, with the URLs of spec D8.
  - every command in `defaultAgentCommandNames` (parsed from `config.go`) and every built-in runtime command it appends has an entry.
  - every install URL is `https` on the allowlist of vendor hosts.
  - `detectTools` returns `[]` on non-zero exit or bad JSON.
- [ ] **Step 2–4:** FAIL, implement, PASS. Candidates of spec D9 carry `install` only after Task 15 verifies them; until then only `docsUrl`.
- [ ] **Step 5:** Commit `feat(connect): catalog and detect AI tools`.

### Task 9: Install and sign in to a tool

**Files:**
- Create: `apps/connect/src/main/{install.ts,tool-session.ts}` and tests

**Interfaces:**
- Consumes: `Tool`, `ToolState`.
- Produces: `setUpTool(tool: Tool, deps: ToolDeps, onState: (s: ToolState, detail?: string) => void, signal: AbortSignal): Promise<ToolState>` where `ToolDeps = {download(url): Promise<Buffer>; run(file, args, opts): Promise<{code, output}>; detect(): Promise<string[]>}`.

- [ ] **Step 1: Failing tests** with fake deps:
  - success: `installing` → `needs_login` → `ready`.
  - download fails → `failed`, nothing run.
  - installer exits 0 but tool not detected → `failed`.
  - no `status` command: login exit 0 → `ready`.
  - abort during install or login kills the child and ends `missing`.
  - one tool failing leaves a queued second tool to run.
  - a temp and home directory with spaces and non-ASCII letters: the script path reaches the interpreter intact.
- [ ] **Step 2–4:** FAIL, implement, PASS. Download the script to a temp file and run it with the interpreter as an argument (no `curl | sh`); add `~/.local/bin` to `PATH` for detect and login. If login prints a URL, emit it as `detail` and open it; forward a pasted code to the child's stdin.
- [ ] **Step 5:** Commit `feat(connect): install and sign in to AI tools`.

### Task 10: Sign-in, daemon control and screens

**Files:**
- Create: `apps/connect/src/main/{auth.ts,daemon.ts,ipc.ts,settings.ts}` with tests; `src/renderer/src/screens/{sign-in,tools,status}.tsx` with tests; `src/renderer/locales/<locale>.json`

**Interfaces:**
- Produces:
  - `signIn(onCode): Promise<{email: string}>` (Task 5 events), `signOut()` (`delegora auth logout`).
  - `ensureDaemon()`: `config set allow_no_agents true`, then `daemon start`; a running daemon from another binary is restarted only when `active_task_count` is 0; then `daemon autostart enable`.
  - `health(): Promise<Health | null>` including `update_available`, `auto_update_enabled`, `agents`, `skipped_agents`.

- [ ] **Step 1: Failing tests** with a fake `runCli`: the command order above; no second `daemon start` when healthy; busy daemon not restarted; tools screen shows four featured tools, "Loại khác" reveals the rest, a detected tool shows as ready and allows continuing; status screen offers no work features, only the sections of spec §5 and "Mở Delegora".
- [ ] **Step 2–4:** FAIL, implement with `@delegora/ui` components, PASS. First screen states the tools run on this computer with the user's permissions, and that start-at-login is on.
- [ ] **Step 5:** Commit `feat(connect): sign-in, setup and status screens`.

### Task 11: Updates and tray

**Files:**
- Create: `apps/connect/src/main/{updates.ts,tray.ts}`, `updates.test.ts`
- Modify: `src/main/{index.ts,settings.ts}`, `screens/status.tsx`

**Interfaces:**
- Produces: `AppSettings = {autoUpdate: boolean; startAtLogin: boolean}` (both default `true`); `setAutoUpdate(on)` also runs `config set disable_auto_update <!on>` and restarts the daemon when idle; `updateDaemonNow()` runs `delegora update`.

- [ ] **Step 1: Failing tests:** on → updater `autoDownload` true; off → available update shows a notification, downloads nothing; button runs `delegora update`; unsigned macOS and deb open the download page instead of installing; check at start and every 6 hours; updater error keeps the app running.
- [ ] **Step 2–4:** FAIL, implement (`electron-updater` generic provider `https://delegora.io.vn/downloads/app`; Windows arm64 and macOS x64 channels as in `apps/desktop/src/main/updater.ts`; Linux login item via `~/.config/autostart`), PASS.
- [ ] **Step 5:** Commit `feat(connect): update the app and the daemon`.

### Task 12: Build and publish all three platforms

**Files:**
- Create: `apps/connect/electron-builder.yml`, `apps/connect/scripts/package.mjs`, `.github/workflows/connect-release-fork.yml`, `scripts/release/sync-app-downloads.sh`, `sync-app-downloads.test.sh`
- Modify: `docker-compose.landing.yml`, `docker-compose.selfhost.yml` (mount `downloads/app`), `apps/landing/nginx.conf`, `.gitignore`

**Interfaces:**
- Produces: `/downloads/app/` with installers, `latest.yml`, `latest-arm64.yml`, `latest-mac.yml`, `latest-x64-mac.yml`, `latest-linux.yml`, `latest-linux-arm64.yml`, `SHA256SUMS`.

- [ ] **Step 1: Failing test** `sync-app-downloads.test.sh` with a local file source: success publishes; checksum mismatch or a missing platform publishes nothing and keeps the old files; manifests are written last.
- [ ] **Step 2–3:** Workflow: `workflow_dispatch`, matrix `macos-latest`, `windows-latest`, `ubuntu-latest`; `CLIENT_VERSION` from `version.sh`; sign when `CSC_LINK` (and `APPLE_*`) secrets exist, else macOS `identity: "-"`; a final job checks every package of spec D16 and creates release `app-v<version>`. Script pulls that release into the served directory.
- [ ] **Step 4:** `bash scripts/release/sync-app-downloads.test.sh` passes; `pnpm test:scripts` passes; a local Linux package run produces the AppImage and deb.
- [ ] **Step 5:** Commit `ci(connect): build and publish for macOS, Windows and Linux`.

### Task 13: Download button on the web and landing

**Files:**
- Create: `packages/core/runtimes/connect-download.ts` with test
- Modify: `packages/views/onboarding/steps/step-platform-fork.tsx` and its test, `apps/landing/src/components/DaemonClient.astro`, `apps/landing/src/i18n/{vi,en}.ts`, onboarding locales, any welcome copy that mentions a desktop app

**Interfaces:**
- Produces: `pickConnectDownload(manifests, os, arch): {url: string; signed: boolean} | null`; `useConnectDownload()`.

- [ ] **Step 1: Failing tests:** correct file for each of the six pairs (macOS default arm64); missing or unreadable manifest → `null` → button hidden and command-line steps shown; unsigned notice for the matching OS; after clicking, the step shows the waiting state and advances when a runtime appears.
- [ ] **Step 2–4:** FAIL, implement (manifests are read from `/downloads/app/`; add CORS for them in nginx; the release records `signed` in `release.json`), PASS with `pnpm --filter @delegora/views exec vitest run onboarding locales`.
- [ ] **Step 5:** Commit `feat(onboarding): download Delegora Connect`.

### Task 14: Docs and fork registration

**Files:**
- Modify: `apps/docs/content/docs/{daemon-runtimes,install-agent-runtime}*.mdx` (every locale), `AGENTS.md` (package table and `conventions*.mdx`)

- [ ] **Step 1:** Document the app, auto-update and the four tools; add `apps/connect` to the package table.
- [ ] **Step 2:** `pnpm sync:register` for the new fork features; `pnpm sync:register --check` lists nothing.
- [ ] **Step 3:** `pnpm typecheck && pnpm lint && pnpm test`, `make test`, `pnpm catalog:check`, `git diff --check`.
- [ ] **Step 4:** Commit `docs: add Delegora Connect`.

### Task 15: Real-machine verification (needs clean VMs of the three systems)

- [ ] For each installer of spec D8 and D9: installs without keyboard prompts, command is detected afterwards, login works from the app. Passing D9 entries get `install` in the catalog; failing D8 entries on a platform fall back to the guide.
- [ ] Claude Code on clean Windows: whether Git for Windows is needed; if so, the Windows step installs or links it.
- [ ] How to tell Antigravity is signed in; record the command in the catalog.
- [ ] Daemon replaces its own running binary on Windows, macOS and Linux (publish two versions in a test download directory via `DELEGORA_DOWNLOAD_BASE_URL`).
- [ ] Full path on each OS: web → download → install → sign in → tool → first task done → reboot → still online.
- [ ] Record results in `docs/specs/non-tech-experience/evidence/` and update the spec where reality differs. The download button appears once `/downloads/app/` is published, so publish only after this task passes.
