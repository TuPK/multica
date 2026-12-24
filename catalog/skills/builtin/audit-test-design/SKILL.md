---
name: audit-test-design
description: "Use for the task test_design of an SDLC-Audit squad: write the web test cases and the list of screens to photograph, from the requirements and not from the code, so that the audit runner can script and run them."
---

# Designing the audit's own web tests

You write two files and the runner executes them. Design even when there is no test environment: the cases then go into
the report as not run, ready for whoever has one.

Read the requirements, the design and the user guide. Read the screen list
(`delegora audit inventory --kind screen`) for paths. Do not derive expected results from the code: a test that expects
what the code does cannot find that the code is wrong.

## 1. Main functions

Write `functions.yaml`: the functions without which the product does not serve its purpose, each with its requirement
ids. When the project has an approved list, use it and set `approved: true`. Else propose one, `approved: false`, and
write the assumption in your comment. A function that cannot be automated (a code sent to a phone, a CAPTCHA, a third
party) needs its reason in `not_automatable`.

## 2. Cases

`delegora audit web check --help` shows the format. Reuse good cases of the project, with their ids. Cover, in this
order:

1. every main function, the good path from the start to the visible result;
2. limits: smallest, largest, just outside, empty, wrong format, and the numbers the requirements state;
3. permissions: what the role may not do, including opening the address directly, and what a visitor sees without
   signing in;
4. errors: duplicate, not found, already changed;
5. calculated values: compute the expected number from the requirement by hand and write it into `expected`.

Mark honestly, because the runner decides by it:

- `main: true` when the case belongs to a main function;
- `mutates: true` when it creates or changes data. Use new data with a recognisable prefix; never touch data that was
  there;
- `destructive: true` when it deletes, pays, or sends anything to the outside. Such cases run only in an environment the
  project declared disposable.

An expected result is something a person sees or a value that can be read: "The list shows only the order with code …",
not "works correctly". Use test data the profile or the documents name. When none is given, write what has to exist in
`preconditions`.

Run `delegora audit web check cases.yaml --functions functions.yaml` until `problems` is empty. This stores both.

## 3. Screens

Write `.audit/plans/screens.yaml` (format: `delegora audit web capture --help`): the screens of the main functions first.
Give each at least its normal state, and where the screen loads data also the states `loading` and `error`; a form also
gets a state in which it was sent with wrong input. The interface review can only judge states that were photographed.

When the variable `ux_parts` has more than one group (`delegora issue flow vars <request>`), start each screen id with the
name of its group and a hyphen, as described in `.audit/notes/code_inventory.md`. The reviewers find their screens by it.

Leave out screens that show real personal data when others show the same layout.

## 4. Hand over

Write `.audit/notes/test_design.md`: how to sign in, in which order data must be created, what is uncertain. Bundle with
`--task test_design`, attach, close. You store no findings; a gap in the requirements goes into the note for
`audit-test-quality`.
