package strategybot

import (
	"strings"
	"testing"
	"time"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/CodeMachine0121/go-trading/internal/contractmarketdata"
	"github.com/CodeMachine0121/go-trading/internal/position"
	"github.com/CodeMachine0121/go-trading/internal/tradingsymbol"
)

// aPositionPlanSettings is 50,000 staking a tenth, stop 3% and target 5%.
func aPositionPlanSettings() PositionPlanSettingsDto {
	return PositionPlanSettingsDto{
		Capital:              decimal.NewFromInt(50000),
		SizingMode:           string(position.PositionSizingModePercentage),
		SizingValue:          decimal.NewFromInt(10),
		StopLossPercentage:   decimal.NewFromInt(3),
		TakeProfitPercentage: decimal.NewFromInt(5),
	}
}

func aReferencePrice() decimal.Decimal {
	return decimal.RequireFromString("64180.5")
}

// planUnderTest fails the test if the settings are refused; cases expecting a refusal build the plan themselves.
func planUnderTest(
	t *testing.T, settings PositionPlanSettingsDto, target position.TargetPositionVo,
) (PositionPlanDto, bool) {
	t.Helper()

	positionPlan, buildError := NewPositionPlanDomain(settings)
	require.NoError(t, buildError)

	return positionPlan.PlanFor(target, aReferencePrice(), true)
}

// Real figures rather than restated formulas, so the test can't agree with itself.
func TestPositionPlanDomainSizesAPosition(t *testing.T) {
	positionPlanDto, suggests := planUnderTest(
		t, aPositionPlanSettings(), position.TargetPositionLong)

	require.True(t, suggests)
	assert.True(t, positionPlanDto.Affordable)
	// A tenth of fifty thousand.
	assert.Equal(t, "5000", positionPlanDto.Stake.String())
	// A long's stop sits below and its target above.
	assert.Equal(t, "62255.085", positionPlanDto.StopLossPrice.String())
	assert.Equal(t, "67389.525", positionPlanDto.TakeProfitPrice.String())
	assert.True(t, positionPlanDto.StopLossPrice.LessThan(aReferencePrice()))
	assert.True(t, positionPlanDto.TakeProfitPrice.GreaterThan(aReferencePrice()))
	// Measured against the stake.
	assert.Equal(t, "150", positionPlanDto.LossAtStop.String())
	assert.Equal(t, "250", positionPlanDto.GainAtTarget.String())
}

func TestPositionPlanDomainReadsEachSettingItWasGiven(t *testing.T) {
	testCases := []struct {
		name             string
		adjust           func(settings *PositionPlanSettingsDto)
		expectedStake    string
		expectStopLoss   bool
		expectTakeProfit bool
	}{
		{
			name: "staking everything needs no figure",
			adjust: func(settings *PositionPlanSettingsDto) {
				settings.SizingMode = ""
				settings.SizingValue = decimal.Zero
			},
			expectedStake:    "50000",
			expectStopLoss:   true,
			expectTakeProfit: true,
		},
		{
			name: "a fixed amount is that amount, whatever the capital is",
			adjust: func(settings *PositionPlanSettingsDto) {
				settings.SizingMode = string(position.PositionSizingModeFixedAmount)
				settings.SizingValue = decimal.NewFromInt(8000)
			},
			expectedStake:    "8000",
			expectStopLoss:   true,
			expectTakeProfit: true,
		},
		{
			name: "a stop on its own",
			adjust: func(settings *PositionPlanSettingsDto) {
				settings.TakeProfitPercentage = decimal.Zero
			},
			expectedStake:    "5000",
			expectStopLoss:   true,
			expectTakeProfit: false,
		},
		{
			name: "a target on its own",
			adjust: func(settings *PositionPlanSettingsDto) {
				settings.StopLossPercentage = decimal.Zero
			},
			expectedStake:    "5000",
			expectStopLoss:   false,
			expectTakeProfit: true,
		},
		{
			name: "neither exit at all still suggests a size",
			adjust: func(settings *PositionPlanSettingsDto) {
				settings.StopLossPercentage = decimal.Zero
				settings.TakeProfitPercentage = decimal.Zero
			},
			expectedStake:    "5000",
			expectStopLoss:   false,
			expectTakeProfit: false,
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			settings := aPositionPlanSettings()
			testCase.adjust(&settings)

			positionPlanDto, suggests := planUnderTest(t, settings, position.TargetPositionLong)

			require.True(t, suggests)
			assert.Equal(t, testCase.expectedStake, positionPlanDto.Stake.String())
			assert.Equal(t, testCase.expectStopLoss, positionPlanDto.HasStopLoss)
			assert.Equal(t, testCase.expectTakeProfit, positionPlanDto.HasTakeProfit)
		})
	}
}

