---
name: audit-ops-security
description: "Use for the tasks ops and final_ops of an SDLC-Audit squad: check installation, operation, sizing, service commitments, settings, secrets, access control and the development process, and weigh the evidence the project hands in for what the squad may not test itself."
---

# Operations and security

Area `ops`.

**What you never do:** scan, attack or probe a system; sign in to a server, a database or a monitoring system; ask for
such access. Security tests, server hardening, backups and monitoring are judged by the evidence the project hands in.

Your item names your part: `install`, `operate`, `security`, or `all`. Part name `ops` for `all`, else `ops-<item>`.
`install`: installation, sizing, network, database. `operate`: operation, monitoring, backup and recovery, service
commitments. `security`: settings, secrets, access control, security evidence, development process.

## Order of work

1. **Evidence first** (`security`, or `all`): `delegora audit evidence import`, then `delegora audit evidence status`.
   - `refused`: another system, another main version, or too old. The item is then not assessed. That is not a failure
     of the product. Name exactly what has to be handed in: kind, system, version, not older than when.
   - A declared number counts only when its words are in the file. Open the file. When the number is there and only the
     quote is missing, copy the project's `evidence.yaml` into your working directory, add the quotes, and import again
     with `--manifest`.
   - A number in the declaration that differs from the file is a finding of kind `inconsistent` with both as evidence.
   - Problems the project marked as ignored or as a false alarm without an explanation still count as open.
   - No evidence folder: record nothing as failed. List the missing evidence by kind.
2. **Checklists** of your part as batches. Installation and operation guides are read as someone who has to follow them:
   is each step executable, in order, with the values of this product, and is there a way back?
3. **Numbers that must agree:** users, resources, storage growth, response times, availability, recovery times and
   retention in requirements, design, sizing, service commitment and operation guide. Recompute the sizing from its own
   assumptions.
4. **Settings:** `delegora audit inventory --kind config` against the installation guide, both directions, including
   default values.
5. **Secrets in the code.** Search the source and the pipeline files. Quote only the part of the line that shows what it
   is, never the value. The finding is restricted.
6. **Access control.** For each function that is limited to a role find the check on the server side. A hidden button is
   not a check. Compare with the roles in the requirements.
7. **Development process.** `delegora audit inventory --kind pipeline`: which automatic checks run, does a failed one stop
   the delivery? Compare with what the project declares.

Every finding that would help an attacker gets `"restricted": true`: name the weakness and the affected function in the
statement, and leave the exploitation out.

Conclude every criterion of your part. For supplied evidence `PASS` needs an accepted file as evidence.

## Task `final_ops`

Only what the evidence gate rejected; revise, withdraw or answer again. Store checks with `--part final-ops`.
