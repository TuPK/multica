// Single source of the fork's display-name rule (docs/fork-branding.md): text people
// read says Delegora, identifiers keep multica. The merge drivers, the post-merge
// rebrand pass and `brand:check` all use these functions, so they cannot disagree.
//
// canon() maps both spellings to the upstream spelling so that a fork file and an
// upstream file can be compared and merged without brand noise. brand() is the
// reverse and applies only where the rule says display text.

/** Upstream spelling of the product name in prose. */
export const UPSTREAM_NAME = "Multica";
/** The fork's display name. */
export const FORK_NAME = "Delegora";

// A bare `Multica` is display text unless it is part of something that must keep the
// upstream spelling: an identifier or header (`X-Multica-Id`, `Multica-Workspace`,
// `MulticaFoo`, `Multica_x`), a path or domain (`/Multica`, `.Multica`), the dev app
// name `Multica Canary`, the licence name `Multica License`, or a copyright holder
// line. `@multica/core` is lowercase, so only `@Multica Bot`-style mentions reach here.
// The packaged desktop app is `Delegora.app`, so `/Multica.app` is display text too.
const DISPLAY = new RegExp(
  "(?<![-/.\\w©])(?<!© )(?<!Copyright \\d{4} )(?<!\\(c\\) )" +
    UPSTREAM_NAME +
    "(?![-\\w])(?! Canary)(?! License)" +
    "|(?<![-.\\w])" +
    UPSTREAM_NAME +
    "(?=\\.app\\b)",
  "g",
);

// The CLI binary and its commands are display text too: `multica login` is what a
// person types, so the fork ships it as `delegora login`. A `multica` that is part of a
// path, import, env var or config dir stays (`~/.multica`, `server/cmd/multica`,
// `github.com/multica-ai/multica`, `MULTICA_TOKEN`). Only a command token is matched: the
// word followed by a space and a subcommand, flag or format verb, a backticked bare word,
// or the cobra `Use:` name.
const CLI_COMMAND_UPSTREAM =
  /(?<![\w@./$:-])(?<!profile )multica(?=(?! profile\b)[ ](?:[a-z%{$<\[-]))|(?<=`)multica(?=`(?! profile))|(?<=\bUse:\s+")multica(?=")/g;
const CLI_COMMAND_FORK =
  /(?<![\w@./$:-])(?<!profile )delegora(?=(?! profile\b)[ ](?:[a-z%{$<\[-]))|(?<=`)delegora(?=`(?! profile))|(?<=\bUse:\s+")delegora(?=")/g;

export const canon = (text) => text.split(FORK_NAME).join(UPSTREAM_NAME);
export const brand = (text) => text.replace(DISPLAY, FORK_NAME);
export const canonCli = (text) => text.replace(CLI_COMMAND_FORK, "multica");
export const brandCli = (text) => text.replace(CLI_COMMAND_UPSTREAM, "delegora");

/** Surfaces a person reads; `brand:check` reports a bare `Multica` in these. */
export const DISPLAY_SURFACES = [
  /^packages\/views\/locales\/.+\.json$/,
  /^apps\/mobile\/locales\/.+\.json$/,
  /^apps\/web\/features\/landing\/i18n\/.+\.ts$/,
  /^README[^/]*\.md$/,
  /^SELF_HOSTING[^/]*\.md$/,
  /^apps\/docs\/content\/.+\.mdx?$/,
];

export const isDisplaySurface = (path) => DISPLAY_SURFACES.some((re) => re.test(path));

/**
 * Files where the CLI command rule applies: reader-facing text, the agent skill and
 * prompt catalog, install and build scripts, the Makefile, and the CLI's own Go code
 * (its help, errors and printed commands).
 */
export const CLI_SURFACES = [
  /^Makefile$/,
  /^scripts\/.+\.(sh|ps1|mjs|js|ts)$/,
  /^catalog\//,
  /^server\/(cmd\/multica|internal\/cli|internal\/daemon)\//,
  /^apps\/(web|desktop|mobile|docs|landing)\/.+\.(tsx?|jsx?|mjs|astro|mdx?)$/,
  /^packages\/.+\.(tsx?|jsx?)$/,
  /^server\/.+\.(go|md|json|tmpl|txt)$/,
];

// The sync tooling itself quotes upstream spellings in its rules and fixtures, so it is never a surface.
export const isCliSurface = (path) =>
  !path.startsWith("scripts/sync/") && (CLI_SURFACES.some((re) => re.test(path)) || isDisplaySurface(path));

/** Brand a file's text by path: prose always, command tokens where the file is a CLI surface. */
export function brandFor(path, text) {
  const branded = brand(text);
  return path && isCliSurface(path) ? brandCli(branded) : branded;
}

/** Canonical (upstream) spelling of a file's text, for comparing fork and upstream lines. */
export function canonFor(path, text) {
  const plain = canon(text);
  return path && isCliSurface(path) ? canonCli(plain) : plain;
}

/**
 * Lines the rules would rename: [{line, text}]. Covers bare `Multica` on display
 * surfaces and command tokens (`multica login`) on display and CLI surfaces.
 */
export function bareUpstreamName(text, path = "") {
  const out = [];
  const checkProse = path === "" || isDisplaySurface(path);
  const checkCli = path === "" || isCliSurface(path);
  text.split("\n").forEach((line, i) => {
    const prose = checkProse && brand(line) !== line;
    const cli = checkCli && brandCli(line) !== line;
    if (prose || cli) out.push({ line: i + 1, text: line.trim().slice(0, 160) });
  });
  return out;
}