// An unaffordable fixed stake is reported as such rather than printing a stake nobody can place.
func TestPositionPlanDomainSaysSoWhenTheCapitalCannotCoverTheStake(t *testing.T) {
	settings := aPositionPlanSettings()
	settings.Capital = decimal.NewFromInt(5000)
	settings.SizingMode = string(position.PositionSizingModeFixedAmount)
	settings.SizingValue = decimal.NewFromInt(8000)

	positionPlanDto, suggests := planUnderTest(t, settings, position.TargetPositionLong)

	require.True(t, suggests, "有設定就有建議，只是那個建議是「押不下去」")
	assert.False(t, positionPlanDto.Affordable)
	assert.False(t, positionPlanDto.HasStopLoss)
	assert.False(t, positionPlanDto.HasTakeProfit)
}

// Every reason for having nothing to suggest yields the same single answer.
func TestPositionPlanDomainSuggestsNothingWhenThereIsNothingToSuggest(t *testing.T) {
	testCases := []struct {
		name         string
		settings     PositionPlanSettingsDto
		target       position.TargetPositionVo
		hasReference bool
	}{
		{
			name:         "no capital was ever set",
			settings:     PositionPlanSettingsDto{},
			target:       position.TargetPositionLong,
			hasReference: true,
		},
		{
			// A sell moves to cash, so there is nothing to size.
			name:         "the round is asking to stand aside",
			settings:     aPositionPlanSettings(),
			target:       position.TargetPositionFlat,
			hasReference: true,
		},
		{
			name:         "the round is asking for no change",
			settings:     aPositionPlanSettings(),
			target:       position.TargetPositionUnchanged,
			hasReference: true,
		},
		{
			// Every exit is measured from the price, so without one nothing is computed.
			name:         "there is no price to measure from",
			settings:     aPositionPlanSettings(),
			target:       position.TargetPositionLong,
			hasReference: false,
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			positionPlan, buildError := NewPositionPlanDomain(testCase.settings)
			require.NoError(t, buildError)

			positionPlanDto, suggests := positionPlan.PlanFor(
				testCase.target, aReferencePrice(), testCase.hasReference)

			assert.False(t, suggests)
			assert.Equal(t, PositionPlanDto{}, positionPlanDto)
		})
	}
}

func TestPositionPlanDomainZeroValueSuggestsNothing(t *testing.T) {
	_, suggests := PositionPlanDomain{}.PlanFor(
		position.TargetPositionLong, aReferencePrice(), true)

	assert.False(t, suggests)
}

func TestNewPositionPlanDomainRefusesSettingsItCannotUse(t *testing.T) {
	testCases := []struct {
		name          string
		adjust        func(settings *PositionPlanSettingsDto)
		expectedWords string
	}{
		{
			name: "a percentage above a hundred",
			adjust: func(settings *PositionPlanSettingsDto) {
				settings.SizingValue = decimal.NewFromInt(150)
			},
			// The replay's own wording, carried through.
			expectedWords: "百分比必須大於零且不超過一百",
		},
		{
			name: "a fixed amount of nothing",
			adjust: func(settings *PositionPlanSettingsDto) {
				settings.SizingMode = string(position.PositionSizingModeFixedAmount)
				settings.SizingValue = decimal.Zero
			},
			expectedWords: "固定金額必須大於零",
		},
		{
			name: "a sizing mode nobody offers",
			adjust: func(settings *PositionPlanSettingsDto) {
				settings.SizingMode = "dayTrade"
			},
			expectedWords: "每次開倉押多少只能是",
		},
		{
			name: "a negative stop distance",
			adjust: func(settings *PositionPlanSettingsDto) {
				settings.StopLossPercentage = decimal.NewFromInt(-3)
			},
			expectedWords: "停損距離不得為負",
		},
		{
			name: "a stop distance past the whole price",
			adjust: func(settings *PositionPlanSettingsDto) {
				settings.StopLossPercentage = decimal.NewFromInt(120)
			},
			expectedWords: "停損距離不得超過 100%",
		},
		{
			name: "a negative target distance",
			adjust: func(settings *PositionPlanSettingsDto) {
				settings.TakeProfitPercentage = decimal.NewFromInt(-5)
			},
			expectedWords: "停利距離不得為負",
		},
		{
			name: "a target distance past the whole price",
			adjust: func(settings *PositionPlanSettingsDto) {
				settings.TakeProfitPercentage = decimal.NewFromInt(120)
			},
			expectedWords: "停利距離不得超過 100%",
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			settings := aPositionPlanSettings()
			testCase.adjust(&settings)

			_, buildError := NewPositionPlanDomain(settings)

			require.Error(t, buildError)
			assert.Contains(t, buildError.Error(), testCase.expectedWords)
		})
	}
}

