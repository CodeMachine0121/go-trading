package domains

import (
	"maps"
	"slices"
	"time"

	"github.com/shopspring/decimal"

	"github.com/CodeMachine0121/go-trading/internal/domain/models/dto"
	"github.com/CodeMachine0121/go-trading/internal/domain/models/vo"
)

// CombinedEquityCurveDomain adds curves whose candles need not line up: it adds up changes, so a curve without a candle at some moment simply keeps its last value there.
type CombinedEquityCurveDomain struct {
	openingEquity decimal.Decimal
	// changesByOpenTime is keyed by Unix seconds.
	changesByOpenTime map[int64]decimal.Decimal
}

func NewCombinedEquityCurveDomain() *CombinedEquityCurveDomain {
	return &CombinedEquityCurveDomain{changesByOpenTime: make(map[int64]decimal.Decimal)}
}

// Add counts openingEquity until the curve's own first point.
func (combinedCurveDomain *CombinedEquityCurveDomain) Add(
	openingEquity decimal.Decimal, pointDtos []dto.EquityPointDto, share decimal.Decimal,
) {
	combinedCurveDomain.openingEquity = combinedCurveDomain.openingEquity.Add(openingEquity.Mul(share))
	previousEquity := openingEquity
	for _, pointDto := range pointDtos {
		openTime := pointDto.OpenTime.Unix()
		combinedCurveDomain.changesByOpenTime[openTime] = combinedCurveDomain.changesByOpenTime[openTime].
			Add(pointDto.Equity.Sub(previousEquity).Mul(share))
		previousEquity = pointDto.Equity
	}
}

// Points holds one point per moment any curve has one, oldest first.
func (combinedCurveDomain *CombinedEquityCurveDomain) Points() []vo.EquityPointVo {
	points := make([]vo.EquityPointVo, 0, len(combinedCurveDomain.changesByOpenTime))
	equity := combinedCurveDomain.openingEquity
	for _, openTime := range slices.Sorted(maps.Keys(combinedCurveDomain.changesByOpenTime)) {
		equity = equity.Add(combinedCurveDomain.changesByOpenTime[openTime])
		points = append(points, vo.EquityPointVo{OpenTime: time.Unix(openTime, 0).UTC(), Equity: equity})
	}

	return points
}
