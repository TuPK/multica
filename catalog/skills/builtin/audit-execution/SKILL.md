---
name: audit-execution
description: "Use for the tasks web, page and load of an SDLC-Audit squad: prepare the machine, write the Playwright scripts for designed cases, capture the screens, and run page and load measurements through `delegora audit`, with honest results when something cannot run."
---

# Running the tests

You execute what others designed. All three tasks use the test environment one after the other; the flow orders them and
the tool locks the environment. Run tests only through `delegora audit`. Never start Playwright, Lighthouse or JMeter
yourself, because the limits (allowed hosts, permission, automatic stop) are in the tool.

## Before each task

1. Restore. The code is not needed: `--no-code`, except when you have to start the product yourself.
2. `delegora audit doctor`. When something is missing, `delegora audit doctor --install`. When it still is, go on: the
   run then reports `NOT_RUN` with the reason.
3. **The address.** It comes from the profile. Without one, look whether the project can be started on this machine from
   its own instructions without installing system software or paying for anything: copy the code to your working
   directory, start it on a free local port, and pass `--base-url http://127.0.0.1:<port>`. Write that as an
   assumption. Stop it when your task is finished. If that does not work within a reasonable try, run the command
   without an address and it records why nothing ran.
4. Credentials are in the environment variables the profile names. When they are not set, only what works without
   signing in is tested.

## Waiting for a run

A run works in the background and prints its id. Follow it with `delegora audit run wait <id> --max 9m` and call that
again while the state is `RUNNING`. A run nobody waits for is stopped, so do nothing else meanwhile. When your task
starts again after an interruption, the same command continues or returns the finished run; do not add `--again`.

## Task `web`

1. Read `.audit/plans/` and `.audit/notes/test_design.md`.
2. Write the scripts into `.audit/scripts/web/`, files named `*.spec.mjs`. `delegora audit web run --help` shows the
   form. The title starts with the id of the case. Find elements by role, label and text, as a user would. Check exactly
   the expected results of the case. Wait for a visible result, not for a time.
3. `delegora audit web run --scripts .audit/scripts/web`, then wait.
4. For cases that failed because of your script (wrong label, too early), repair the script and run again. For everything
   else the result stands:
   - Never change an expected result, remove a check or skip a case because the product behaves differently.
   - An element that is not there is `BLOCKED` with its picture, not a reason to click something similar.
   - After two repairs of the same script leave the result as it is and describe it.
5. **At the end** `delegora audit web capture .audit/plans/screens.yaml --scripts .audit/scripts/web`, then wait. The
   interface review depends on it, so do it also when many cases failed.
6. Look at the pictures. One with real personal data: `delegora audit run exclude <id> --file <file> --reason "…"`, and a
   finding of severity `high` with `--part test-run` that names the screen and not the data.

## Task `page`

`delegora audit page check .audit/plans/<page plan>` if it is not stored yet, then `delegora audit page run` (with
`--scripts` for the sign-in) and wait. The tool waits until this machine is calm. Do not run builds or other heavy work
at the same time.

## Task `load`

1. `delegora audit load run --issue <request>`. The tool looks for the permission a member gave in a comment and decides
   itself what may run. One user calls every transaction first; when that fails nothing else runs.
2. Wait **without a pause**: a load run stops when nobody waits for it for three minutes.
3. No permission, a wrong host, an expired or exceeded one: the result is `NOT_RUN` with the reason. That is a complete
   result. Do not write a permission yourself, do not ask for one, do not raise the numbers. The report contains the
   script and the comment to post.
4. Never repeat a load run because the numbers are bad. Repeat it once with `--again` when the measuring machine was
   overloaded or the run broke off for a reason outside the product.

## Finishing

Bundle with `--task web`, `page` or `load`, attach, and write a comment: what ran, how many cases with which result, and
what did not run and why. Close the task as done, also when nothing could run: `NOT_RUN` with a reason is a result.
Close it as `blocked` only when `delegora audit` itself does not work, and quote the error.
