# Brief: Phase 0A, toolchain and lint

**Status:** design ready, 2026-12-25. Shared rules: `works/2026-12-25-conventional-refactor-plan/PHASE-0-BRIEF.md`.

## Goal

One pinned compiler for tests and image, no known reachable vulnerability, and CI checks that turn red instead of going
quiet when folders move. **Nothing a user, client or stored row sees changes.**

## Scope

- Go 1.27.5, three vulnerable modules, Dockerfile, README version line.
- `govulncheck`, `golangci-lint` and `tools/singleuse` in CI; `lint` and `singleuse` in the Makefile.
- The stale-mock, storage-test and script-memory guards stop depending on today's folders.
- All 713 lint findings fixed; 146 single-use functions recorded as a baseline.

## Out of scope

- Fixing the 146 single-use functions (Phases 5 to 7), moving any code or test, gomock (Phase 7).
- Rules, `CLAUDE.md`, `.sdd/REVIEW.md` (0C). Column, JSON and refusal-text pins (0B).
- Pinning the existing actions to commits, job timeouts, a second test run without `-race`, `testshards`. The inventory
  suggests them; the package scope does not name them.

## Owner decisions

- gomock stays for now. Chinese text stays. No external name changes.
- Many small green commits, never squashed; author and committer `CodeMachine0121`; no `Co-Authored-By`.

## Assumptions

1. **`golang.org/x/text` goes to v0.44.0, not v0.41.0** as the inventory says: `x/net` v0.64.0 requires v0.44.0.
2. `go 1.27.4` plus `toolchain go1.27.5`, as in Cajex. The image pins `golang:1.27.5-alpine`.
3. The 5 `ineffassign` findings are fixed here although the plan lists them under Phase 1: lint cannot be required
   otherwise, and all five are overwritten values, not bugs. **Phase 1 should drop them.**
4. Those five become `var x T`. The rule against "declare, then assign" is about a value known at once; here each branch
   supplies it.
5. `govulncheck` is its own job and `publish` does not wait for it. A vulnerability published overnight turns CI red but
   cannot block an urgent release.
6. `tools/singleuse` keeps Cajex's layout, with its test beside the code, although today's `testing.md` asks for `tests/`.
7. "May only shrink" is checked by count, because a move renames entries without adding any.