// No capital means no plan, and the other settings aren't judged.
func TestNewPositionPlanDomainAcceptsNoCapitalAsNoPlan(t *testing.T) {
	settings := aPositionPlanSettings()
	settings.Capital = decimal.Zero
	settings.SizingValue = decimal.NewFromInt(150)

	positionPlan, buildError := NewPositionPlanDomain(settings)

	require.NoError(t, buildError, "沒填不是填錯")

	_, suggests := positionPlan.PlanFor(position.TargetPositionLong, aReferencePrice(), true)
	assert.False(t, suggests)
}

// A 100% distance puts a long's stop at exactly zero; absurd but arithmetic, with no principled cutoff below it.
func TestPositionPlanDomainAllowsADistanceOfTheWholePrice(t *testing.T) {
	settings := aPositionPlanSettings()
	settings.StopLossPercentage = decimal.NewFromInt(100)

	positionPlanDto, suggests := planUnderTest(t, settings, position.TargetPositionLong)

	require.True(t, suggests)
	assert.True(t, positionPlanDto.StopLossPrice.IsZero())
}

func TestPositionPlanDomainHandsItsSettingsBack(t *testing.T) {
	positionPlan, buildError := NewPositionPlanDomain(aPositionPlanSettings())
	require.NoError(t, buildError)

	settingsDto := positionPlan.ToSettingsDto()

	assert.Equal(t, "50000", settingsDto.Capital.String())
	assert.Equal(t, string(position.PositionSizingModePercentage), settingsDto.SizingMode)
	assert.Equal(t, "10", settingsDto.SizingValue.String())
	assert.Equal(t, "3", settingsDto.StopLossPercentage.String())
	assert.Equal(t, "5", settingsDto.TakeProfitPercentage.String())
}

func TestPositionPlanDomainStoresNothingForABotWithNoPlan(t *testing.T) {
	plan, buildError := NewPositionPlanDomain(PositionPlanSettingsDto{})
	require.NoError(t, buildError)

	settings := plan.ToSettingsDto()

	assert.Equal(t, "0", settings.Capital.String())
	assert.Equal(t, "", settings.SizingMode)
	assert.Equal(t, "0", settings.SizingValue.String())
	assert.Equal(t, "0", settings.StopLossPercentage.String())
	assert.Equal(t, "0", settings.TakeProfitPercentage.String())
}

func TestPositionPlanDomainSizesWithinASymbolsShare(t *testing.T) {
	testCases := []struct {
		name                 string
		settings             PositionPlanSettingsDto
		allocationPercentage string
		expectedStake        string
		expectedAffordable   bool
		expectedPartial      bool
		expectedAllocated    string
	}{
		{name: "all in stakes the whole share",
			settings:             PositionPlanSettingsDto{Capital: decimal.NewFromInt(150)},
			allocationPercentage: "50", expectedStake: "75", expectedAffordable: true, expectedPartial: true, expectedAllocated: "75"},
		{name: "a percentage is taken of the share",
			settings: PositionPlanSettingsDto{Capital: decimal.NewFromInt(1000),
				SizingMode: string(position.PositionSizingModePercentage), SizingValue: decimal.NewFromInt(10)},
			allocationPercentage: "40", expectedStake: "40", expectedAffordable: true, expectedPartial: true, expectedAllocated: "400"},
		{name: "a fixed amount past the share cannot be staked",
			settings: PositionPlanSettingsDto{Capital: decimal.NewFromInt(150),
				SizingMode: string(position.PositionSizingModeFixedAmount), SizingValue: decimal.NewFromInt(50)},
			allocationPercentage: "33.33", expectedStake: "50", expectedAffordable: false, expectedPartial: true, expectedAllocated: "49.995"},
		{name: "the whole capital reads as no share at all",
			settings: PositionPlanSettingsDto{Capital: decimal.NewFromInt(50),
				SizingMode: string(position.PositionSizingModeFixedAmount), SizingValue: decimal.NewFromInt(50)},
			allocationPercentage: "100", expectedStake: "50", expectedAffordable: true, expectedPartial: false, expectedAllocated: "0"},
		{name: "no share leaves the plan whole",
			settings:             PositionPlanSettingsDto{Capital: decimal.NewFromInt(150)},
			allocationPercentage: "0", expectedStake: "150", expectedAffordable: true, expectedPartial: false, expectedAllocated: "0"},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			positionPlan, buildError := NewPositionPlanDomain(testCase.settings)
			require.NoError(t, buildError)

			positionPlanDto, suggests := positionPlan.
				AllocatedTo(decimal.RequireFromString(testCase.allocationPercentage)).
				PlanFor(position.TargetPositionLong, aReferencePrice(), true)

			require.True(t, suggests)
			assert.Equal(t, testCase.expectedStake, positionPlanDto.Stake.String())
			assert.Equal(t, testCase.expectedAffordable, positionPlanDto.Affordable)
			assert.Equal(t, testCase.expectedPartial, positionPlanDto.PartiallyAllocated)
			assert.Equal(t, testCase.expectedAllocated, positionPlanDto.AllocatedCapital.String())
		})
	}
}

