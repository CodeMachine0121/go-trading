package domains_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/CodeMachine0121/go-trading/internal/domain/models/domains"
	"github.com/CodeMachine0121/go-trading/internal/domain/models/dto"
	"github.com/CodeMachine0121/go-trading/internal/market"
)

func contractSourceNamed(label string, strategyScriptID uint) dto.TradingStrategySignalSourceWriteDto {
	source := sourceNamed(label, strategyScriptID)
	source.DeclaredMarketDataKind = string(market.MarketDataKindContractKCandle)

	return source
}

func aContractTradingStrategyWriteDto() dto.TradingStrategyWriteDto {
	writeDto := aTradingStrategyWriteDto()
	writeDto.MarketDataKind = string(market.MarketDataKindContractKCandle)
	writeDto.SignalSources = []dto.TradingStrategySignalSourceWriteDto{
		contractSourceNamed("A", 1), contractSourceNamed("B", 2),
	}

	return writeDto
}

func TestTradingStrategyMarketDataKind(t *testing.T) {
	t.Run("a contract trading strategy of contract sources is accepted", func(t *testing.T) {
		tradingStrategy, err := domains.NewTradingStrategyDomain(aContractTradingStrategyWriteDto())

		require.NoError(t, err)
		assert.Equal(t, "contractKCandle", tradingStrategy.ToEntity().MarketDataKind)
	})

	t.Run("saying nothing about the kind is the K candle, as every trading strategy was", func(t *testing.T) {
		tradingStrategy, err := domains.NewTradingStrategyDomain(aTradingStrategyWriteDto())

		require.NoError(t, err)
		assert.Equal(t, "kCandle", tradingStrategy.ToEntity().MarketDataKind)
	})

	testCases := []struct {
		name     string
		writeDto func() dto.TradingStrategyWriteDto
	}{
		{
			name: "a contract trading strategy with a K candle source is refused naming it",
			writeDto: func() dto.TradingStrategyWriteDto {
				writeDto := aContractTradingStrategyWriteDto()
				writeDto.SignalSources[0] = sourceNamed("A", 1)

				return writeDto
			},
		},
		{
			name: "a K candle trading strategy with a contract source is refused naming it",
			writeDto: func() dto.TradingStrategyWriteDto {
				writeDto := aTradingStrategyWriteDto()
				writeDto.SignalSources[0] = contractSourceNamed("A", 1)

				return writeDto
			},
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			_, err := domains.NewTradingStrategyDomain(testCase.writeDto())

			require.ErrorIs(t, err, domains.ErrTradingStrategyValidation)
			assert.Contains(t, err.Error(), `信號來源 "A"`)
			assert.Contains(t, err.Error(), "都要吃同一種行情")
		})
	}

	t.Run("a kind that does not exist is refused", func(t *testing.T) {
		writeDto := aTradingStrategyWriteDto()
		writeDto.MarketDataKind = "option"

		_, err := domains.NewTradingStrategyDomain(writeDto)

		require.ErrorIs(t, err, domains.ErrTradingStrategyValidation)
	})
}

// A trading strategy only answers buy, sell or hold; a trading mode sent with it is refused, never dropped in silence.
func TestTradingStrategyRefusesATradingMode(t *testing.T) {
	testCases := []struct {
		name         string
		writeDto     func() dto.TradingStrategyWriteDto
		declaredMode string
	}{
		{name: "a contract trading strategy sent short only", writeDto: aContractTradingStrategyWriteDto, declaredMode: "shortOnly"},
		{name: "a contract trading strategy sent long and short", writeDto: aContractTradingStrategyWriteDto, declaredMode: "longShort"},
		{name: "a K candle trading strategy sent a mode", writeDto: aTradingStrategyWriteDto, declaredMode: "longOnly"},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			writeDto := testCase.writeDto()
			writeDto.DeclaredTradingMode = testCase.declaredMode

			_, err := domains.NewTradingStrategyDomain(writeDto)

			require.ErrorIs(t, err, domains.ErrTradingStrategyValidation)
			assert.Contains(t, err.Error(), "交易方向改由機器人在自己身上選，回測時由那一次說")
		})
	}

	t.Run("a contract trading strategy saying nothing about a mode is accepted", func(t *testing.T) {
		_, err := domains.NewTradingStrategyDomain(aContractTradingStrategyWriteDto())

		require.NoError(t, err)
	})
}

func TestMarketDataKindOfARewrittenTradingStrategy(t *testing.T) {
	kCandleKind, err := market.NewMarketDataKindDomain("kCandle")
	require.NoError(t, err)
	contractKind, err := market.NewMarketDataKindDomain("contractKCandle")
	require.NoError(t, err)

	t.Run("a rewrite saying nothing keeps the stored kind", func(t *testing.T) {
		retained, retainError := domains.NewTradingStrategyMarketDataKindDomain(contractKind).Retaining("")

		require.NoError(t, retainError)
		assert.Equal(t, market.MarketDataKindContractKCandle, retained.Value())
	})

	t.Run("a rewrite restating the kind changes nothing", func(t *testing.T) {
		retained, retainError := domains.NewTradingStrategyMarketDataKindDomain(kCandleKind).Retaining("kCandle")

		require.NoError(t, retainError)
		assert.Equal(t, market.MarketDataKindKCandle, retained.Value())
	})

	t.Run("a rewrite naming the other kind is refused", func(t *testing.T) {
		_, retainError := domains.NewTradingStrategyMarketDataKindDomain(kCandleKind).Retaining("contractKCandle")

		require.ErrorIs(t, retainError, domains.ErrTradingStrategyValidation)
		assert.Contains(t, retainError.Error(), "行情種類建立後不得更換")
	})
}

func TestATradingStrategyOfAnUnknownKindIsRefused(t *testing.T) {
	t.Run("a trading strategy saved with a source of an unknown kind", func(t *testing.T) {
		writeDto := aTradingStrategyWriteDto()
		writeDto.SignalSources[0].DeclaredMarketDataKind = "option"

		_, err := domains.NewTradingStrategyDomain(writeDto)

		require.ErrorIs(t, err, domains.ErrTradingStrategyValidation)
	})

	t.Run("a rewrite naming an unknown kind", func(t *testing.T) {
		kCandleKind, err := market.NewMarketDataKindDomain("")
		require.NoError(t, err)

		_, retainError := domains.NewTradingStrategyMarketDataKindDomain(kCandleKind).Retaining("option")

		require.ErrorIs(t, retainError, domains.ErrTradingStrategyValidation)
	})
}
