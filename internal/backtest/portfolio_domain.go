package backtest

import (
	"fmt"
	"slices"
	"strings"

	"github.com/shopspring/decimal"

	"github.com/CodeMachine0121/go-trading/internal/market"
	"github.com/CodeMachine0121/go-trading/internal/position"
)

const (
	maximumPortfolioSymbolCount = 10
	// maximumJoinedSymbolLength is what a run's symbol column holds.
	maximumJoinedSymbolLength = 255
)

var portfolioWeightTolerance = decimal.RequireFromString("0.001")

// BacktestPortfolioDomain is one submission spread over several symbols, each with a fixed share it never lends to or borrows from another.
type BacktestPortfolioDomain struct {
	request BacktestRunRequestDto
	symbols []string
	// shares are the weights over their own sum, the last one taking the rounding, so the money handed out is exactly the money given.
	shares []decimal.Decimal
}

// NewBacktestPortfolioDomain expects a request that carries a portfolio.
func NewBacktestPortfolioDomain(request BacktestRunRequestDto) (BacktestPortfolioDomain, error) {
	portfolio := *request.Portfolio
	if len(portfolio.Symbols) == 0 {
		return BacktestPortfolioDomain{}, BacktestValidationFailure(
			BacktestPortfolioSymbolsField, "投資組合至少要有一個交易標的")
	}
	if len(portfolio.Symbols) > maximumPortfolioSymbolCount {
		return BacktestPortfolioDomain{}, BacktestValidationFailure(BacktestPortfolioSymbolsField, fmt.Sprintf(
			"投資組合最多 %d 個交易標的，這次有 %d 個", maximumPortfolioSymbolCount, len(portfolio.Symbols)))
	}

	symbols := make([]string, 0, len(portfolio.Symbols))
	for _, declaredSymbol := range portfolio.Symbols {
		tradingSymbol, symbolError := market.NewTradingSymbolDomain(strings.TrimSpace(declaredSymbol))
		if symbolError != nil {
			return BacktestPortfolioDomain{}, BacktestValidationFailure(
				BacktestPortfolioSymbolsField, symbolError.Error())
		}
		if slices.Contains(symbols, tradingSymbol.Value()) {
			return BacktestPortfolioDomain{}, BacktestValidationFailure(BacktestPortfolioSymbolsField, fmt.Sprintf(
				"投資組合裡 %s 重複了", tradingSymbol.Value()))
		}
		symbols = append(symbols, tradingSymbol.Value())
	}

	if len(portfolio.Weights) != len(symbols) {
		return BacktestPortfolioDomain{}, BacktestValidationFailure(BacktestPortfolioWeightsField, fmt.Sprintf(
			"權重要和交易標的一樣多：%d 個標的、%d 個權重", len(symbols), len(portfolio.Weights)))
	}
	for weightIndex, weight := range portfolio.Weights {
		if !weight.IsPositive() {
			return BacktestPortfolioDomain{}, BacktestValidationFailure(BacktestPortfolioWeightsField, fmt.Sprintf(
				"%s 的權重必須大於零", symbols[weightIndex]))
		}
	}
	weightSum := decimal.Sum(decimal.Zero, portfolio.Weights...)
	if weightSum.Sub(backtestUnitCapital).Abs().GreaterThan(portfolioWeightTolerance) {
		return BacktestPortfolioDomain{}, BacktestValidationFailure(BacktestPortfolioWeightsField, fmt.Sprintf(
			"權重加起來要是 1（容許誤差 %s），這次加起來是 %s", portfolioWeightTolerance, weightSum))
	}

	shares := make([]decimal.Decimal, 0, len(symbols))
	unallocated := backtestUnitCapital
	for _, weight := range portfolio.Weights[:len(symbols)-1] {
		share := weight.Div(weightSum)
		shares = append(shares, share)
		unallocated = unallocated.Sub(share)
	}
	portfolioDomain := BacktestPortfolioDomain{
		request: request, symbols: symbols, shares: append(shares, unallocated)}
	if len(portfolioDomain.JoinedSymbol()) > maximumJoinedSymbolLength {
		return BacktestPortfolioDomain{}, BacktestValidationFailure(BacktestPortfolioSymbolsField, fmt.Sprintf(
			"投資組合的交易標的名稱加起來太長了，最多 %d 個字元", maximumJoinedSymbolLength))
	}

	declaredSymbol, isSplit := "", false
	switch {
	case request.SpotScript != nil:
		declaredSymbol, isSplit = request.SpotScript.Symbol, !request.SpotScript.ValidationStartTime.IsZero()
	case request.SpotTradingStrategy != nil:
		declaredSymbol = request.SpotTradingStrategy.Symbol
		isSplit = !request.SpotTradingStrategy.ValidationStartTime.IsZero()
	}
	if declaredSymbol != "" && !slices.Contains(symbols, strings.ToUpper(strings.TrimSpace(declaredSymbol))) {
		return BacktestPortfolioDomain{}, BacktestValidationFailure(BacktestPortfolioSymbolsField, fmt.Sprintf(
			"另外指定的交易標的 %s 不在投資組合裡", declaredSymbol))
	}
	if isSplit {
		return BacktestPortfolioDomain{}, BacktestValidationFailure(
			BacktestValidationStartTimeField, "投資組合回測不能切成樣本內與驗證兩段")
	}

	return portfolioDomain, nil
}