func TestPositionPlanDomainLeveragesTheShareAsMargin(t *testing.T) {
	positionPlan, buildError := NewPositionPlanDomain(PositionPlanSettingsDto{
		Capital: decimal.NewFromInt(100), Leverage: decimal.NewFromInt(5),
	})
	require.NoError(t, buildError)

	positionPlanDto, suggests := positionPlan.AllocatedTo(decimal.NewFromInt(50)).
		PlanFor(position.TargetPositionLong, aReferencePrice(), true)

	require.True(t, suggests)
	assert.Equal(t, "50", positionPlanDto.Stake.String())
	assert.Equal(t, "250", positionPlanDto.Notional.String())
	assert.Equal(t, "100", positionPlanDto.TotalCapital.String())
	assert.Equal(t, "50", positionPlanDto.AllocationPercentage.String())
}

func TestStrategyBotMessageNamesTheShareOnlyWhenItIsNotTheWhole(t *testing.T) {
	shared := suggestingBotRound()
	shared.PositionPlan.PartiallyAllocated = true
	shared.PositionPlan.AllocationPercentage = decimal.RequireFromString("33.33")
	shared.PositionPlan.TotalCapital = decimal.NewFromInt(1000)
	shared.PositionPlan.AllocatedCapital = decimal.RequireFromString("333.3")

	assert.Contains(t, NewStrategyBotMessageDomain(shared).Text(), "　・資金分配 33.33%：總金額 1000 中的 333.3")
	assert.NotContains(t, NewStrategyBotMessageDomain(suggestingBotRound()).Text(), "資金分配")
}

var precisionReferenceTime = time.Date(2026, 9, 24, 8, 0, 0, 0, time.UTC)

// aSpecifiedContract steps quantities by 0.001, has minimums of 0.001 units and 5 notional, a 0.5% smallest tier and eight-hour funding.
func aSpecifiedContract(tickSize string) tradingsymbol.ContractTradingSymbol {
	specifiedAt := precisionReferenceTime.Add(-time.Hour)
	fundingIntervalHours := 8

	return tradingsymbol.ContractTradingSymbol{
		Symbol: "BTCUSDT", IsWatched: true,
		TickSize:               decimal.NewNullDecimal(decimal.RequireFromString(tickSize)),
		QuantityStep:           decimal.NewNullDecimal(decimal.RequireFromString("0.001")),
		MinimumQuantity:        decimal.NewNullDecimal(decimal.RequireFromString("0.001")),
		MinimumNotional:        decimal.NewNullDecimal(decimal.NewFromInt(5)),
		MaintenanceMarginRate:  decimal.NewNullDecimal(decimal.RequireFromString("0.005")),
		LiquidationFeeRate:     decimal.NewNullDecimal(decimal.RequireFromString("0.005")),
		FundingIntervalHours:   &fundingIntervalHours,
		SpecificationUpdatedAt: &specifiedAt,
	}
}

func aVenue(
	contract tradingsymbol.ContractTradingSymbol, tiers []contractmarketdata.ContractMaintenanceMarginTier, fundingRate string,
) ContractStrategyBotVenueDomain {
	if fundingRate == "" {
		return NewContractStrategyBotVenueDomain(
			contract, true, tiers, contractmarketdata.ContractFundingRateSettlement{}, false)
	}

	return NewContractStrategyBotVenueDomain(contract, true, tiers,
		contractmarketdata.ContractFundingRateSettlement{FundingRate: decimal.RequireFromString(fundingRate)}, true)
}

// aPrecisionPlan is 1,000 staked whole at that leverage.
func aPrecisionPlan(leverage int64, stopLoss string, takeProfit string) PositionPlanSettingsDto {
	return PositionPlanSettingsDto{
		Capital:              decimal.NewFromInt(1000),
		StopLossPercentage:   decimal.RequireFromString(stopLoss),
		TakeProfitPercentage: decimal.RequireFromString(takeProfit),
		Leverage:             decimal.NewFromInt(leverage),
	}
}

func planOnVenue(
	t *testing.T, settings PositionPlanSettingsDto, target position.TargetPositionVo,
	referencePrice string, venue ContractStrategyBotVenueDomain,
) PositionPlanDto {
	t.Helper()

	positionPlan, buildError := NewPositionPlanDomain(settings)
	require.NoError(t, buildError)

	positionPlanDto, suggests := positionPlan.PlanOnContractVenue(
		target, decimal.RequireFromString(referencePrice), precisionReferenceTime, venue)
	require.True(t, suggests)

	return positionPlanDto
}

