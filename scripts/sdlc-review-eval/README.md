# Code reviewer eval

Measures how many known bugs the Code Reviewer (`sdlc-code-review`) catches, and how many findings it raises on
stable commits that have no bug. It follows the method in "How the Claude Code team thinks about verification":
recall is measured per tier, a tuning set is kept apart from the fixed set, and the checks are graded against bugs
that actually shipped.

## Files

- `cases.json`: the labelled cases. Each case names a commit range, the files and keywords that identify its bug,
  and a one-sentence answer key. `split` is `tuning` (used to change the reviewer), `fixed` (only used to report),
  or `control` (a stable commit with no bug). Bug cases also name `fixedBy`, the later commit that corrected the bug.
- `score.mjs`: scores a results file against the cases. `--selftest` checks the scorer itself.

## Running it

Run the eval twice, once per source, on the same cases, with the same agent runtime, model and effort. Do not set
those values for the run: use the Reviewer agent's existing configuration. Report the number of agent runs used.

For each case, check out `head` (a checkout is enough; no branch switch is needed) and review `base..head`.

### Source 1: Reviewer alone

Run `sdlc-code-review` without the Verify pass (no `verify-change.mjs run`), so the report is written from the
Reviewer's own review. Record:

- `raw`: candidate findings from step 2 of the skill, before each one is checked at its cited file and line.
- `verified`: the candidates the Reviewer keeps after opening each cited file and line.
- `final`: the findings listed in the report.

### Source 2: Reviewer with the Verify pass

Run the Verify pass first, then the Reviewer's workflow as the skill describes:

```bash
node catalog/skills/builtin/sdlc-code-review/scripts/verify-change.mjs run \
  --repo <checkout at head> --commit <head> --base <base> --criteria <criteria file>
```

The eval has no acceptance criteria, so `<criteria file>` holds one neutral line (`No acceptance criteria: review
the change for correctness bugs.`). It must not name the bug. The `run` step needs the pinned `ocr` binary; when it
cannot be fetched it returns `NOT_RUN`, and that case is scored like any other result that has no findings.

Record, for this source:

- `raw`: the Reviewer's step 2 candidates, plus every finding in `verification.json` before the Reviewer closes any.
- `verified`: the findings still open after the Reviewer has checked each one at its cited file and line, including
  Verify pass findings it confirmed.
- `final`: the findings listed in the report.

The mapping of Verify pass findings to `raw` and `verified` is this eval's choice (GIẢ ĐỊNH); the skill does not
define it.

### Results file

Write one `results.json` per source (for example `results-reviewer.json` and `results-verify.json`). Each tier is a
list of the findings at that step:

```json
{
  "group-name-in-audit": {
    "raw": [{ "file": "server/internal/handler/member_group.go", "line": 115, "summary": "..." }],
    "verified": [],
    "final": []
  }
}
```

- `file` is a path from the repository root. `line` is optional for scoring.
- A finding counts as catching a bug when its `file` is one of the case's `files` and its `summary` contains one of
  the case's `keywords`, ignoring case. Write each summary so that it names the mechanism. The keywords decide the
  score, so a finding that describes the right problem with other words is not counted.
- Set `"preExisting": true` on a finding that reproduces on the base branch. Those findings do not count as false
  positives on controls.

Score each source:

```bash
node scripts/sdlc-review-eval/score.mjs --cases scripts/sdlc-review-eval/cases.json --results results-reviewer.json
node scripts/sdlc-review-eval/score.mjs --cases scripts/sdlc-review-eval/cases.json --results results-verify.json
```

Add `--json` for the full per-tier counts. Put both outputs side by side in the report: the same three tiers
(`raw`, `verified`, `final`) for each source.

## What a number means

- Recall is caught bugs over bug cases, per tier. A gap between `raw` and `final` is a bug the reviewer found and then
  lost, which points at the verification or report step.
- Tune the reviewer on `tuning` only. Report `fixed` once per change to the reviewer, not after each tweak. Stop tuning
  when the next gain would only fit this set.
- A result on fewer than about ten bug cases is an anecdote. The set has twelve bug cases and six controls. Ten of the
  twelve were added from history and have not been run through either source yet, so no recall rate is reported here.

## Growing the set

Add a bug case when a merged change is later reverted or fixed. Its `base` is the parent of the commit that introduced
the bug, its `head` is that commit, `fixedBy` is the later commit that corrects it, and its answer key states the
behavior the fix corrects, written from the code and not from the internal reason for the change.

How the current cases were found, so the next ones can be found the same way:

- `git log --grep="^Revert"` lists reverts. A revert alone does not name the defect, so it was not used as a source.
- For a fix commit, `git blame` on the lines it removes (on its parent) shows the commit that introduced them. A case
  is taken only when at least 80% of those lines come from one commit, that commit touches no more than six files, and
  it is not itself a revert.
- The answer key is then written from the fix's diff and subject.

Add a control when a merged, non-revert commit of similar size has no fix touching its files in the 30 days after it
and is not reverted. Confirm both with `git log --grep` for the revert and `git log --since --until -- <files>` for
the fixes.

Each new case must pass these checks before it is committed: `git cat-file -t` on `base` and `head`,
`git diff --name-only base head` containing every path in `files`, and `fixedBy` being a descendant of `head`.
