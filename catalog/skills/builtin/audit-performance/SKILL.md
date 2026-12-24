---
name: audit-performance
description: "Use for the tasks perf_static, perf_design and final_perf of an SDLC-Audit squad: review the project's performance documents and scripts, plan page and load measurements that fit the product's situation, and judge the measured results against the organisation's limits."
---

# Performance

Area `perf`.

**Never invent a limit.** Limits come from the organisation's forms, from the profile, or from a sentence of the project's
documents that you can quote. A number without a limit is reported as a number, and its result needs a review.

## Task `perf_static`

Part name `perf`.

1. Answer the review checklists of the area as a batch: is there a scenario with transactions, users, ramp-up, duration,
   data, limits and an environment that resembles the real one?
2. Scripts the project handed in: `delegora audit load check <script.jmx>...`. It names hard-coded data, missing
   assertions and correlation, wrong hosts and more, and answers the matching questions. Such a script is read, never
   executed.
3. Results the project handed in: `delegora audit results import <file>...`, then compare with the project's report. Do
   the numbers match the raw file? Was the tested version this one? Was the load the one that was promised?
4. Compare the numbers of users, response times and availability between requirements, sizing, service commitments and
   the performance report. Different numbers for the same thing are a finding.
5. Conclude the criteria that do not depend on the audit's own measurements.

## Task `perf_design`

You write two plans; the runner executes them. Write them also without a test environment or a permission: they go into
the report, ready to be used.

**Pages** (`page-plan.yaml`, format: `delegora audit page check --help`): the pages of the main functions, each `cold` and
`warm`, and one `flow` for each important interaction. `key: true` for the pages a user cannot avoid. State a limit
yourself only with a quote from the project's documents, and say so in the note.

**Load** (`load-plan.yaml`, format: `delegora audit load build --help`). Choose by situation:

| Situation | What to plan |
| --- | --- |
| A target number of concurrent users is documented | `target_users`, a test of kind `load`; the tool adds the levels around it |
| An upgrade, and the last release's test is known | also `previous_users` and the same transactions, so the result can be compared |
| Nobody knows what it can take | `target_users: 0` and a test of kind `step`; it grows until a limit is passed |
| Hours of stability are demanded | a test of kind `stability`; when it is longer than the audit may run, the result is taken from the project's evidence |

- Transactions are what users do, weighted by how often they do it. Separate reading from writing. Give each a `class`
  when the organisation's limits distinguish simple, search, report or model-backed calls.
- Every transaction asserts something of the answer. A status code alone accepts an error page.
- Sign in once for each user. Take credentials and data from the data file. Never write a real account into the plan.
- Name the resources the server team should record at the same time in your note.

Run `page check` and `load build` until `problems` is empty; both store their plan. Bundle with `--task perf_design`.

## Task `final_perf`

First round: the page and load runs are finished. Restore, then read `delegora audit run status <id>` of each run.

1. Was the measurement valid? Look at the load of the measuring machine, the waiting time for the environment, the
   spread between samples, and an early stop. A doubtful measurement needs a review; it is not a failure of the product.
2. Compare with the limits (the tool did), with the numbers in the documents, and with the project's own report. Each
   disagreement between a document and a measurement is a finding with both as evidence.
3. Server resources can be judged only with monitoring data of the same time window. Import it again with
   `delegora audit evidence import` now that the window is known. Without it that part is not assessed.
4. **Causes are hypotheses.** Write each as: suspected place, the evidence that points there, what would refute it, and
   what to measure next. Put them into `.audit/notes/final_perf.md`; the reporter takes them over.
5. Conclude the criteria with `--part final-perf`. Not run, not permitted or stopped early means `NOT_ASSESSED`.

Later rounds: only what the evidence gate rejected.
