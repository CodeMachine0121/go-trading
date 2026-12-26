package symbolscreening

import (
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/shopspring/decimal"

	"github.com/CodeMachine0121/go-trading/internal/backtest"
	"github.com/CodeMachine0121/go-trading/internal/contractkcandle"
	"github.com/CodeMachine0121/go-trading/internal/market"
	"github.com/CodeMachine0121/go-trading/internal/position"
	"github.com/CodeMachine0121/go-trading/internal/strategyscript"
	"github.com/CodeMachine0121/go-trading/internal/tradingsymbol"
)

const (
	symbolScreeningProfileNameMaximumLength = 128
	symbolScreeningMaximumBaselineSymbols   = 10
)

var symbolScreeningPercentageCeiling = decimal.NewFromInt(100)

var symbolScreeningIntervalSteps = map[string]time.Duration{
	string(market.AggregationIntervalFourHours): 4 * time.Hour,
	string(market.AggregationIntervalOneDay):    24 * time.Hour,
}

// SymbolScreeningProfileDomain fills unset figures with the defaults and keeps every figure inside the range screening can judge.
type SymbolScreeningProfileDomain struct {
	profile SymbolScreeningProfile
}

func NewSymbolScreeningProfileDomain(
	ownerID uint, writeDto SymbolScreeningProfileWriteDto,
) (SymbolScreeningProfileDomain, error) {
	name := strings.TrimSpace(writeDto.Name)
	if name == "" || utf8.RuneCountInString(name) > symbolScreeningProfileNameMaximumLength {
		return SymbolScreeningProfileDomain{}, fmt.Errorf(
			"%w: 名稱要有 1 到 %d 個字", ErrSymbolScreeningValidation, symbolScreeningProfileNameMaximumLength)
	}
	if writeDto.StrategyScriptID == 0 {
		return SymbolScreeningProfileDomain{}, fmt.Errorf("%w: 請指定策略腳本", ErrSymbolScreeningValidation)
	}
	if _, isScreenable := symbolScreeningIntervalSteps[writeDto.AggregationInterval]; !isScreenable {
		return SymbolScreeningProfileDomain{}, fmt.Errorf(
			"%w: 看盤間隔只能是每 4 小時或每天", ErrSymbolScreeningValidation)
	}

	tradingModeDeclaration := writeDto.TradingMode
	if strings.TrimSpace(tradingModeDeclaration) == "" {
		tradingModeDeclaration = string(position.ContractTradingModeLongOnly)
	}
	tradingMode, tradingModeError := position.NewContractTradingModeDomain(tradingModeDeclaration)
	if tradingModeError != nil {
		return SymbolScreeningProfileDomain{}, fmt.Errorf("%w: %w", ErrSymbolScreeningValidation, tradingModeError)
	}

	figures := []struct {
		supplied *int
		fallback int
		minimum  int
		maximum  int
		name     string
	}{
		{writeDto.HistoryDays, 730, 180, 1825, "歷史天數"},
		{writeDto.SegmentCount, 3, 2, 6, "區段數"},
		{writeDto.MinimumTradeCount, 6, 1, 200, "最少交易筆數"},
	}
	settledFigures := make([]int, 0, len(figures))
	for _, figure := range figures {
		value := figure.fallback
		if figure.supplied != nil {
			value = *figure.supplied
		}
		if value < figure.minimum || value > figure.maximum {
			return SymbolScreeningProfileDomain{}, fmt.Errorf(
				"%w: %s要介於 %d 到 %d", ErrSymbolScreeningValidation, figure.name, figure.minimum, figure.maximum)
		}
		settledFigures = append(settledFigures, value)
	}

	amounts := []struct {
		supplied *decimal.Decimal
		fallback decimal.Decimal
		minimum  decimal.Decimal
		maximum  *decimal.Decimal
		name     string
	}{
		{writeDto.Leverage, decimal.NewFromInt(1), decimal.NewFromInt(1), nil, "槓桿倍數"},
		{writeDto.EntryCostPercentage, decimal.RequireFromString("0.05"), decimal.Zero, &symbolScreeningPercentageCeiling, "手續費百分比"},
		{writeDto.SlippagePercentage, decimal.RequireFromString("0.05"), decimal.Zero, &symbolScreeningPercentageCeiling, "滑價百分比"},
		{writeDto.MinimumAverageDailyQuoteVolume, decimal.NewFromInt(20_000_000), decimal.Zero, nil, "最低日均成交額"},
	}
	settledAmounts := make([]decimal.Decimal, 0, len(amounts))
	for _, amount := range amounts {
		value := amount.fallback
		if amount.supplied != nil {
			value = *amount.supplied
		}
		if value.LessThan(amount.minimum) || (amount.maximum != nil && value.GreaterThan(*amount.maximum)) {
			return SymbolScreeningProfileDomain{}, fmt.Errorf(
				"%w: %s超出可接受的範圍", ErrSymbolScreeningValidation, amount.name)
		}
		settledAmounts = append(settledAmounts, value)
	}

	baselineSymbols, baselineError := NewSymbolScreeningSymbolListDomain(
		strings.Join(writeDto.BaselineSymbols, ","), symbolScreeningMaximumBaselineSymbols, true)
	if baselineError != nil {
		return SymbolScreeningProfileDomain{}, baselineError
	}

	parameterValues := writeDto.ParameterValues
	if parameterValues == nil {
		parameterValues = []strategyscript.StrategyScriptParameterValueDto{}
	}

	return SymbolScreeningProfileDomain{profile: SymbolScreeningProfile{
		OwnerID:                        ownerID,
		Name:                           name,
		StrategyScriptID:               writeDto.StrategyScriptID,
		ParameterValues:                parameterValues,
		AggregationInterval:            writeDto.AggregationInterval,
		TradingMode:                    string(tradingMode.Value()),
		Leverage:                       settledAmounts[0],
		EntryCostPercentage:            settledAmounts[1],
		SlippagePercentage:             settledAmounts[2],
		HistoryDays:                    settledFigures[0],
		SegmentCount:                   settledFigures[1],
		MinimumTradeCount:              settledFigures[2],
		MinimumAverageDailyQuoteVolume: settledAmounts[3],
		BaselineSymbols:                baselineSymbols.Symbols(),
	}}, nil
}