func (portfolioDomain BacktestPortfolioDomain) Symbols() []string {
	return portfolioDomain.symbols
}

// JoinedSymbol names the whole portfolio where a single symbol's name would stand.
func (portfolioDomain BacktestPortfolioDomain) JoinedSymbol() string {
	return strings.Join(portfolioDomain.symbols, ",")
}

// SleeveRequest is an ordinary single-symbol request with every amount of money cut down to that symbol's share; the submission itself is left as it was.
func (portfolioDomain BacktestPortfolioDomain) SleeveRequest(symbolIndex int) BacktestRunRequestDto {
	symbol, share := portfolioDomain.symbols[symbolIndex], NewPortfolioShareDomain(portfolioDomain.shares[symbolIndex])
	sleeveRequest := BacktestRunRequestDto{}
	if portfolioDomain.request.SpotScript != nil {
		scriptRequest := *portfolioDomain.request.SpotScript
		scriptRequest.Symbol = symbol
		scriptRequest.InitialCapital = share.Of(scriptRequest.InitialCapital)
		scriptRequest.PositionSizingValue = share.OfPositionSizing(
			scriptRequest.PositionSizingMode, scriptRequest.PositionSizingValue)
		scriptRequest.Execution = share.OfExecution(scriptRequest.Execution)
		sleeveRequest.SpotScript = &scriptRequest
	}
	if portfolioDomain.request.SpotTradingStrategy != nil {
		strategyRequest := *portfolioDomain.request.SpotTradingStrategy
		strategyRequest.Symbol = symbol
		strategyRequest.InitialCapital = share.Of(strategyRequest.InitialCapital)
		strategyRequest.PositionSizingValue = share.OfPositionSizing(
			strategyRequest.PositionSizingMode, strategyRequest.PositionSizingValue)
		strategyRequest.Execution = share.OfExecution(strategyRequest.Execution)
		sleeveRequest.SpotTradingStrategy = &strategyRequest
	}

	return sleeveRequest
}

// RequireOneMarket takes each symbol's market in the portfolio's order; calendars and trading days could not be shared across two.
func (portfolioDomain BacktestPortfolioDomain) RequireOneMarket(markets []market.MarketDomain) error {
	for symbolIndex, market := range markets {
		if market.Value() != markets[0].Value() {
			return BacktestValidationFailure(BacktestPortfolioSymbolsField, fmt.Sprintf(
				"投資組合的交易標的要在同一個市場：%s 和 %s 不是",
				portfolioDomain.symbols[0], portfolioDomain.symbols[symbolIndex]))
		}
	}

	return nil
}

// Combined expects one finished sleeve per symbol, in the portfolio's order.
func (portfolioDomain BacktestPortfolioDomain) Combined(sleeves []BacktestSleeveDomain) BacktestResultDto {
	return NewBacktestPortfolioResultDomain(portfolioDomain, sleeves).ToDto()
}

// PortfolioShareDomain is one symbol's part of the portfolio's money.
type PortfolioShareDomain struct {
	share decimal.Decimal
}

func NewPortfolioShareDomain(share decimal.Decimal) PortfolioShareDomain {
	return PortfolioShareDomain{share: share}
}

func (shareDomain PortfolioShareDomain) Of(amount decimal.Decimal) decimal.Decimal {
	return amount.Mul(shareDomain.share)
}

// OfPositionSizing cuts a fixed amount only: a percentage is of the symbol's own capital, which is already its share.
func (shareDomain PortfolioShareDomain) OfPositionSizing(declaredMode string, value decimal.Decimal) decimal.Decimal {
	if strings.EqualFold(strings.TrimSpace(declaredMode), string(position.PositionSizingModeFixedAmount)) {
		return shareDomain.Of(value)
	}

	return value
}

// OfExecution is a copy with every fixed amount of money cut to the share, sharing nothing the caller could see change.
func (shareDomain PortfolioShareDomain) OfExecution(executionDto BacktestExecutionDto) BacktestExecutionDto {
	if executionDto.RecurringDeposit != nil {
		recurringDeposit := *executionDto.RecurringDeposit
		recurringDeposit.Amount = shareDomain.Of(recurringDeposit.Amount)
		executionDto.RecurringDeposit = &recurringDeposit
	}
	if executionDto.OrderSizing != nil {
		orderSizing := *executionDto.OrderSizing
		orderSizing.Value = shareDomain.Of(orderSizing.Value)
		executionDto.OrderSizing = &orderSizing
	}

	return executionDto
}
