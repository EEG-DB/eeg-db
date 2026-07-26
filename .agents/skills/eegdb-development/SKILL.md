---
name: eegdb-development
description: "Implement, refactor, test, or document code in the EEGDB repository. Use for EEGDB feature work, structural cleanup, API or protocol changes, configuration changes, bug fixes, and multi-item implementation plans that require one focused Git commit per completed item. Treat EEGDB as a new project: replace obsolete code, formats, and protocols directly unless the user explicitly requests compatibility."
---

# EEGDB Development

Apply changes as clean replacements and keep each completed item in its own
verified commit.

## Work Item Workflow

1. Inspect the worktree before editing. Preserve unrelated user changes and
   never include them in a commit.
2. For a request containing multiple items, publish a concrete ordered plan.
   Define an item as one coherent, independently verifiable outcome; do not
   create artificial commits for individual files or mechanical substeps.
3. Complete only the current item, including its code, tests, generated files,
   configuration, and documentation.
4. Run validation proportional to the change. At minimum, format changed Go
   files, run focused tests, and run `git diff --check`. Use broader tests,
   `go vet`, protocol fixture generation, Swagger generation, or builds when
   the affected surface requires them.
5. Review the staged scope and commit the completed item with a concise
   imperative message.
6. Continue to the next item only after the commit succeeds.
7. After the final item, run repository-wide validation when practical and
   report every created commit. Push only when the user explicitly requests it.

Do not commit an incomplete item merely to satisfy the one-commit-per-item
rule. Fix its implementation or report the blocker first.

## Replace Without Compatibility

Treat the repository as a new project with no installed base to preserve.

- Change the current API, data format, file layout, configuration, or protocol
  directly.
- Update all in-repository callers, clients, tests, fixtures, generated code,
  and documentation in the same work item.
- Remove superseded implementations after migration.
- Do not add legacy aliases, deprecated wrappers, dual-read or dual-write
  paths, version negotiation, fallback parsing, compatibility flags, or
  migrations for old project data unless the user explicitly asks for them.
- Prefer one canonical representation and fail clearly on invalid input.

When an external standard or third-party compatibility requirement exists,
preserve that requirement; "no old compatibility" applies to obsolete EEGDB
interfaces and formats, not required interoperability.

## Keep Code Clear

- Implement the smallest design that fully satisfies the requirement.
- Prefer focused packages, narrow interfaces, explicit dependencies, and
  straightforward control flow.
- Avoid speculative abstractions, duplicate adapters, hidden global state, and
  pass-through layers that add no boundary or policy.
- Follow existing Go naming and error-handling conventions.
- Write tests around observable behavior, boundary cases, and failure paths.

## Write Useful Comments

- Document exported Go identifiers where the name alone does not fully express
  their contract.
- Explain design reasons, invariants, ownership, concurrency rules, protocol
  framing, units, and non-obvious edge cases.
- Keep comments synchronized with behavior.
- Do not narrate obvious statements or restate the code line by line.