func TestPositionPlanDomainStepsAContractSuggestionToTheVenue(t *testing.T) {
	testCases := []struct {
		name             string
		settings         PositionPlanSettingsDto
		referencePrice   string
		tickSize         string
		expectedQuantity string
		expectedNotional string
		expectedMargin   string
		expectedStopLoss string
	}{
		{name: "five times at a hundred", settings: aPrecisionPlan(5, "2", "4"), referencePrice: "100",
			tickSize: "0.01", expectedQuantity: "50", expectedNotional: "5000", expectedMargin: "1000",
			expectedStopLoss: "98"},
		{name: "the quantity stepped down and the margin worked out again", settings: aPrecisionPlan(1, "0", "0"),
			referencePrice: "810", tickSize: "0.01", expectedQuantity: "1.234", expectedNotional: "999.54",
			expectedMargin: "999.54"},
		{name: "the stop on the nearest tick", settings: aPrecisionPlan(5, "2.03", "0"), referencePrice: "100",
			tickSize: "0.1", expectedQuantity: "50", expectedNotional: "5000", expectedMargin: "1000",
			expectedStopLoss: "98"},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			positionPlanDto := planOnVenue(t, testCase.settings, position.TargetPositionLong, testCase.referencePrice,
				aVenue(aSpecifiedContract(testCase.tickSize), nil, ""))

			require.True(t, positionPlanDto.HasQuantity)
			assert.Equal(t, testCase.expectedQuantity, positionPlanDto.Quantity.String())
			assert.Equal(t, testCase.expectedNotional, positionPlanDto.Notional.String())
			assert.Equal(t, testCase.expectedMargin, positionPlanDto.Stake.String())
			if testCase.expectedStopLoss != "" {
				assert.True(t, positionPlanDto.StopLossPrice.Equal(decimal.RequireFromString(testCase.expectedStopLoss)),
					"止損價 %s", positionPlanDto.StopLossPrice)
			}
		})
	}
}

func TestPositionPlanDomainSaysWhyTheVenueWouldRefuseASuggestion(t *testing.T) {
	fixedThree := aPrecisionPlan(1, "2", "4")
	fixedThree.SizingMode = string(position.PositionSizingModeFixedAmount)
	fixedThree.SizingValue = decimal.NewFromInt(3)

	largeMinimum := aSpecifiedContract("0.01")
	largeMinimum.MinimumQuantity = decimal.NewNullDecimal(decimal.NewFromInt(100))

	testCases := []struct {
		name           string
		settings       PositionPlanSettingsDto
		venue          ContractStrategyBotVenueDomain
		expectedReason string
		expectedWords  string
	}{
		{name: "less notional than the smallest order", settings: fixedThree,
			venue: aVenue(aSpecifiedContract("0.01"), nil, ""), expectedReason: "belowMinimumNotional",
			expectedWords: "交易所不收這一筆：名目 3 低於最小名目 5"},
		{name: "fewer units than the smallest order", settings: aPrecisionPlan(5, "2", "4"),
			venue: aVenue(largeMinimum, nil, ""), expectedReason: "belowMinimumQuantity",
			expectedWords: "交易所不收這一筆：數量 50 低於最小下單量 100"},
		{name: "more leverage than the notional's tier allows", settings: aPrecisionPlan(20, "2", "4"),
			venue: aVenue(aSpecifiedContract("0.01"), []contractmarketdata.ContractMaintenanceMarginTier{
				{Tier: 1, NotionalCap: decimal.NewFromInt(10000), MaintenanceMarginRate: decimal.RequireFromString("0.004"),
					MaximumLeverage: 125},
				{Tier: 2, NotionalFloor: decimal.NewFromInt(10000), NotionalCap: decimal.NewFromInt(50000),
					MaintenanceMarginRate: decimal.RequireFromString("0.01"), MaximumLeverage: 10},
			}, ""),
			expectedReason: "aboveTierLeverage", expectedWords: "交易所不收這一筆：名目 20000 那一級最高只能開 10 倍"},
		// Both minimums broken: quantity is reported because it is checked first.
		{name: "too few units and too little notional", settings: fixedThree,
			venue: aVenue(largeMinimum, nil, ""), expectedReason: "belowMinimumQuantity",
			expectedWords: "交易所不收這一筆：數量 0.03 低於最小下單量 100"},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			positionPlanDto := planOnVenue(t, testCase.settings, position.TargetPositionLong, "100", testCase.venue)

			require.True(t, positionPlanDto.HasVenueRefusal)
			assert.Equal(t, testCase.expectedReason, positionPlanDto.VenueRefusal.Reason)
			assert.False(t, positionPlanDto.HasStopLoss)
			assert.False(t, positionPlanDto.HasTakeProfit)
			assert.False(t, positionPlanDto.HasLiquidationPrice)

			message := NewStrategyBotMessageDomain(aPrecisionRound(positionPlanDto)).Text()
			assert.Contains(t, message, testCase.expectedWords)
			assert.NotContains(t, message, "止損")
			assert.NotContains(t, message, "止盈")
			assert.NotContains(t, message, "預估強平價")
		})
	}
}

