# Fork branding: Delegora

This fork ships under the **Delegora** name. Product text, the CLI binary, and
the identifiers that belong to this fork say `delegora`. A small set of names
stays `multica` because it refers to something that exists outside this
repository or already holds data.

## Renamed to Delegora

- The PostgreSQL database and role: `delegora` (`POSTGRES_DB`, `POSTGRES_USER`, `DATABASE_URL`, CI). The local dev database was renamed from `multica` to `delegora`.

- UI copy, i18n bundles, emails, notifications, and error or CLI messages a user sees
- The CLI and daemon binary and its commands (`delegora login`, `delegora daemon start`)
- Go module path owner `github.com/TuPK/multica/server` is kept; the packages inside it are `delegora`-named where they are ours (`server/cmd/delegora`)
- npm scope `@delegora/*`, env vars `DELEGORA_*`, config dir `.delegora/`
- HTTP headers and git trailers (`X-Delegora-*`, `Delegora-Workspace`, `Delegora-Agent`)
- Cookies, storage keys, metric names, and the desktop app name
- Domain `multica.ai` becomes `delegora.io.vn` in code, docs, and config

## Kept as `multica`

- The database password value in `POSTGRES_PASSWORD` and `DATABASE_URL`. Test databases named `multica_*_test`, the `multica_pgdata` volume name in existing installs, and the local dev database `multica` before its rename are unchanged.
- The GitHub repository `TuPK/multica` and its URLs, the upstream org `multica-ai`, the brew tap `multica-ai/tap/multica`, and upstream release downloads
- The Go module path owner `TuPK/multica` (the repository has not been renamed)
- `LICENSE`, `NOTICE`, copyright and licence wording, and upstream attribution
- `server/migrations/**` (history), `docs/engineering/**`, `docs/specs/**`
- `scripts/sync/**` (upstream-sync tooling is kept as it was; it is not used for this fork's branding)
- Stored values read back from the database: the `multica-sealed:v1:` envelope prefix and the `multica_user_id` column
- Third-party hosts such as `multica-api.copilothub.ai`

## Open

- The wordmark in `packages/ui/lib/delegora-brand.ts` (used by the README logo, the mobile logo, the CLI login page, and the landing footer) now spells `delegora`. The glyphs for d, e, g, o, r and the star over the l are a provisional design built from the same construction as the other letters. Brand review is needed.
