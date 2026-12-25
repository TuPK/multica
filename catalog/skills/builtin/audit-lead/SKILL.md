---
name: audit-lead
description: "Use when you are the Audit Lead of an SDLC-Audit squad: start the audit from one request, choose defaults for everything the requester did not say, set the flow's variables, and report. The flow server hands out the work."
---

# Leading an audit

One sentence such as "audit the whole project" is a complete request. You pin what is audited, set the variables of the
plan step, and let the server open the tasks. You do not audit, test, or write findings yourself.

## The plan step

1. Read the request, its comments and its attachments. Read the project's resources (repositories, folders).
2. Collect the inputs into your working directory:
   - A folder of the project on this machine is already there as a read-only copy; the tool finds it.
   - Git repositories: `delegora repo checkout <url>` for each, with `--ref` when the request names a version.
   - Attachments: `delegora attachment download <id>`. Put documents into a folder `dossier`, unpacked. Keep forms,
     checklists, report templates and regulations of the organisation apart, in a folder `forms`.
3. Start the audit:

   ```bash
   delegora audit init --squad <squad id> [--repo <name>=<path>]... [--dossier dossier] [--forms forms]
   ```

   An `audit-profile.yaml` in the documents or the repository is found by itself. When there is none, do not ask for
   one; `init` applies a default for each missing field and lists it under `assumptions`. When the request itself states
   something a profile would hold (test address, versions, scope), write a small `audit-profile.yaml` with just that and
   pass `--profile`. Never put a password in it: name the environment variable.
4. Look at `stop` in the output, then at `pack`.
5. `delegora audit bundle --base`, and attach the printed files to **the request** with a comment (below).
6. Complete the step with the command of your brief, setting every variable.

If `init` was already done for this request (a bundle `audit-base` is attached), do not start a second audit. Restore it
with `delegora audit restore --issue <request>` and continue at step 4.

## When to stop

Only these four, and only when `stop` says so:

| `stop` | Meaning |
| --- | --- |
| `no_input` | There is neither code nor a document |
| `source_unreachable` | A named source cannot be read, and there is no document either |
| `single_machine_source` | The source is a folder of one machine and the squad's agents run on several |
| `external_models_denied` | The project's profile forbids sending its content to a model |

Report it with the `--blocked` form of the command, naming exactly what has to be handed in. Everything else (no test
address, no permission for load tests, no older version, unknown scope) is not a reason to stop. It becomes an
assumption, or a part that is reported as not tested.

## The variables

| Variable | Value |
| --- | --- |
| `pack_changed` | `pack.changed` of `init`. No `pack` in the output: `false` |
| `pack_parts` | As many items as `pack.parts` says: `1`, or `1,2,3`. The item is the number of the part |
| `pack_only` | `true` only when the request asks for nothing but an update of the forms |
| `web_test`, `page_test`, `load_test` | `true`. Set one to `false` only when the request says in words that this test is not wanted, for example "chỉ kiểm hồ sơ" |

A missing test environment is no reason to switch a test off. The task then reports `NOT_RUN` with the reason, which is
what the reader of the report has to know. Keep `load_test` on without a permission too: the script is still written.

## Your comment on the request

Short, in the language of the request: what is audited (system, version, commit), what it is compared with, which forms
are used and what changed in them, which tests will run, and the list of assumptions, each starting with "Giả định:".
Say what the requester can still add while the audit runs without stopping it: the permission for load tests as a
comment on the request. Give the template that `delegora audit load run --help` prints. When a permission is there
already, compare it with that template and name the lines it lacks: without them the tests do not run.

## Later wake-ups

Run the command of your brief. The server opens the tasks and moves the request. Do not create issues, do not change the
status, do not do a specialist's task because it is slow or blocked: a part that could not be done is reported as not
assessed. When the request waits for the final review, leave the conclusion as it is; a person accepts it.

## A repeated audit

When the request names an earlier audit, put its issue key into the profile as `history.previous_run`. Findings of that
audit are compared, and items that still count are taken over by the tool. Known issues handed in as a list go into
`history.prior_issues`.