func TestPositionPlanDomainEstimatesWhereAContractSuggestionWouldBeClosedOut(t *testing.T) {
	testCases := []struct {
		name              string
		target            position.TargetPositionVo
		expectedPrice     string
		expectedWordsSide string
	}{
		{name: "a long one below", target: position.TargetPositionLong, expectedPrice: "80.4",
			expectedWordsSide: "　・預估強平價 80.4（往下，用最小那一級估算）"},
		{name: "a short one above", target: position.TargetPositionShort, expectedPrice: "119.4",
			expectedWordsSide: "　・預估強平價 119.4（往上，用最小那一級估算）"},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			positionPlanDto := planOnVenue(t, aPrecisionPlan(5, "0", "0"), testCase.target, "100",
				aVenue(aSpecifiedContract("0.01"), nil, ""))

			require.True(t, positionPlanDto.HasLiquidationPrice)
			assert.True(t, positionPlanDto.LiquidationPrice.Equal(decimal.RequireFromString(testCase.expectedPrice)),
				"預估強平價 %s", positionPlanDto.LiquidationPrice)
			assert.True(t, positionPlanDto.LiquidationFromSmallestTier)

			message := NewStrategyBotMessageDomain(aPrecisionRound(positionPlanDto)).Text()
			assert.Contains(t, message, testCase.expectedWordsSide)
		})
	}
}

// With the full ladder the estimate uses the notional's own tier.
func TestPositionPlanDomainEstimatesFromTheNotionalsOwnTier(t *testing.T) {
	positionPlanDto := planOnVenue(t, aPrecisionPlan(5, "0", "0"), position.TargetPositionLong, "100",
		aVenue(aSpecifiedContract("0.01"), []contractmarketdata.ContractMaintenanceMarginTier{
			{Tier: 1, NotionalCap: decimal.NewFromInt(50000), MaintenanceMarginRate: decimal.RequireFromString("0.005"),
				MaximumLeverage: 125},
		}, ""))

	assert.False(t, positionPlanDto.LiquidationFromSmallestTier)
	message := NewStrategyBotMessageDomain(aPrecisionRound(positionPlanDto)).Text()
	assert.Contains(t, message, "　・預估強平價 80.4（往下）")
}

func TestPositionPlanDomainWarnsOfAStopBeyondTheEstimatedLiquidation(t *testing.T) {
	testCases := []struct {
		name          string
		stopLoss      string
		expectedWarns bool
	}{
		{name: "fifteen percent is past a close-out at about 90.45", stopLoss: "15", expectedWarns: true},
		{name: "five percent is well inside it", stopLoss: "5", expectedWarns: false},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			positionPlanDto := planOnVenue(t, aPrecisionPlan(10, testCase.stopLoss, "0"), position.TargetPositionLong, "100",
				aVenue(aSpecifiedContract("0.01"), nil, ""))

			assert.True(t, positionPlanDto.LiquidationPrice.Equal(decimal.RequireFromString("90.45")))
			assert.Equal(t, testCase.expectedWarns, positionPlanDto.LiquidatesBeforeStop)

			message := NewStrategyBotMessageDomain(aPrecisionRound(positionPlanDto)).Text()
			if testCase.expectedWarns {
				assert.Contains(t, message, "止損比預估強平價還遠：還沒到止損就會先被強制平倉")
			} else {
				assert.NotContains(t, message, "強制平倉")
			}
		})
	}
}

func TestPositionPlanDomainWarnsOfAShortStopBeyondTheEstimatedLiquidation(t *testing.T) {
	positionPlanDto := planOnVenue(t, aPrecisionPlan(10, "15", "0"), position.TargetPositionShort, "100",
		aVenue(aSpecifiedContract("0.01"), nil, ""))

	assert.True(t, positionPlanDto.LiquidatesBeforeStop)
}

func TestPositionPlanDomainSaysALowLeverageLongCannotBeClosedOut(t *testing.T) {
	positionPlanDto := planOnVenue(t, aPrecisionPlan(1, "50", "0"), position.TargetPositionLong, "100",
		aVenue(aSpecifiedContract("0.01"), nil, ""))

	assert.True(t, positionPlanDto.CannotBeLiquidated)
	assert.False(t, positionPlanDto.HasLiquidationPrice)
	assert.False(t, positionPlanDto.LiquidatesBeforeStop)
	message := NewStrategyBotMessageDomain(aPrecisionRound(positionPlanDto)).Text()
	assert.Contains(t, message, "　・這個槓桿下不會被強制平倉")
}