// AcceptScript refuses a script screening cannot replay: spot, non-signal, order-flow, or one whose declared knobs reject the profile's values.
func (profileDomain SymbolScreeningProfileDomain) AcceptScript(runnableScript strategyscript.RunnableStrategyScriptDto) error {
	if runnableScript.MarketDataKind != string(market.MarketDataKindContractKCandle) {
		return fmt.Errorf("%w: 策略腳本必須吃合約行情", ErrSymbolScreeningValidation)
	}
	if runnableScript.ResultType != string(strategyscript.IndicatorResultTypeSignal) {
		return fmt.Errorf("%w: 策略腳本必須產出買賣信號", ErrSymbolScreeningValidation)
	}
	usage, usageError := strategyscript.NewStrategyScriptUsageDomain(runnableScript.Usage)
	if usageError != nil {
		return fmt.Errorf("%w: %w", ErrSymbolScreeningValidation, usageError)
	}
	if calculationError := usage.RequireCalculation("用於篩選"); calculationError != nil {
		return fmt.Errorf("%w: %w", ErrSymbolScreeningValidation, calculationError)
	}
	parameters, parametersError := strategyscript.NewStrategyScriptParametersDomain(runnableScript.Parameters)
	if parametersError != nil {
		return fmt.Errorf("%w: %w", ErrSymbolScreeningValidation, parametersError)
	}
	if _, declaresOrderFlow := parameters.OrderFlowPriceStep(); declaresOrderFlow {
		return fmt.Errorf("%w: 篩選用行情沒有逐筆成交明細，不能用需要訂單流的策略腳本", ErrSymbolScreeningValidation)
	}
	if _, applyError := parameters.Applying(profileDomain.profile.ParameterValues); applyError != nil {
		return fmt.Errorf("%w: %w", ErrSymbolScreeningValidation, applyError)
	}

	return nil
}

// Replacing keeps the stored identity, so an update rewrites the figures of the same profile.
func (profileDomain SymbolScreeningProfileDomain) Replacing(
	stored SymbolScreeningProfile,
) SymbolScreeningProfileDomain {
	profileDomain.profile.ID = stored.ID
	profileDomain.profile.CreatedAt = stored.CreatedAt

	return profileDomain
}

func (profileDomain SymbolScreeningProfileDomain) ToEntity() SymbolScreeningProfile {
	return profileDomain.profile
}

