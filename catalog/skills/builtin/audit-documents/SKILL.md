---
name: audit-documents
description: "Use for the tasks doc_inventory, docs and final_docs of an SDLC-Audit squad: read and classify the project's dossier, divide the work, appraise completeness, versions and approvals, and answer the checklists of the document types."
---

# The project's documents

Area `docs`.

## Task `doc_inventory`

1. `delegora audit ingest` reads every document and prints its type, version, date and state. Open the ones whose type
   it could not tell and the ones it could not read.
   - **Unreadable is not missing.** A scanned, protected or broken file exists. It is reported as "could not be read",
     and its questions stay unanswered. Say in your note which file it is and what would make it readable.
   - Two files of one type: decide which one is in force by version, date and approval, and note the other one.
2. `delegora audit trace` links the documents by requirement id. Other tasks need its result.
3. **Divide the document work.** One part (`all`) under about 200 pages; above that at most 3 groups of document types
   of similar size, named with one lower-case word. Set `doc_parts` and record them with
   `delegora audit parts --area docs <names>`.
4. **Divide the operations work.** Look at `delegora audit checklist status --area ops`. With more than about 80 open
   questions set `ops_parts` to those of `install`, `operate` and `security` that have questions, and record them with
   `delegora audit parts --area ops <names>`. Else one part, `all`.
5. Write `.audit/notes/doc_inventory.md`: which documents belong to which part, unreadable files, duplicates, and terms
   the project uses for the same thing.

## Task `docs`

Your item names your part; part name `docs` for `all`, else `docs-<item>`.

1. **The appraisal comes first** (in the first part when the work is split): is every document there that this product
   needs, do name and version agree everywhere, is each one approved, is template text left over, did the documents move
   to a new version where this change demands it? The tool answers most of it. Check its "no" answers by opening the
   file, because a cover page can be a picture.
2. **Then each document type of your part.** Read the whole document once before you answer; many questions are about
   whether two sections agree. Then draft, answer and fill its checklist as one batch.
3. Compare documents with each other where the same thing is said twice: names, roles, numbers, limits, environments.
4. Compare the user guide and the product description with the screens of the code
   (`delegora audit inventory --kind screen`): a described screen that does not exist is a finding, and so is a main
   function nobody describes.
5. Conclude the criteria of your area with `check add`.

Judge what the product needs, not what a perfect dossier would have. A section that says "not applicable, because …"
fulfils its question when the reason fits.

Do not rewrite documents. The recommendation says in one sentence what to add or change; the wording of the update is
written later by the reporter.

## Task `final_docs`

Only what the evidence gate rejected. Read the reasons in `criteria list`, `checklist draft` (each rejected answer is
open again and says why) and `finding list`. Revise, withdraw or answer again. Store checks with `--part final-docs`.
