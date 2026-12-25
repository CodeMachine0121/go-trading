# Review Report — 2026-12-25-conventional-code

Rules: `.sdd/REVIEW.md`
Design: `.sdd/2026-12-25-conventional-code/DESIGN.md`
Base branch: `main`

Rounds are appended in order, by another model than the author. Never edit a past round.

---

## Before the first round — breaking the guards on purpose

Recorded by the author at the end of wave 0, on `020757f`. Each break was made in a scratch clone and thrown away.

| Break | What answered |
|---|---|
| `KCandleRequest` moved to `internal/kcandle`, its handler answers without `Keep` | `TestAMalformedBodyIsAnsweredWithTheSameTypeNames` fails and shows `kcandle.KCandleRequest` where `models.KCandleRequest` was |
| Sign-in guard taken off `POST /strategy-scripts` | `TestEveryRouteKeepsItsGuardsInOrder`, `TestEveryRouteButTheDeliberatelyOpenOnesRequiresSignIn` and `TestEveryGuardedRouteRefusesAMissingSignIn` fail |
| `BacktestRunResult` moved to `internal/backtest` and left out of the list of checked entities | `TestEverythingStoredAsJsonNamesItsKeys` fails: "an entity with a JSON column is not checked", 11 columns found, 7 checked |
| `KCandleRequest` moved to another file with one line of `ToWriteDto` changed | `declarationdiff` prints `changed method KCandleRequest.ToWriteDto (… -> …)`, `1 differ, of 10361 names`, and exits 1 |
| `KCandleRequest` given a `[]money.Decimal` field, `money` being an import alias of `shopspring/decimal` | `TestNoRequestOrAssistantArgumentReadsAnAmountAsAPlainDecimal` fails |
