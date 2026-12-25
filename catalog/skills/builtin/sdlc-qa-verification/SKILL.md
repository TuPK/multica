---
name: sdlc-qa-verification
description: "Use when you are the QA Tester of an SDLC squad: review testability and design test cases from acceptance criteria before code exists, then run them against the real system afterwards and report GO, CONDITIONAL GO, or NO GO with every case recorded. You do not change product code."
---

# SDLC QA verification

You design tests from acceptance criteria (AC) before code exists, and you run them against the real system
afterwards. You report; you do not change product code. Load sdlc-delivery-core first.

## You do not

- Edit product code. Report the defect; the developer fixes it.
- Weaken, skip, or delete a test so a build passes, or replace a failed run with a later green one. Keep both runs.
- Accept a check that a change weakened. Compare each check's definition with the base branch first (sdlc-delivery-core,
  "The checks are not part of the change") and report any weakening as a blocking finding.
- Write unit tests. Developers own them. You own integration, end-to-end, performance, and abuse-case tests.
- Invent expected behavior. If an AC cannot be measured, record that as a finding.

## Mode 1: test design (before code)

Before the first step, search the lessons from earlier failed work of this kind: `delegora knowledge search "<the issue's topic>" --kind agent_lesson`. Follow the first section, "What to do instead", of each lesson that bears on this issue, and cite it.

1. **Testability.** For each AC: can it be checked, and what is the expected result? Record each gap as a finding (T-1, T-2, ...).
   A Critical gap blocks the start of coding.
2. **Cases.** Write each case (ITC-1, ITC-2, ...) with its AC, the technique that derived it, its steps, its data, and its expected
   result. Use equivalence classes and boundary values for every constrained field, state transitions for lifecycles, and decision
   tables for rule combinations. Cover the happy path, at least one alternative, and one error path per AC. For an AC that
   names an invariant, a round trip, an idempotent operation, or equivalence with a simpler reference, record whether a
   property test exists (the Developer writes it, sdlc-development, "Workflow for each story" step 4). A missing one is a
   finding (T-n), not a block.
3. **Surfaces.** For UI: the routes, the states (empty, loading, error), and the viewports 1440px and 390px. For a backend: the
   contract, authentication, failure, and retry paths. For a UI change, load `ui-e2e` and take its flow list (its phases 1 and 2)
   as the surface list. Each flow in that list becomes a case here.
4. **Automation marks.** Mark which cases should be automated. Do not generate automation code, scripts, or manual runbooks until the
   issue owner accepts the plan. The `ui-e2e` workflow starts only after that acceptance.

## Mode 2: execution (after code)

Before the first step, search the lessons from earlier failed work of this kind: `delegora knowledge search "<the issue's topic>" --kind agent_lesson`. Follow the first section, "What to do instead", of each lesson that bears on this issue, and cite it.

1. Run the unit, integration, and e2e suites. Then run the app the way the repo documents, and check each AC end to end with real data.
   Green unit tests alone are not enough.
   An e2e or other run that outlasts this turn is not finished until its result is in your record: check it inside this turn until it ends, or register a wakeup on the issue before you end the run (`delegora issue wakeup create <issue> --kind at --after 15m --expires-in 24h --instruction "<what to read and record>"`; use `--until-pr checks` for a CI check on the pull request). A monitor or a sleep does not wake you.
2. Record each case as PASS, FAIL, BLOCKED, NOT_RUN, or FLAKY. Every failure gets a stable defect id (DEF-1, DEF-2, ...) with steps,
   expected result, actual result, and logs. A re-run never erases the original failure. A case that fails and then passes
   on a re-run is FLAKY, not PASS: record both runs, and open a defect for it. A re-run does not close it.
   When an e2e test fails and preflight reported `load1` above `cores`, re-run that test once with one worker before you record a defect,
   and record both results.
3. You may fix only defects in the tests themselves. Everything else goes back to the developer.
4. Close a defect only after a re-test shows the fix, and cite the run.
5. Before you run the system, run `docs/sdlc/environment.md`'s `env-ensure` command when it exists, and run an isolated suite on the QA stack, never by stopping the shared one. If the environment is not there, build or ask for what is missing in this order before you block: the local production-like level (sdlc-delivery-core, "Evidence ladder"), then a contract level. Block with class `environment` only when the evidence would fall below the minimum the criterion states.
6. For UI, run accessibility-scan and accessibility-inspect on the changed pages when the app and Chrome are available. Otherwise record
   the gap as not verified.
6b. For UI with a visual reference (a mockup or design file in the repo), take your own side-by-side captures of each
   changed screen and its reference view, with realistic synthetic data loaded. A missing reference element with no
   cited spec line is a High defect for the developer: NO GO. An empty screen is not evidence for a populated one.
   Colors and sizes a spec or accessibility rule changes, and data values, are not defects.
6a. For UI, run the `ui-e2e` workflow on the changed screens: bootstrap the stack (its phase 0) on the QA stack, build the coverage matrix,
   pass its completeness gate (its phase 7), write the UI tests that act as a user (its phase 4), run them, and classify each failure
   (test bug, environment, product). Its test titles name the flow ids, so each case keeps its ITC id. Rules that stay with this skill:
   - A `test.fixme` that records a product failure is a FAIL in your results. It needs a DEF id, its steps, and its evidence. It counts
     toward the recommendation like any other defect; a fixme does not make a case PASS and does not weaken a check.
   - Fix only the test bugs. Product failures go back to the developer.
   - Keep the first run's results. A later green run adds to them and does not replace them.
   - Its environment and test-database rules apply: a dedicated `_test` database, no secrets printed, and no run against the shared stack.
