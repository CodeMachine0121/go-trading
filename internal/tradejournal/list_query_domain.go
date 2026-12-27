package tradejournal

import (
	"fmt"
	"strings"
	"time"

	"github.com/CodeMachine0121/go-trading/internal/market"
)

const (
	tradeListDefaultLimit = 20
	tradeListMaximumLimit = 200
)

// TradeListQueryDomain is what a person asked a journal's list to show, refused with that journal's own validation error.
type TradeListQueryDomain struct {
	queryDto        TradeListQueryDto
	validationError error
}

func NewTradeListQueryDomain(queryDto TradeListQueryDto, validationError error) TradeListQueryDomain {
	return TradeListQueryDomain{queryDto: queryDto, validationError: validationError}
}

// Filter reads the clock only when a period is asked for.
func (queryDomain TradeListQueryDomain) Filter(now func() time.Time) (TradeListFilterVo, error) {
	queryDto := queryDomain.queryDto
	filter := TradeListFilterVo{Status: queryDto.Status, Market: queryDto.Market, Limit: queryDto.Limit}

	switch TradeStatusVo(queryDto.Status) {
	case "", TradeStatusOpen, TradeStatusClosed, TradeStatusReviewed:
	default:
		return TradeListFilterVo{}, fmt.Errorf("%w: 狀態只有 open、closed 與 reviewed", queryDomain.validationError)
	}

	switch market.MarketVo(queryDto.Market) {
	case "", market.MarketCrypto, market.MarketTaiwanStock:
	default:
		return TradeListFilterVo{}, fmt.Errorf("%w: 市場只有 crypto 與 taiwanStock", queryDomain.validationError)
	}

	if symbol := strings.TrimSpace(queryDto.Symbol); symbol != "" {
		tradingSymbol, symbolError := market.NewTradingSymbolDomain(symbol)
		if symbolError != nil {
			return TradeListFilterVo{}, fmt.Errorf("%w: %w", queryDomain.validationError, symbolError)
		}
		filter.Symbol = tradingSymbol.Value()
	}

	if queryDto.Period != "" {
		periodDomain, periodError := NewTradeStatisticsPeriodDomain(queryDto.Period, queryDomain.validationError)
		if periodError != nil {
			return TradeListFilterVo{}, periodError
		}
		filter.OpenedSince = periodDomain.Since(now())
	}

	if filter.Limit <= 0 {
		filter.Limit = tradeListDefaultLimit
	}
	filter.Limit = min(filter.Limit, tradeListMaximumLimit)

	return filter, nil
}
