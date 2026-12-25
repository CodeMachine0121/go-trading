# Review Report — Phase 0 Package 0C (`cajex-rules`)

- **Branch:** `refactor/p0-cajex-rules` (PR #133)
- **Reviewed range:** `main` (`4065d8e`) ... `HEAD` (`139945f`)
- **Scope:** Docs only (14 files changed, 0 production/test/CI/config code files touched)
- **Verdict:** **PASS**

## Verification summary

1. **Fidelity to Cajex (`/Users/james/workspace/SideProjects/Cajex/cajex/.claude/rules`)**
   - All six shared rule files (`architecture.md`, `naming.md`, `code-style.md`, `persistence.md`, `testing.md`, `background-jobs.md`) are byte-identical (`cmp -s` exit 0).
   - The four adapted rule files (`.claude/rules/README.md`, `refactoring.md`, `architecture/go-package-by-feature.md`, `testing/go-package-by-feature.md`) keep Cajex's section structure and translate only Cajex-specific items, plus the migration-status guidance and agreed exceptions.
2. **Correctness against this repository**
   - Every existing path, command, Make target (`make migrate`, `make mock`, `make test`, `make test-storage`), CI behavior (`.github/workflows/ci.yml`), environment variable (`BACKGROUND_JOBS_ENABLED`, `TEST_POSTGRES_DSN`), and README heading (`資料庫測試`) matches the current repository.
   - Every target-only path or tool (`internal/<feature>/`, `internal/domainerror/`, `internal/testsupport/`, `internal/utilities/`, `cmd/server/cors_middleware.go`, `internal/infrastructure/{postgres,binance,fugle,marketrouting,venuehttp,yaegi,claude,telegram}/`, `test/acceptance/`, `tools/singleuse/`, `tools/testshards/`, `.golangci.yml`) is clearly marked as target / after the move / once it exists.
   - All 27 features and 9 infrastructure packages in `.claude/rules/architecture/go-package-by-feature.md` match `BACKEND-FEATURE-MAP.md` §2 and §4.4 exactly (including all 10 import-level tiers).
   - All seven agreed exceptions from `PHASE-0-BRIEF.md` are present and match the code: exact decimals (`shopspring/decimal`), Traditional Chinese user-facing text, raw SQL in storage tests, long-running job run records (matching the real status VOs without the phantom `noData`), the 7 accepted raw SQL statements (verified against all 13 `Exec`/`Raw` calls in `internal/infrastructure/persistence/`, with the 6 partial unique indexes explicitly separated as debt), `gomock` until Phase 7, and shared entities/domain models during the move.
   - All 22 Sensitive paths from the previous `.sdd/REVIEW.md` are preserved with accurate "Today" and "After the move" mappings verified against `FEATURE-MAP.csv` and the filesystem.
   - All markdown links and anchors across the modified files resolve cleanly.
3. **Preservation of old `CLAUDE.md` facts**
   - Every product fact and rule from the previous `CLAUDE.md` that still holds is preserved in the new `CLAUDE.md` and `.claude/rules/`. The only intentional tightening is the single-use `defer` helper exception (locks only, per Cajex and `BRIEF.md` assumption 5).
4. **Commit hygiene**
   - All 9 commits use author and committer `CodeMachine0121 <CodeMachine0121@gmail.com>`, Conventional Commits messages, and no `Co-Authored-By` trailer.

## Findings

### Important

None.

### Nit

1. **`.claude/rules/architecture/go-package-by-feature.md:41-44` & `:195-212`** — The temporary cross-feature entity/domain-model import exception (overriding `naming.md:166`) lives only in `## 遷移狀態` (`:41-42`) and is not cross-referenced from `## 與共用規則的差異（本架構覆寫）` (`:195-212`), while `.claude/rules/README.md:30` and `CLAUDE.md:25` direct readers to the differences table for overrides. In addition, line 44 says `全部搬完就刪掉本節`, whereas `BACKEND-FEATURE-MAP.md` §5 defers removing the remaining cross-feature entity/domain imports to a post-move follow-up; deleting `## 遷移狀態` in Wave 19 would drop the exception before those pairs are cleaned up unless a pointer/row is kept in the differences table.
2. **`.sdd/REVIEW.md:21`** — The temporary exception note reads `Features importing each other's entities is a known exception during the move`, omitting `and domain models` (both are explicitly covered by `.claude/rules/architecture/go-package-by-feature.md:41`, `BRIEF.md:32`, and `BACKEND-FEATURE-MAP.md` §5). Scenario: during a Wave 1–18 move PR, a reviewer reading `.sdd/REVIEW.md:21` literally could flag an existing cross-feature domain-model import as an `Important` violation.
3. **`.claude/rules/architecture/go-package-by-feature.md:210`** — `background-jobs.md:15` specifies placing job interval/switch parsing and validation in a Domain Model (`BackgroundJobSettingsDomain`), whereas this repository keeps all environment-variable parsing and defaults in `internal/config/application_config.go` (shared by `cmd/server` and `cmd/migrate`). Scenario: an engineer adding a new job setting reads `background-jobs.md:15` and is unsure whether to add a `BackgroundJobSettingsDomain` or follow `internal/config/`. Mentioning `internal/config/` in row `:210` removes that ambiguity.
4. **`.claude/rules/architecture/go-package-by-feature.md:214-215`** — The Cajex-example mapping lists five items on the left (`cmd/cajex/daemon.go`, `git`, `PTY`, `Daemon`, `Worktree`) and four counterparts on the right (`cmd/server/dependencies.go`, 行情來源與交易所, 算式隔間, `server`), leaving `Worktree` unpaired.
5. **`.claude/rules/testing/go-package-by-feature.md:53`** — `go test ./internal/infrastructure/script/tests/` omits `-count=1` (present in `CLAUDE.md:155` and `.github/workflows/ci.yml:88`). Scenario: re-running the command locally from this file can return a cached pass instead of re-executing the memory-cap test.


## Fix round 1

Docs only. Not yet re-reviewed; the verdict above covers `139945f`.

| Item | Fixed in | What changed |
|---|---|---|
| Nit 1 | `f1a62f9` | The differences table has a row for the cross-feature entity and domain model exception. It outlives 「遷移狀態」 until the follow-up removes the remaining pairs |
| Nit 2 | `f1a62f9` | `.sdd/REVIEW.md` names domain models too |
| Nit 3 | `22603d0` | The job settings row points to `internal/config/`, not a `BackgroundJobSettingsDomain` |
| Nit 4 | `22603d0` | Each Cajex example has its own counterpart; `Worktree` has none |
| Nit 5 | `c610979` | The memory-cap test command has `-count=1` |
| Added: lint | `5c55fdf` | `.sdd/REVIEW.md` and `CLAUDE.md` keep `gofmt` for today and name `golangci-lint run` (goimports included) once `.golangci.yml` exists (package 0A) |
| Added: stored names | `5228391` | Lasting rule from package 0B: explicit `column:`, index, foreign key and stored `json:` names; the three tag join structs are not renamed without a join entity. Embedded structs in stored DTOs stay untagged, because a tag would nest their keys |
