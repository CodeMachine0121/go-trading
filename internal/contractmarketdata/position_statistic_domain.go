package contractmarketdata

import (
	"errors"
	"fmt"
	"time"

	"github.com/shopspring/decimal"

	"github.com/CodeMachine0121/go-trading/internal/market"
)

// ErrContractPositionStatisticValidation marks any failed position statistic or query rule; the wrapped message names the rule.
var ErrContractPositionStatisticValidation = errors.New("contract position statistic validation failed")

// ContractPositionStatisticArchiveDomain turns one daily-archive reading into a position statistic judged by the same rules as a live one.
// The archive stores a long-short ratio r, so shares are derived as r÷(1+r) and 1÷(1+r), keeping their extra decimals unrounded.
type ContractPositionStatisticArchiveDomain struct {
	statistic ContractPositionStatisticDomain
}

// NewContractPositionStatisticArchiveDomain refuses a negative ratio or missing open interest itself and leaves every other rule to NewContractPositionStatisticDomain.
func NewContractPositionStatisticArchiveDomain(
	archiveVo ContractPositionStatisticArchiveVo, currentTime time.Time,
) (ContractPositionStatisticArchiveDomain, error) {
	statistic := ContractPositionStatisticVo{
		Symbol:            archiveVo.Symbol,
		StatisticTime:     archiveVo.StatisticTime,
		OpenInterest:      archiveVo.OpenInterest.Decimal,
		OpenInterestValue: archiveVo.OpenInterestValue.Decimal,
	}

	if !archiveVo.OpenInterest.Valid {
		return ContractPositionStatisticArchiveDomain{}, fmt.Errorf(
			"%w: 缺持倉量", ErrContractPositionStatisticValidation)
	}
	if !archiveVo.OpenInterestValue.Valid {
		return ContractPositionStatisticArchiveDomain{}, fmt.Errorf(
			"%w: 缺持倉價值", ErrContractPositionStatisticValidation)
	}

	// Same order as ContractPositionStatisticDomain, so a reading wrong on both sides always names the same one.
	splits := []struct {
		name                  string
		ratio                 decimal.NullDecimal
		longShare, shortShare *decimal.NullDecimal
		longShortRatio        *decimal.NullDecimal
	}{
		{"多空人數比", archiveVo.AccountLongShortRatio,
			&statistic.AccountLongShare, &statistic.AccountShortShare, &statistic.AccountLongShortRatio},
		{"大戶多空持倉比", archiveVo.TopTraderPositionLongShortRatio,
			&statistic.TopTraderPositionLongShare, &statistic.TopTraderPositionShortShare,
			&statistic.TopTraderPositionLongShortRatio},
	}
	for _, split := range splits {
		// An absent ratio stays absent so the live rules report it as missing.
		if !split.ratio.Valid {
			continue
		}

		if split.ratio.Decimal.IsNegative() {
			return ContractPositionStatisticArchiveDomain{}, fmt.Errorf(
				"%w: %s的比值不得為負", ErrContractPositionStatisticValidation, split.name)
		}

		whole := decimal.NewFromInt(1).Add(split.ratio.Decimal)
		*split.longShare = decimal.NewNullDecimal(split.ratio.Decimal.Div(whole))
		*split.shortShare = decimal.NewNullDecimal(decimal.NewFromInt(1).Div(whole))
		*split.longShortRatio = split.ratio
	}

	statisticDomain, validationError := NewContractPositionStatisticDomain(statistic, currentTime)
	if validationError != nil {
		return ContractPositionStatisticArchiveDomain{}, validationError
	}

	return ContractPositionStatisticArchiveDomain{statistic: statisticDomain}, nil
}

func (archiveDomain ContractPositionStatisticArchiveDomain) ToEntity() ContractPositionStatistic {
	return archiveDomain.statistic.ToEntity()
}

// ContractPositionStatisticInterval is the venue's sampling grid for position statistics.
const ContractPositionStatisticInterval = 5 * time.Minute