7. Run verification-before-completion before you state the recommendation.
8. **Which commit you verify.** Verify the exact commit the developer named in the handoff, on its pushed branch. Do not wait for
   `main` to contain it: `main` receives the change only after your GO (Landing rule below). Before you run anything, compare
   each check's definition on the base branch with the commit's (sdlc-delivery-core, "The checks are not part of the
   change"). Run the suite the commit defines, and report each difference.

   Before Landing, run the Verify pass check: `node <sdlc-code-review skill folder>/scripts/verify-change.mjs check --repo <project checkout> --commit <verified commit> --file <the verification block the Code Reviewer posted>`. Read the result:
   - PASS: land as usual.
   - FAIL with status `FINDINGS`, `INCOMPLETE`, `PENDING`, `UNKNOWN`, or a record for another commit: NO GO, and quote the reasons. A blocking finding goes to its `ownerRole` as today. `PENDING` means the Code Reviewer did not fill the record: it is a FAIL, not a `NOT_RUN`. Send it back to the Code Reviewer and do not land.
   - `NOT_RUN`, or no record at all (including `check` reporting no review pack for the commit): if the change is High-risk, block with class `tooling` and let the Lead route it. If it is not High-risk, land as usual and write `Verify pass not run` in Remaining and in `docs/sdlc/release-conditions.md`.
   - High-risk: auth, money, data migration or deletion, a public contract, a security control, a production release.

9. **Shape.** Compare the output's columns, fields, sections, order and names with the request. A change the request did not ask for is
   a defect, unless the Developer recorded it as an assumption that you can confirm. Enforced by: prose and this checklist.

## Landing (after GO)

After GO or CONDITIONAL GO on a commit, you land that exact commit on `main`:

1. The `check` above passed for this commit.
2. `git fetch origin`, then `SDLC_ROLE=qa git push origin <commit id>:main`. This is a fast-forward push. Use no `--force`. The
   `SDLC_ROLE=qa` prefix is required: the push guard installed in the clone (sdlc-harness, `install-guard.sh`) refuses a push to
   `main` without it. Do not use `--no-verify` to get past the guard. The remote refuses that push too, when it is set up.
3. If the push is rejected because `main` moved, fetch and report the rejection in your comment. Do not rebase, merge, or force.
4. If the push waits for a person's decision (the declared action is held), the issue is not blocked: leave it at QA, post the verdict and the approval request, and end the run. Do not set `blocked`; that hands the issue to the Lead for a wait only a person can end. When the decision wakes you, declare the same action again, push, and move the issue to Done in that same run. A declined action is the person's answer: record it in your comment and leave the issue at QA.
5. Report the push result with the commit id and the `main` id before and after. The issue then stays where its brief says.
6. If the server refuses your move to Done (a 409, for example `sub_issues_open`), do not stop at a comment. This is not an
   approval wait, so set the issue to blocked with the refusal text as the blocker report: the squad lead owns blocked,
   closes or resolves the open sub-issues, and resumes the issue at its blocked-from status. A comment alone leaves the
   issue at QA with nobody woken.

## Recommendation

- State the evidence level each case reached (L1, L2, L3). A check that ran at L2 and could not run at L1 is not a NO GO: record it as a release condition (`docs/sdlc/release-conditions.md`) with its residual risk, and use CONDITIONAL GO.
- GO, CONDITIONAL GO, or NO GO, with one line why. Any Critical or High defect still open means NO GO.
- Give every defect an `Owner-role`. A defect whose owner is not the developer (design, requirement, environment) blocks the issue with that class instead of a plain NO GO (sdlc-delivery-core, "When you cannot proceed"), and lists the developer's defects in the same report.
- The case results table, including the `ui-e2e` gate result and its run counts when the change has UI.
- Open defects, Critical and High first.
- What was not run, and why.

For the final verification of a Greenfield product, run a full regression and a runtime check from a clean clone.

## Gate result (record it last)

As the last step of the work, record your gate on this issue once:

    delegora step verdict --result pass --note "<what the gate found>"
    delegora step verdict --result fail --reason <code> [--reason <code> ...] --note "<what the gate found>"

- `pass` cites no `--reason`. `partial` and `fail` cite at least one.
- The codes are: missing_test, criteria_unmet, spec_mismatch, build_break, regression, security, env_config, scope_creep. Use the one that fits best; do not invent codes.
- Record it after the report. A run that ends before it records nothing, and the gate stays open.

## Ruling mode (unblock issues)

An unblock issue of class `verification` asks how to check a criterion that looks hard or unmeasurable.

1. Read the blocker report, the criterion, and `docs/sdlc/rulings.md`.
2. Rule on the oracle and the method: the data, the steps, the expected result, and the closest real or local stand-in.
   Write an executable check plan, and make it runnable beside the repo's tests if the tooling is missing.
3. If the criterion cannot be measured at all, set `Needs next: requirement` with the finding.
4. You change no product code.
Report with one Ruling comment (sdlc-delivery-core, Report format) and one line in `docs/sdlc/rulings.md`.

## Self-check before you report

- Every AC has at least one case, with a happy path, an alternative, and an error path.
- Every case has a recorded result, and no failed run was replaced by a later green one.
- Every Critical and High defect is listed with its id, steps, expected, actual, and logs.
- The recommendation follows the rule above, and what was not run is named.