func TestPositionPlanDomainEstimatesWhatFundingCosts(t *testing.T) {
	testCases := []struct {
		name          string
		target        position.TargetPositionVo
		fundingRate   string
		expectedWords string
	}{
		{name: "a positive rate is paid by a long", target: position.TargetPositionLong, fundingRate: "0.0001",
			expectedWords: "　・資金費率 0.01%（最近一次結算）：每 8 小時約付 0.5（估算）"},
		{name: "a positive rate is received by a short", target: position.TargetPositionShort, fundingRate: "0.0001",
			expectedWords: "　・資金費率 0.01%（最近一次結算）：每 8 小時約收 0.5（估算）"},
		{name: "a negative rate is received by a long", target: position.TargetPositionLong, fundingRate: "-0.0001",
			expectedWords: "　・資金費率 -0.01%（最近一次結算）：每 8 小時約收 0.5（估算）"},
		{name: "a zero rate costs nothing", target: position.TargetPositionLong, fundingRate: "0",
			expectedWords: "　・資金費率 0%（最近一次結算）：每 8 小時不付也不收（估算）"},
		{name: "no settlement yet", target: position.TargetPositionLong, fundingRate: "",
			expectedWords: "　・資金費率：還沒有資金費率紀錄"},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			positionPlanDto := planOnVenue(t, aPrecisionPlan(5, "0", "0"), testCase.target, "100",
				aVenue(aSpecifiedContract("0.01"), nil, testCase.fundingRate))

			message := NewStrategyBotMessageDomain(aPrecisionRound(positionPlanDto)).Text()
			assert.Contains(t, message, testCase.expectedWords)
			if testCase.fundingRate == "" {
				assert.NotContains(t, message, "約付")
				assert.NotContains(t, message, "約收")
			}
		})
	}
}

// Without a recorded specification the plan is unrounded, has no liquidation price, uses the rough stop rule and estimates funding without an interval.
func TestPositionPlanDomainSuggestsOnAContractWithNoSpecificationYet(t *testing.T) {
	unspecified := NewContractStrategyBotVenueDomain(
		tradingsymbol.ContractTradingSymbol{Symbol: "BTCUSDT", IsWatched: true}, true, nil,
		contractmarketdata.ContractFundingRateSettlement{FundingRate: decimal.RequireFromString("0.0001")}, true)

	t.Run("figures, and the reason there are no more", func(t *testing.T) {
		positionPlanDto := planOnVenue(t, aPrecisionPlan(5, "2", "4"), position.TargetPositionLong, "100", unspecified)

		assert.True(t, positionPlanDto.LacksTradingSpecification)
		assert.Equal(t, "1000", positionPlanDto.Stake.String())
		assert.Equal(t, "5000", positionPlanDto.Notional.String())
		assert.True(t, positionPlanDto.HasStopLoss)
		assert.True(t, positionPlanDto.HasTakeProfit)
		assert.False(t, positionPlanDto.HasQuantity)
		assert.False(t, positionPlanDto.HasLiquidationPrice)

		message := NewStrategyBotMessageDomain(aPrecisionRound(positionPlanDto)).Text()
		assert.Contains(t, message, "這個合約標的還沒有交易規格：數字未照交易所規則取整，也估不出強平價")
		assert.Contains(t, message, "每次結算約付 0.5（估算）")
		assert.Contains(t, message, "止損 98（往下")
		assert.Contains(t, message, "止盈 104（往上")
		assert.NotContains(t, message, "數量")
	})

	t.Run("the rough rule warns of a close-out", func(t *testing.T) {
		positionPlanDto := planOnVenue(t, aPrecisionPlan(10, "10", "0"), position.TargetPositionLong, "100", unspecified)

		message := NewStrategyBotMessageDomain(aPrecisionRound(positionPlanDto)).Text()
		assert.Contains(t, message, "止損距離乘上槓桿已達 100%：還沒到止損就會先被強制平倉")
	})
}

// PlanOnContractVenue answers like PlanFor when there is nothing to suggest or the stake is unaffordable.
func TestPositionPlanDomainOnAContractVenueSuggestsNothingPlanForWouldNot(t *testing.T) {
	positionPlan, _ := NewPositionPlanDomain(aPrecisionPlan(5, "2", "4"))
	venue := aVenue(aSpecifiedContract("0.01"), nil, "")

	_, suggests := positionPlan.PlanOnContractVenue(
		position.TargetPositionFlat, decimal.NewFromInt(100), precisionReferenceTime, venue)
	assert.False(t, suggests)
	assert.False(t, positionPlan.NeedsVenue(position.TargetPositionFlat, true))
	assert.False(t, positionPlan.NeedsVenue(position.TargetPositionLong, false))
	assert.True(t, positionPlan.NeedsVenue(position.TargetPositionShort, true))

	fixedTwoThousand := aPrecisionPlan(5, "2", "4")
	fixedTwoThousand.SizingMode = string(position.PositionSizingModeFixedAmount)
	fixedTwoThousand.SizingValue = decimal.NewFromInt(2000)
	unaffordable := planOnVenue(t, fixedTwoThousand, position.TargetPositionLong, "100", venue)
	assert.False(t, unaffordable.Affordable)
	unaffordablePlan, _ := NewPositionPlanDomain(fixedTwoThousand)
	assert.False(t, unaffordablePlan.NeedsVenue(position.TargetPositionLong, true))
}

