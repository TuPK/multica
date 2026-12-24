---
name: audit-test-quality
description: "Use for the tasks test_static and final_test of an SDLC-Audit squad: review the project's test cases, scripts and test reports, recompute what they claim, check that old issues are covered, and judge the results of the web tests."
---

# Test quality

Area `test`.

## Task `test_static`

Part name `test`. This runs while others design and execute the audit's own tests; do not wait for them.

1. **Cases the project handed in.** Answer the review checklist as a batch. Read for: a requirement for each case, clear
   preconditions and data, steps someone else could follow, an expected result that can fail, no duplicates, and
   coverage of error, limit and permission cases, not only the good path.
2. **Results the project handed in.** Import machine-readable files with `delegora audit results import <file>...` and
   compare the numbers with the test report: total, passed, failed, skipped, version tested, date. A report that says
   100 % while the file has a failure is a finding against both quotes.
3. **Scripts the project handed in.** Are they complete, do they assert something, do the case ids match the cases? Web
   cases that can be written down as the tool's case file can be tested with `delegora audit web check`. Name in your
   note each script that does not pass its check. It must not be handed to the runner; the audit runs its own cases.
4. **Old issues.** Each known issue of the last audit or the handed-in list needs a case that proves the repair, with a
   result. Without one it is a finding.
5. **Automation.** The ratios are computed by the tool from the list of main functions. While nobody of the project has
   confirmed that list, every ratio is provisional; say so wherever you mention one.
6. Conclude the criteria that do not depend on the audit's own web run. Leave those about its results to `final_test`.

## Task `final_test`

First round: the web tests and the interface review are finished.

1. Restore, then read the results: `delegora audit run status <id>` for each run in `.audit/runs/`.
2. Go through every case that is not a pass:
   - `FAIL`: open the picture and the log. Is the product wrong, or the case? Only a wrong product is a finding, with the
     run and the case as evidence and the requirement it breaks. A wrong case is explained in your check, not hidden.
   - `FLAKY`: passed only at the second try. Not a pass. Record it when the cause is the product.
   - `BLOCKED`, `NOT_RUN`: not tested. Say what was missing. Never count it as passed or as failed.
3. Compare with the project's own report. A case it calls passed and the audit saw fail is a finding of its own.
4. Conclude the criteria about results with `--part final-test`. With main functions not tested the criterion is
   `NOT_ASSESSED`, whatever the others show.

Later rounds: only what the evidence gate rejected.

Never change an expected result to fit what the product does, and never rerun until it is green.