func (profileDomain SymbolScreeningProfileDomain) ToSnapshot(
	runnableScript strategyscript.RunnableStrategyScriptDto,
) SymbolScreeningSnapshotDto {
	profile := profileDomain.profile

	return SymbolScreeningSnapshotDto{
		ProfileName:                    profile.Name,
		StrategyScriptID:               profile.StrategyScriptID,
		Script:                         runnableScript.Script,
		ResultType:                     runnableScript.ResultType,
		Parameters:                     runnableScript.Parameters,
		ParameterValues:                profile.ParameterValues,
		AggregationInterval:            profile.AggregationInterval,
		TradingMode:                    profile.TradingMode,
		Leverage:                       profile.Leverage,
		EntryCostPercentage:            profile.EntryCostPercentage,
		SlippagePercentage:             profile.SlippagePercentage,
		HistoryDays:                    profile.HistoryDays,
		SegmentCount:                   profile.SegmentCount,
		MinimumTradeCount:              profile.MinimumTradeCount,
		MinimumAverageDailyQuoteVolume: profile.MinimumAverageDailyQuoteVolume,
		BaselineSymbols:                profile.BaselineSymbols,
	}
}

const symbolScreeningQuoteAsset = "USDT"

// SymbolScreeningBasicConditionDomain rules out what no replay can rescue, in order: not on the venue, not trading, too little history, too little turnover.
type SymbolScreeningBasicConditionDomain struct {
	symbol                         string
	listing                        tradingsymbol.ContractSymbolListingVo
	kCandles                       []contractkcandle.KCandleContract
	period                         SymbolScreeningPeriodDomain
	minimumAverageDailyQuoteVolume decimal.Decimal
}

func NewSymbolScreeningBasicConditionDomain(
	symbol string,
	listing tradingsymbol.ContractSymbolListingVo,
	kCandles []contractkcandle.KCandleContract,
	period SymbolScreeningPeriodDomain,
	minimumAverageDailyQuoteVolume decimal.Decimal,
) SymbolScreeningBasicConditionDomain {
	return SymbolScreeningBasicConditionDomain{
		symbol:                         symbol,
		listing:                        listing,
		kCandles:                       kCandles,
		period:                         period,
		minimumAverageDailyQuoteVolume: minimumAverageDailyQuoteVolume,
	}
}

// Judge answers whether the candidate may go on to the replay; a refusal carries the reason in the words the administrator reads.
func (basicConditionDomain SymbolScreeningBasicConditionDomain) Judge() (bool, string, SymbolScreeningFindingsDto) {
	findings := SymbolScreeningFindingsDto{}
	if !strings.HasSuffix(basicConditionDomain.symbol, symbolScreeningQuoteAsset) || !basicConditionDomain.listing.IsKnownToVenue {
		return false, "幣安沒有這個 USDT 永續合約", findings
	}
	if !basicConditionDomain.listing.IsListed {
		return false, ErrSymbolScreeningSymbolNotTrading.Error(), findings
	}

	period := basicConditionDomain.period
	requiredDays := int(period.EndTime().Sub(period.StartTime()) / symbolScreeningDay)
	historyDays := 0
	firstOpenTime := time.Time{}
	for _, kCandle := range basicConditionDomain.kCandles {
		if firstOpenTime.IsZero() || kCandle.OpenTime.Before(firstOpenTime) {
			firstOpenTime = kCandle.OpenTime
		}
	}
	if !firstOpenTime.IsZero() {
		historyDays = int(period.EndTime().Sub(firstOpenTime) / symbolScreeningDay)
	}
	findings.HistoryDays = &historyDays
	if historyDays < requiredDays {
		return false, fmt.Sprintf("歷史只有 %d 天，需要 %d 天", historyDays, requiredDays), findings
	}

	recentStart := period.EndTime().Add(-symbolScreeningRecentDays * symbolScreeningDay)
	recentQuoteVolume := decimal.Zero
	for _, kCandle := range basicConditionDomain.kCandles {
		if !kCandle.OpenTime.Before(recentStart) && kCandle.OpenTime.Before(period.EndTime()) {
			recentQuoteVolume = recentQuoteVolume.Add(kCandle.QuoteVolume)
		}
	}
	averageDailyQuoteVolume := recentQuoteVolume.Div(decimal.NewFromInt(symbolScreeningRecentDays))
	findings.AverageDailyQuoteVolume = &averageDailyQuoteVolume
	if averageDailyQuoteVolume.LessThan(basicConditionDomain.minimumAverageDailyQuoteVolume) {
		return false, fmt.Sprintf("最近 %d 天日均成交額 %s USDT，低於門檻 %s USDT", symbolScreeningRecentDays,
			averageDailyQuoteVolume.Round(0).String(), basicConditionDomain.minimumAverageDailyQuoteVolume.String()), findings
	}

	return true, "", findings
}