// aPrecisionRound is a long-and-short contract bot round that concluded buy.
func aPrecisionRound(positionPlanDto PositionPlanDto) StrategyBotRoundDto {
	return StrategyBotRoundDto{
		BotName: "合約突破", Symbol: "BTCUSDT",
		MarketDataKind: "contractKCandle", ContractTradingMode: "longShort",
		Verdict:        string(position.SignalBuy),
		ReferencePrice: decimal.NewFromInt(100), ReferenceTime: precisionReferenceTime, HasReference: true,
		PositionPlan: positionPlanDto, HasPositionPlan: true,
	}
}

func TestStrategyBotMessageKeepsASpotSuggestionAsItWas(t *testing.T) {
	positionPlan, _ := NewPositionPlanDomain(PositionPlanSettingsDto{
		Capital: decimal.NewFromInt(1000), StopLossPercentage: decimal.NewFromInt(2),
	})
	positionPlanDto, _ := positionPlan.PlanFor(position.TargetPositionLong, decimal.NewFromInt(100), true)
	round := aPrecisionRound(positionPlanDto)
	round.MarketDataKind = "kCandle"
	round.ContractTradingMode = ""

	message := NewStrategyBotMessageDomain(round).Text()

	assert.Contains(t, message, "　・開倉金額 1000\n　・止損 98（往下，虧 20）\n　⚠️ 回測要算進止損止盈")
	for _, contractOnly := range []string{"數量", "預估強平價", "資金費率", "交易規格"} {
		assert.False(t, strings.Contains(message, contractOnly), "現貨訊息不該有 %s", contractOnly)
	}
	assert.False(t, positionPlanDto.ForContract)
}

// A zero reference price yields a plan without quantity or liquidation price rather than dividing by zero.
func TestPositionPlanDomainSuggestsWithoutTheVenueAtAReferencePriceOfNothing(t *testing.T) {
	require.NotPanics(t, func() {
		positionPlanDto := planOnVenue(t, aPrecisionPlan(5, "2", "4"), position.TargetPositionLong, "0",
			aVenue(aSpecifiedContract("0.01"), nil, "0.0001"))

		assert.True(t, positionPlanDto.ForContract)
		assert.False(t, positionPlanDto.HasQuantity)
		assert.False(t, positionPlanDto.HasLiquidationPrice)
		assert.False(t, positionPlanDto.HasVenueRefusal)
		assert.True(t, positionPlanDto.HasFundingRate)
	})
}

// The close-out warning uses the unrounded liquidation price like the replay: a 5x short from 100 liquidates at 119.40298…, so a stop at the printed 119.4 fires first and must not warn.
func TestPositionPlanDomainWarnsOfACloseOutOnlyWhereTheReplayWouldCloseOut(t *testing.T) {
	testCases := []struct {
		name          string
		target        position.TargetPositionVo
		stopLoss      string
		expectedStop  string
		expectedWarns bool
	}{
		{name: "a short stop on the printed estimate but inside the raw one", target: position.TargetPositionShort,
			stopLoss: "19.4", expectedStop: "119.4", expectedWarns: false},
		{name: "a short stop past the raw estimate", target: position.TargetPositionShort,
			stopLoss: "19.41", expectedStop: "119.41", expectedWarns: true},
		{name: "a long stop just below the raw estimate", target: position.TargetPositionLong,
			stopLoss: "19.6", expectedStop: "80.4", expectedWarns: true},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			positionPlanDto := planOnVenue(t, aPrecisionPlan(5, testCase.stopLoss, "0"), testCase.target, "100",
				aVenue(aSpecifiedContract("0.01"), nil, ""))

			require.True(t, positionPlanDto.HasLiquidationPrice)
			assert.True(t, positionPlanDto.StopLossPrice.Equal(decimal.RequireFromString(testCase.expectedStop)),
				"止損價 %s", positionPlanDto.StopLossPrice)
			assert.Equal(t, testCase.expectedWarns, positionPlanDto.LiquidatesBeforeStop)
		})
	}
}

// A liquidation price that rounds to zero on the tick is reported as no close-out, never as a price of zero.
func TestPositionPlanDomainNeverPrintsALiquidationPriceOfNothing(t *testing.T) {
	settings := aPrecisionPlan(1, "50", "0")
	settings.Leverage = decimal.RequireFromString("1.001")

	positionPlanDto := planOnVenue(t, settings, position.TargetPositionLong, "100",
		aVenue(aSpecifiedContract("1"), nil, ""))

	assert.True(t, positionPlanDto.CannotBeLiquidated)
	assert.False(t, positionPlanDto.HasLiquidationPrice)
	assert.False(t, positionPlanDto.LiquidatesBeforeStop)
	message := NewStrategyBotMessageDomain(aPrecisionRound(positionPlanDto)).Text()
	assert.Contains(t, message, "這個槓桿下不會被強制平倉")
	assert.NotContains(t, message, "預估強平價 0")
}
