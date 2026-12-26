package position

import (
	"errors"
	"fmt"
	"strings"

	"github.com/shopspring/decimal"
)

// positionSizingFailure carries only the sentence, with no sentinel, so replays and bots can each wrap it in their own; aboutFigure travels as a value so callers need not parse prose.
type positionSizingFailure struct {
	reason      string
	aboutFigure bool
}

func (failure *positionSizingFailure) Error() string {
	return failure.reason
}

func positionSizingModeFailure(reason string) error {
	return &positionSizingFailure{reason: reason}
}

func positionSizingFigureFailure(reason string) error {
	return &positionSizingFailure{reason: reason, aboutFigure: true}
}

// PositionSizingFailureAboutFigure lets a replay tell a bad figure from a bad mode.
func PositionSizingFailureAboutFigure(err error) bool {
	var failure *positionSizingFailure
	if !errors.As(err, &failure) {
		return false
	}

	return failure.aboutFigure
}

// selectablePositionSizingModes is in the order offered back when a declaration is not recognised.
var selectablePositionSizingModes = []PositionSizingModeVo{
	PositionSizingModeAllIn,
	PositionSizingModePercentage,
	PositionSizingModeFixedAmount,
}

// oneHundredPercent is what every percentage of a position is taken from.
var oneHundredPercent = decimal.NewFromInt(100)

// PositionSizingDomain settles a mode and its figure together, so no mode exists without a usable figure; its zero value is unusable.
type PositionSizingDomain struct {
	mode  PositionSizingModeVo
	value decimal.Decimal
}

// NewPositionSizingDomain defaults to staking everything and refuses figures that could never stake anything, since a tradeless replay looks like a broken system.
// A fixed amount above starting capital is allowed because the balance changes during a replay.
func NewPositionSizingDomain(
	declaredMode string, declaredValue decimal.Decimal,
) (PositionSizingDomain, error) {
	normalizedDeclaration := strings.TrimSpace(declaredMode)
	if normalizedDeclaration == "" {
		return PositionSizingDomain{mode: PositionSizingModeAllIn}, nil
	}

	for _, selectableMode := range selectablePositionSizingModes {
		if !strings.EqualFold(string(selectableMode), normalizedDeclaration) {
			continue
		}

		return newPositionSizingDomain(selectableMode, declaredValue)
	}

	selectableSpellings := make([]string, 0, len(selectablePositionSizingModes))
	for _, selectableMode := range selectablePositionSizingModes {
		selectableSpellings = append(selectableSpellings, string(selectableMode))
	}

	return PositionSizingDomain{}, positionSizingModeFailure(fmt.Sprintf(
		"每次開倉押多少只能是 %s 其中之一", strings.Join(selectableSpellings, "、")))
}

// newPositionSizingDomain is the only constructor, so a mode never coexists with a figure its rule refuses.
func newPositionSizingDomain(
	mode PositionSizingModeVo, value decimal.Decimal,
) (PositionSizingDomain, error) {
	if mode == PositionSizingModePercentage &&
		(!value.IsPositive() || value.GreaterThan(oneHundredPercent)) {
		return PositionSizingDomain{}, positionSizingFigureFailure("百分比必須大於零且不超過一百")
	}

	if mode == PositionSizingModeFixedAmount && !value.IsPositive() {
		return PositionSizingDomain{}, positionSizingFigureFailure("固定金額必須大於零")
	}

	return PositionSizingDomain{mode: mode, value: value}, nil
}

func (positionSizingDomain PositionSizingDomain) Mode() PositionSizingModeVo {
	return positionSizingDomain.mode
}

// Value is the declared figure (zero for all-in), kept so storage reads it back as it arrived rather than deriving it from StakeFor.
func (positionSizingDomain PositionSizingDomain) Value() decimal.Decimal {
	return positionSizingDomain.value
}

// NeverStakesUnder reports a percentage larger than the share the costs leave affordable, which could never stake anything at any balance; other modes cannot be judged in advance.
func (positionSizingDomain PositionSizingDomain) NeverStakesUnder(
	transactionCosts BacktestTransactionCostsDomain,
) bool {
	if positionSizingDomain.mode != PositionSizingModePercentage {
		return false
	}

	return positionSizingDomain.value.GreaterThan(
		transactionCosts.MaximumStakeFrom(oneHundredPercent))
}

// StakeFor returns the stake and whether stake plus entry charge fit the cash; unaffordable just skips this opening.
// All-in shrinks to fit the costs, while typed figures are honoured or skipped, never shrunk.
func (positionSizingDomain PositionSizingDomain) StakeFor(
	availableCash decimal.Decimal,
	transactionCosts BacktestTransactionCostsDomain,
) (decimal.Decimal, bool) {
	maximumStake := transactionCosts.MaximumStakeFrom(availableCash)

	if positionSizingDomain.mode == PositionSizingModeFixedAmount {
		return positionSizingDomain.value,
			positionSizingDomain.value.LessThanOrEqual(maximumStake)
	}

	stake := maximumStake
	if positionSizingDomain.mode == PositionSizingModePercentage {
		stake = availableCash.Mul(positionSizingDomain.value).Div(oneHundredPercent)
	}

	return stake, stake.IsPositive() && stake.LessThanOrEqual(maximumStake)
}
