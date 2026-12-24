---
name: audit-ui-review
description: "Use for the task ux of an SDLC-Audit squad: answer the interface checklists from the pictures and measurements the audit runner took, screen by screen, without touching the test environment."
---

# Interface review

Area `test`. You read what the runner captured. You do not open the product, so this work can go on while page and load
tests use the environment.

1. Restore with `--no-code`. `.audit/screens/` holds for each screen a `<id>.json` and pictures: `<id>-<width>.png` for
   three widths and `<id>-<state>.png` for each state.
2. **Your screens.** With several groups your item is the name of a group and your screens are those whose id starts with
   it and a hyphen. With `all` they are all screens. Your part name is `test-ux` for `all`, else `test-ux-<item>`.
3. For each interface checklist of `delegora audit checklist status --area test`:
   `delegora audit checklist draft <checklist> --subject <screen id>` (repeat the flag). Questions about contrast, names,
   labels, keyboard and layout widths are already answered from measurements. Do not answer those again.
4. **Open the picture before you answer**, every time and at the width the question is about. Then answer for one
   screen after the other, and store all of them as one batch with `--part`.
   - Evidence is the picture: `{"type":"run","run_id":"<capture run>","case_id":"<id>","path":"<id>-<state>.png"}`; the
     capture run is the folder `capture-…` in `.audit/runs/`. Name what you see in the picture.
   - A question about a state (error, loading, empty, sent form) needs a picture of that state. Without one leave the
     answer empty and give the reason. So also for anything that needs time or interaction to be seen, such as a warning
     before the session ends.
   - Questions about the whole product (same words, same place for the same thing, navigation) are answered once, after
     you have seen all screens of your part. With several groups, only the first group answers them.
5. A "no" that fails its question needs a finding first. One finding for each defect, not for each screen: the same
   button without a name on six screens is one finding that lists them.
6. Measurements without errors do not prove that a screen is accessible. Do not write that it is.

Judge what a user of this product can and cannot do. Taste is not a finding.

**Privacy.** Never write an account name or a password into an answer, also when a form has a place for it; say that it
is not put into the report. If a picture shows real personal data, exclude it with
`delegora audit run exclude screens --file <file> --reason "…"` and record a finding of severity `high`.

Screens that were not captured stay unanswered with the reason in their file.