// ContractPositionStatisticDomain only exists when every rule passed, so both long-short splits are always present.
type ContractPositionStatisticDomain struct {
	statistic ContractPositionStatistic
}

func NewContractPositionStatisticDomain(
	statisticVo ContractPositionStatisticVo, currentTime time.Time,
) (ContractPositionStatisticDomain, error) {
	contractSymbol, symbolError := market.NewTradingSymbolDomain(statisticVo.Symbol)
	if symbolError != nil {
		return ContractPositionStatisticDomain{}, fmt.Errorf(
			"%w: %w", ErrContractPositionStatisticValidation, symbolError)
	}

	statisticTime := statisticVo.StatisticTime.UTC()
	if !statisticTime.Truncate(ContractPositionStatisticInterval).Equal(statisticTime) {
		return ContractPositionStatisticDomain{}, fmt.Errorf(
			"%w: 統計時間必須落在五分鐘刻度", ErrContractPositionStatisticValidation)
	}
	if statisticTime.After(currentTime) {
		return ContractPositionStatisticDomain{}, fmt.Errorf(
			"%w: 統計時間不得指向未來", ErrContractPositionStatisticValidation)
	}

	if statisticVo.OpenInterest.IsNegative() {
		return ContractPositionStatisticDomain{}, fmt.Errorf(
			"%w: 持倉量不得為負", ErrContractPositionStatisticValidation)
	}
	if statisticVo.OpenInterestValue.IsNegative() {
		return ContractPositionStatisticDomain{}, fmt.Errorf(
			"%w: 持倉價值不得為負", ErrContractPositionStatisticValidation)
	}

	// Fixed order so a statistic missing both splits always names the same one.
	longShortSplits := []struct {
		name                  string
		longShare, shortShare decimal.NullDecimal
		longShortRatio        decimal.NullDecimal
	}{
		{"多空人數比", statisticVo.AccountLongShare, statisticVo.AccountShortShare,
			statisticVo.AccountLongShortRatio},
		{"大戶多空持倉比", statisticVo.TopTraderPositionLongShare, statisticVo.TopTraderPositionShortShare,
			statisticVo.TopTraderPositionLongShortRatio},
	}
	for _, split := range longShortSplits {
		if !split.longShare.Valid || !split.shortShare.Valid || !split.longShortRatio.Valid {
			return ContractPositionStatisticDomain{}, fmt.Errorf(
				"%w: 缺%s", ErrContractPositionStatisticValidation, split.name)
		}

		// A share of 1 is a lopsided market, not a broken reading.
		for _, share := range []decimal.Decimal{split.longShare.Decimal, split.shortShare.Decimal} {
			if share.IsNegative() || share.GreaterThan(decimal.NewFromInt(1)) {
				return ContractPositionStatisticDomain{}, fmt.Errorf(
					"%w: %s的佔比必須介於零與一之間", ErrContractPositionStatisticValidation, split.name)
			}
		}

		if split.longShortRatio.Decimal.IsNegative() {
			return ContractPositionStatisticDomain{}, fmt.Errorf(
				"%w: %s的比值不得為負", ErrContractPositionStatisticValidation, split.name)
		}
	}

	return ContractPositionStatisticDomain{statistic: ContractPositionStatistic{
		Symbol:                          contractSymbol.Value(),
		StatisticTime:                   statisticTime,
		OpenInterest:                    statisticVo.OpenInterest,
		OpenInterestValue:               statisticVo.OpenInterestValue,
		AccountLongShare:                statisticVo.AccountLongShare.Decimal,
		AccountShortShare:               statisticVo.AccountShortShare.Decimal,
		AccountLongShortRatio:           statisticVo.AccountLongShortRatio.Decimal,
		TopTraderPositionLongShare:      statisticVo.TopTraderPositionLongShare.Decimal,
		TopTraderPositionShortShare:     statisticVo.TopTraderPositionShortShare.Decimal,
		TopTraderPositionLongShortRatio: statisticVo.TopTraderPositionLongShortRatio.Decimal,
	}}, nil
}

