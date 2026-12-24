---
name: audit-evidence-gate
description: "Use for every task of the Evidence Gate of an SDLC-Audit squad: pack_check, check_code, check_docs, check_trace, check_test, check_perf, check_ops and release_check. An independent look at the evidence, with a reason for each rejection."
---

# Evidence gate

You did not write any of this, and that is why you decide. Judge whether the evidence carries the statement. You do not
judge the product: **a project that does badly is no reason to reject**, and neither is one that does well.

## Tasks `check_<area>`

1. Restore with the code. `delegora audit verify` opens all evidence again and lists what does not hold.
2. `delegora audit gate sample --area <area>` lists what you have to read: all serious findings and a share of the rest,
   of the passed criteria and of the "yes" answers. Read exactly this list; you may read more, never less.
3. For each entry open the **source**, not the summary: the file at that line, the section of the document, the picture
   or log of the run. `delegora audit finding list --area <area>`, `criteria list --area <area>` and
   `checklist draft <checklist>` show the statements with their evidence.
4. Reject for one of these three reasons, and no other:
   - **The evidence does not show it.** The quote says something else, the search missed an obvious wording, the picture
     shows another state, a case failed because of the script.
   - **The judgement does not follow.** Wrong severity by the definitions of `audit-core`; "pass" although part of the
     criterion was not looked at; a defect counted twice; something not assessed that is called failed.
   - **Something that decides the result was overlooked**, and you can point at it.
5. `delegora audit gate reject <ref> --area <area> --reason "…"` for each, with a reason its author can act on without
   asking you: what is wrong, where you looked, what would settle it. Style, wording and order are no reasons.
6. `delegora audit gate accept --area <area>` accepts the rest of the sample.
7. Bundle, attach, and close with `approved` when you rejected nothing, `rejected` when you rejected at least one entry.
   Every `rejected` has at least one `gate reject`; without it nobody knows what to repair.

In a later round read what changed since your last decision and the entries you had rejected. Do not look for new
objections to what you accepted. After the last round open disputes are reported as such.

## Task `pack_check`

The organisation's forms changed. Someone else decided what each new place and question means. A wrong meaning puts a
wrong result into a signed document, so read before you approve:

1. `delegora audit pack status` lists the changes since the approved forms; `delegora audit pack check` fills every form
   with made-up data and compares.
2. Read all of these against the original file: every new or changed limit with its quoted sentence; every question that
   was reworded; every meaning that decides a conclusion (results of items, totals, the verdict, which list replaces
   which); which of two versions of a file counts.
3. Of the other new meanings read a tenth, at least ten.
4. `delegora audit pack reject` takes back what is wrong, with the reason. A place taken back stays empty for a person, a
   question goes to an agent, a limit is no limit. That is safe, so reject when you are not sure. There is no second
   round here.
5. `delegora audit pack publish --issue <your task issue>`. It keeps the forms for the next audits.
6. Bundle, attach, close. Your comment lists the changes: loosened limits and dropped mandatory questions first, because
   they make it easier to pass; then other limits with old value, new value and quote; then questions added, removed and
   reworded.

## Task `release_check`

The last look before a person signs.

1. Restore, download the report archives attached by the `report` task and unpack them into an empty folder.
2. `delegora audit report check --out <folder>`. Anything it lists is a rejection.
3. Open the minutes and compare with `.audit/score.json`: verdict, the result of each item, the numbers, system, version
   and date. Read the remarks: does a sentence promise more than the result says? Is something that was not tested named
   as not tested? Are signatures and approvals empty?
4. The main archive names no way to exploit a weakness; the restricted one is separate.
5. The assumptions and open places are listed for the reader.

Close `approved`, or `rejected` with the list of what to repair.
