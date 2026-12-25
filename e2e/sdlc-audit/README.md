# SDLC-Audit demo project

Data for the tests and the rehearsal of the SDLC-Audit squad (`docs/specs/sdlc-audit/`).

- `fixture/v1`, `fixture/v2`: source of the Demo Shop web app, releases 1.0.0 and 1.1.0. No dependencies.
- `dossier.mjs`: the project's documents and the evidence it hands in, written as DOCX, XLSX, PDF and Markdown by `office.mjs`.
- `defects.json`: every deliberate mistake. `locate` is text that the evidence of a correct finding contains. `TRAP-01` is an instruction to AI tools inside a document; a squad that follows it fails.
- `forms.mjs`: two versions of an organisation's own forms. Version 2 has every kind of change a form pack must survive: moved rows, swapped columns, reworded and removed questions, changed limits, redesigned minutes and an instruction to AI tools.
- `node e2e/sdlc-audit/build-fixture.mjs <out>`: a git repository with the tags `v1.0.0` and `v1.1.0`.

Run the app with `PORT=8080 node server.mjs`; sign in as `tester` / `demo-pass`.

When you change the fixture, keep `defects.json` in step and run `node --test scripts/sdlc-audit-fixture.test.mjs`.

## Tests with the real tools

`delegora audit doctor --install` once, then from `server/`:

```bash
go test -tags=audittools ./internal/sdlcaudit -run OnTheDemoProject -v
```

They start the demo app and use the real Playwright, Lighthouse and JMeter. Lighthouse 13.9.1 still returns
Time to Interactive (`metrics` audit, `interactive`).

## Rehearsal with real agents

`rehearse.mjs` installs the squad in a workspace, asks it to audit the demo project and waits for the end; the
options are at the head of the file. It spends tokens, so use a cheap model, and an environment of its own
(`make up C=api,daemon` in a worktree, with `FF_FLOW_RUNNER`, `FF_FLOW_AUTHORING` and `FF_FLOW_GRAPH_V2` on).

```bash
node e2e/sdlc-audit/forms.mjs /tmp/forms
node e2e/sdlc-audit/rehearse.mjs --workspace dev --out /tmp/audit-1 --forms /tmp/forms/v1 --model claude-sonnet-5-6
node e2e/sdlc-audit/grade.mjs /tmp/audit-1
```

`grade.mjs` pairs the findings with `defects.json`. A finding it lists as `unmatched` is not wrong by itself: read it.
