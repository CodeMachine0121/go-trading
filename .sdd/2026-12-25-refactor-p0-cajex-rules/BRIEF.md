# Brief — Cajex rules for go-trading

**Status:** Phase 0, package 0C of the conventional refactor. Docs only.

## Goal

The rules in this repository say the same thing as the rules of Cajex, the reference project, before any code moves to
the package-by-feature layout. A reader always knows which rule applies to a folder that has moved and to one that has not.

## In scope

- `.claude/rules/`: the shared rule files with the text of Cajex; `refactoring.md`,
  `architecture/go-package-by-feature.md` and `testing/go-package-by-feature.md` adapted to this backend.
- `CLAUDE.md` in the shape of Cajex.
- `.sdd/REVIEW.md`: paths that are valid today, and where each one goes after the move.
- `README.md`: only the lines these changes make wrong, and one wrong path for the settings file.

## Out of scope

- Source code, tests, CI, the Makefile, `go.mod`. Lint, `tools/singleuse` and govulncheck belong to package 0A; pinned
  columns, golden files and the guard-per-route test belong to package 0B.
- The README sections about the folder layout. They are true until the code moves and are rewritten in the last wave.
- `.sdd/UL-MAP.md` and the documents of earlier features.

## Owner decisions this package writes down

| Decision | Written in |
|---|---|
| gomock stays until Phase 7, then testify/mock with mockery | `testing/go-package-by-feature.md` |
| Text for people stays Traditional Chinese | Differences table of the architecture file |
| No external name is renamed in this refactor | `refactoring.md` |
| Features may use each other's entities and domain models during the move | "Migration status" of the architecture file |
| `now func() time.Time` replaces `IClockProxy` as each feature moves | Differences table of the architecture file |
| Commits are kept, never squashed | `CLAUDE.md` |

## Assumptions

1. The shared files (`architecture.md`, `naming.md`, `code-style.md`, `persistence.md`, `testing.md`,
   `background-jobs.md`) are byte-for-byte copies, so a later `diff` against Cajex stays empty. Their examples therefore
   name Cajex things (`git`, PTY, Daemon); the differences table says what each means here.
2. `README.md` of the rules leaves out one sentence about a desktop front end that only Cajex plans, and points to the
   migration status.
3. The feature list is the 27 features of the feature map, not the shorter draft in the tooling report. Infrastructure
   package names also follow the feature map (`postgres`, `binance`, `fugle`, `yaegi`, `claude`, `telegram`).
4. "Seven raw SQL statements" are: drop index, rename index, `setval`, advisory lock, advisory unlock, and two lateral
   joins. The six partial unique indexes are not among them: GORM can express them, and they change in their own work.
5. Two old rules are not carried over because Cajex has none: public methods of one service never call each other, and a
   single-use private method may frame any held resource. Cajex allows it for locks only; other real cases are accepted
   one by one in the exception list of `tools/singleuse`.
6. The old run-record states included `noData`, which the code never had. The new text names the states the code has.
7. The feature workflow of Cajex is adopted without its playbook, which describes Cajex working on itself.
