---
name: audit-traceability
description: "Use for the tasks trace and final_trace of an SDLC-Audit squad: rebuild the traceability matrix from requirement to design, code, test and user guide, check it in both directions, and find contradictions between documents."
---

# Traceability

Area `trace`. The project may hand in a matrix. You compute one from the documents and compare.

## Task `trace`

1. `delegora audit trace` prints, for each requirement id, the documents that mention it, and three kinds of broken
   links: an id that is used but not defined, an id that a document type skips although it covers others, and a document
   type that refers to no ids at all.
2. Look at each broken link before you record it. An id can be written differently ("FR 7", "FR-07"), sit in a picture,
   or be covered under the name of the function. Search for the name of the requirement too.
3. Check the links that exist. An id in a table proves only that someone typed it. Open a sample across all modules, and
   all main functions: does that design section really design this requirement? Does the test case test it, with the
   condition the requirement states?
4. Compare the project's own matrix with the computed one: rows for dropped requirements, missing rows, wrong references.
5. **Contradictions.** Where two documents speak about the same thing (roles, limits, states, numbers of users, names of
   screens), quote both. Say which one the code follows, when you can see it. If you cannot tell which is right, the
   finding is `inconsistent` and the recommendation is to decide it.
6. Answer the checklist of the matrix as a batch, and conclude every criterion of your area.

### Documents without requirement ids

Common in small projects. Then:

- Number the requirements yourself, in the order of the specification, as `R-001`, `R-002` …, and keep the list in
  `.audit/notes/trace.md` with the section and the first words of each.
- Trace by meaning with this list.
- Record one finding that the requirements have no ids. Conclude the criteria about links as `NEED_REVIEW`, with the
  reason that the numbering is the auditor's. Write the assumption in your comment.

Changes between versions: a requirement that changed needs a changed design and a changed test. Use
`delegora audit diff`.

Your part name is `trace`.

## Task `final_trace`

Only what the evidence gate rejected; revise, withdraw or answer again. Store checks with `--part final-trace`.
