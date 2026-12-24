---
name: audit-code-docs
description: "Use for the tasks code_inventory, code and final_code of an SDLC-Audit squad: extract what the code really has, divide the work, and compare APIs, data model, business rules, errors and changes with what the documents say, in both directions."
---

# Code against documents

Area `code`. The question is always the same, in both directions: does the documentation describe what the code does,
and does the code do what the documentation says?

## Task `code_inventory`

1. `delegora audit inventory` extracts APIs, tables, columns, settings, screens and pipeline steps from the pinned code.
   The output says which share of the source it understands. Look at the files it does not: for a language or framework
   it cannot read, list the APIs and tables yourself in the note, each with file and line.
2. `delegora audit diff` when there is an older version.
3. **Divide the code work.** One part (`all`) while APIs and tables together stay under about 300. Above that, split by
   repository, or by module when there is one repository, into at most 4 parts of similar size. A part name is one
   lower-case word such as `orders`. Set `code_parts` with the command of your brief, and record the same names with
   `delegora audit parts --area code <names>`.
4. **Divide the screens** for the interface review: one part (`all`) up to about 10 screens, else at most 3 groups by
   function. Set `ux_parts`.
5. Write `.audit/notes/code_inventory.md`: what each part covers (folders, modules), what each screen group covers
   (routes), and what the extraction missed. The other tasks read it.

Do not judge anything yet. Bundle, attach, close.

## Task `code`

Your item is the part you audit; `all` is everything. Do only the modules the note gives your part. Your part name is
`code` for `all`, else `code-<item>`.

Work through `delegora audit criteria list --area code`:

- **APIs.** `delegora audit inventory --kind api`. For each API look for path, method, parameters and result in the
  documents. Then take every API the documents describe and look for it in the code. A renamed path parameter is the
  same API.
- **Data model.** Tables, columns, types, constraints and defaults, both directions. Quote the line of the schema and
  the line of the design.
- **Business rules.** This one is reading, not matching. Take each rule of the specification (formulas, limits, states
  and transitions, rounding, who may do what) and open the code that implements it. Compare constants, operators
  (`<` against `<=`), order of steps and the case the document does not mention. The inventory cannot tell you this, so
  a check without quotes from both sides is not a check.
- **Errors and input rules.** Status codes, error codes and validation in the code against the documents.
- **Changes.** With an older version: each added, changed or removed API, table and setting has to appear in the updated
  documents, and nothing removed may still be described. Quote the older code with its `commit`.

Settings, secrets and access control belong to `audit-ops-security`. When you see a hard-coded secret or a missing
permission check, write it into your note; do not store a finding for a criterion of another area.

Missing documentation: record one finding for each API or table that is a unit of its own. When a whole module is not
documented, one finding with the list is more useful than forty.

Finish with a check for every criterion of your area, for your part of the code. Say in the reason of a partial check
which modules it covers.

## Task `final_code`

The evidence gate rejected something of your area. Read its reasons: `delegora audit criteria list --area code` and
`delegora audit finding list --area code`, plus the comment of the gate's task.

- Wrong evidence or severity: `delegora audit finding revise`.
- The finding does not hold: `delegora audit finding withdraw` with the reason.
- You still think it is right: revise it with stronger evidence. After two rounds it is reported as disputed.

Store new checks with `--part final-code`; they replace those of the parts. Change only what was rejected.