// SymbolScreeningPortabilityDomain judges the unchanged strategy on every segment, in order: enough trades, most segments winning, still winning without the best one.
type SymbolScreeningPortabilityDomain struct {
	segments          []SymbolScreeningSegmentVo
	results           []backtest.ContractBacktestResultDto
	minimumTradeCount int
}

func NewSymbolScreeningPortabilityDomain(
	segments []SymbolScreeningSegmentVo, results []backtest.ContractBacktestResultDto, minimumTradeCount int,
) SymbolScreeningPortabilityDomain {
	return SymbolScreeningPortabilityDomain{segments: segments, results: results, minimumTradeCount: minimumTradeCount}
}

// Judge adds the segment figures to the findings whatever the verdict, so a rejection can be checked by eye.
func (portabilityDomain SymbolScreeningPortabilityDomain) Judge(
	findings SymbolScreeningFindingsDto,
) (bool, string, SymbolScreeningFindingsDto) {
	closedTradeCount := 0
	winningSegmentCount := 0
	bestIndex := 0
	segmentFindings := make([]SymbolScreeningSegmentFindingDto, 0, len(portabilityDomain.results))
	for index, result := range portabilityDomain.results {
		segment := portabilityDomain.segments[index]
		returnRate := result.Summary.TotalReturnRate
		segmentFindings = append(segmentFindings, SymbolScreeningSegmentFindingDto{
			StartTime:        segment.StartTime,
			EndTime:          segment.EndTime,
			ReturnRate:       returnRate,
			MaximumDrawdown:  result.Summary.MaximumDrawdown,
			ClosedTradeCount: len(result.ClosedTrades),
			LiquidationCount: result.Summary.LiquidationExitCount,
		})
		closedTradeCount += len(result.ClosedTrades)
		if returnRate > 0 {
			winningSegmentCount++
		}
		if returnRate > portabilityDomain.results[bestIndex].Summary.TotalReturnRate {
			bestIndex = index
		}
	}

	compounded := 1.0
	for index, result := range portabilityDomain.results {
		if index != bestIndex {
			compounded *= 1 + result.Summary.TotalReturnRate
		}
	}
	returnWithoutBestSegment := compounded - 1
	findings.Segments = segmentFindings
	findings.ReturnWithoutBestSegment = &returnWithoutBestSegment

	switch {
	case closedTradeCount < portabilityDomain.minimumTradeCount:
		return false, fmt.Sprintf("交易太少，無法判斷（共 %d 筆，至少要 %d 筆）",
			closedTradeCount, portabilityDomain.minimumTradeCount), findings
	case winningSegmentCount*2 <= len(portabilityDomain.results):
		return false, fmt.Sprintf("多數區段虧損（%d 段裡只有 %d 段賺錢）",
			len(portabilityDomain.results), winningSegmentCount), findings
	case returnWithoutBestSegment <= 0:
		return false, fmt.Sprintf("去掉最好的一段就虧損（%.2f%%）", returnWithoutBestSegment*100), findings
	}

	return true, "", findings
}

// SymbolScreeningSymbolListDomain tidies a pasted list: full-width commas count, case and blanks do not, and the first of any repeat wins.
type SymbolScreeningSymbolListDomain struct {
	symbols []string
}

func NewSymbolScreeningSymbolListDomain(
	pasted string, maximumCount int, allowsEmpty bool,
) (SymbolScreeningSymbolListDomain, error) {
	symbols := []string{}
	seen := map[string]bool{}
	for _, piece := range strings.Split(strings.ReplaceAll(pasted, "，", ","), ",") {
		symbol := strings.ToUpper(strings.TrimSpace(piece))
		if symbol == "" || seen[symbol] {
			continue
		}
		for _, character := range symbol {
			if (character < 'A' || character > 'Z') && (character < '0' || character > '9') {
				return SymbolScreeningSymbolListDomain{}, fmt.Errorf(
					"%w: %s 只能有英文字母與數字", ErrSymbolScreeningValidation, symbol)
			}
		}
		seen[symbol] = true
		symbols = append(symbols, symbol)
	}

	if len(symbols) == 0 && !allowsEmpty {
		return SymbolScreeningSymbolListDomain{}, fmt.Errorf("%w: 沒有任何標的", ErrSymbolScreeningValidation)
	}
	if len(symbols) > maximumCount {
		return SymbolScreeningSymbolListDomain{}, fmt.Errorf(
			"%w: 一次最多 %d 個標的", ErrSymbolScreeningValidation, maximumCount)
	}

	return SymbolScreeningSymbolListDomain{symbols: symbols}, nil
}

func (symbolListDomain SymbolScreeningSymbolListDomain) Symbols() []string {
	return symbolListDomain.symbols
}
