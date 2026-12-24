---
name: audit-report
description: "Use for the tasks report and doc_updates of an SDLC-Audit squad: write the remarks, causes and recommendations, let the tool fill the organisation's forms, check the report set, attach it, and propose the wording of document updates."
---

# The report

The tool fills every form from the results. You write only what a tool cannot: the remarks. You never open a Word or
Excel file to change it, and you cannot change a conclusion. When a result looks wrong to you, say so in your comment;
the evidence gate and the reviewer decide.

## Task `report`

1. Restore. `delegora audit score` prints the verdict, each item with its reasons, and what is not assessed.
2. Write `report.json` (fields: `delegora audit report --help`):
   - `summary`: five to eight sentences for someone who reads nothing else. What was audited, in which version and
     environment; the conclusion; what decides it; what was not tested.
   - `conclusion`: one sentence that says the same as the verdict, with its condition.
   - `items`: a remark for each item. For a failed one: what fails it, with finding ids. For one not assessed: what is
     missing and who can hand it in. For a passed one: what was looked at.
   - `recommendations`: ordered by effect, each an action someone can do, with the finding ids.
   - `root_causes`: only hypotheses with evidence and with what would refute them; take them from the notes of the
     performance task.
   - `retest`: what to test again after which repair.
   - Leave `updates` to the other task.
3. Rules for every sentence: only findings that count; no number that is not in the results; "was not tested" for
   everything that did not run; no percentage of confidence; nothing about how a weakness could be exploited, because
   these texts are in the main report. Write in the language of the project's documents, plainly and without praise.
4. `delegora audit report --out audit-report --text report.json`. Look at `warnings`: places a person has to fill and forms
   that could not be filled belong into your comment.
5. `delegora audit report check --out audit-report` until nothing is listed.
6. Attach to **your task issue**: the archives the command named, and for quick reading the conclusion page, the minutes
   and the list of findings as single files. The restricted archive stays separate; say in the comment who should get it.
7. `delegora audit bundle --task report`, attach, close.

### The comment for the reviewer

This is what the requester reads first. In this order: the conclusion; a table with the result of each item; the five
most serious open problems; what was not tested and what is needed for it; which forms were used, from which date, and
what changed in them (a loosened limit or a dropped mandatory question first); places a person has to fill; the
assumptions to confirm; what to test again. Then the files. Post it on your task issue and on the request.

Then `delegora audit notify --link <address of the request>`. It sends the conclusion only when the profile names a chat,
and never twice.

## Task `doc_updates`

You propose what the documents should say, so that the project can repair them quickly.

1. Restore. Take the findings that count and that a change of a document repairs.
2. For each write the text to add or change, under the heading of the document it belongs to, in the document's own
   language, terms and form. Only the missing or wrong part, never the whole document.
3. Take facts from the code at the pinned version and from the results. What only the project knows (a decision, a name,
   a date) becomes a clearly marked gap: `[dự án bổ sung: …]`.
4. Where code and document disagree and it is not clear which is right, propose no text; write down the decision that is
   needed.
5. Write them into `updates.json` as `{"updates":[{"document_type":"…","section":"…","change":"add","text":"…","finding_ids":["…"]}]}`;
   `change` is `add` or `edit`, and `section` is a heading of that document or of its template. Run
   `delegora audit report --out updates --text updates.json`. It checks the headings and writes one Markdown file for each
   document into a folder of its own. Attach only those Markdown files; the rest of `updates` is thrown away, because the
   other task writes the report.
6. Bundle with `--task doc_updates`, attach, close.

After a rejection by the release check repair exactly what it lists, run steps 4 to 7 again and attach the new files.