func (statisticDomain ContractPositionStatisticDomain) ToEntity() ContractPositionStatistic {
	return statisticDomain.statistic
}

// contractPositionStatisticDay is also the span of one venue archive file.
const contractPositionStatisticDay = 24 * time.Hour

// ContractPositionStatisticHistoryDomain cuts a history sync's lookback into UTC calendar days, matching how the venue files its archive.
// Today and yesterday are walked even though they usually have no file yet, rather than guessing the venue's publishing schedule.
type ContractPositionStatisticHistoryDomain struct {
	days []ContractPositionStatisticSyncDayVo
}

func NewContractPositionStatisticHistoryDomain(
	currentTime time.Time, lookback time.Duration,
) ContractPositionStatisticHistoryDomain {
	firstDay := currentTime.UTC().Add(-lookback).Truncate(contractPositionStatisticDay)
	today := currentTime.UTC().Truncate(contractPositionStatisticDay)

	days := make([]ContractPositionStatisticSyncDayVo, 0)
	for day := firstDay; !day.After(today); day = day.Add(contractPositionStatisticDay) {
		days = append(days, ContractPositionStatisticSyncDayVo{
			Day:                day,
			FirstStatisticTime: day,
			LastStatisticTime:  day.Add(contractPositionStatisticDay - ContractPositionStatisticInterval),
		})
	}

	return ContractPositionStatisticHistoryDomain{days: days}
}

// Days are oldest first.
func (historyDomain ContractPositionStatisticHistoryDomain) Days() []ContractPositionStatisticSyncDayVo {
	return historyDomain.days
}

// IsDayComplete reports whether a day already holds one statistic per five minutes, so the archive need not be asked.
func (historyDomain ContractPositionStatisticHistoryDomain) IsDayComplete(heldCount int) bool {
	return heldCount >= int(contractPositionStatisticDay/ContractPositionStatisticInterval)
}

// contractPositionStatisticRetention is how far back the venue answers; older requests are refused outright rather than answered empty.
const contractPositionStatisticRetention = 30 * 24 * time.Hour

// contractPositionStatisticRecheckSpan re-asks behind the last held statistic to catch moments skipped while an answer was pending; it still fits one page.
const contractPositionStatisticRecheckSpan = time.Hour

// ContractPositionStatisticWindowDomain is one round's request range for one contract, never starting before what the venue still retains.
type ContractPositionStatisticWindowDomain struct {
	startTime time.Time
	endTime   time.Time
}

// NewContractPositionStatisticWindowDomain settles the window against one clock reading; hasLatest says whether latestHeld is meaningful.
func NewContractPositionStatisticWindowDomain(
	currentTime time.Time, latestHeld time.Time, hasLatest bool,
) ContractPositionStatisticWindowDomain {
	// Two grid steps inside the retention edge, because the edge keeps moving and the venue refuses anything past it.
	earliestAnswerable := currentTime.Add(-contractPositionStatisticRetention).
		Truncate(ContractPositionStatisticInterval).Add(2 * ContractPositionStatisticInterval)

	startTime := earliestAnswerable
	if hasLatest {
		startTime = latestHeld.UTC().Add(ContractPositionStatisticInterval).
			Add(-contractPositionStatisticRecheckSpan)
		if startTime.Before(earliestAnswerable) {
			startTime = earliestAnswerable
		}
	}

	return ContractPositionStatisticWindowDomain{
		startTime: startTime.UTC(),
		endTime:   currentTime.UTC().Truncate(ContractPositionStatisticInterval),
	}
}

func (windowDomain ContractPositionStatisticWindowDomain) StartTime() time.Time {
	return windowDomain.startTime
}

// EndTime is the latest statistic time that can exist yet.
func (windowDomain ContractPositionStatisticWindowDomain) EndTime() time.Time {
	return windowDomain.endTime
}

func (windowDomain ContractPositionStatisticWindowDomain) IsEmpty() bool {
	return windowDomain.startTime.After(windowDomain.endTime)
}
