package persistence_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/CodeMachine0121/go-trading/internal/infrastructure/persistence"
	"github.com/CodeMachine0121/go-trading/internal/market"
	"github.com/CodeMachine0121/go-trading/internal/position"
	"github.com/CodeMachine0121/go-trading/internal/tradingstrategy"
	"github.com/CodeMachine0121/go-trading/internal/user"
)

const tradingStrategyRowOwnerID = uint(1)

// newTradingStrategyTestDatabase seeds the owner that the foreign key requires.
func newTradingStrategyTestDatabase(t *testing.T) *gorm.DB {
	database := newTestDatabase(t)
	require.NoError(t, database.WithContext(t.Context()).Create(&user.User{
		ID: tradingStrategyRowOwnerID, Email: "rules-owner@example.com", PasswordProof: "a-proof",
	}).Error)

	return database
}

// aTradingStrategyRow is one set of rules with two sources and two condition trees:
//
//	buy:  ( A=buy and B=buy )
//	sell: A=sell
//
// The nested buy tree forces the write path to recurse.
func aTradingStrategyRow(name string) tradingstrategy.TradingStrategy {
	return tradingstrategy.TradingStrategy{
		OwnerID: tradingStrategyRowOwnerID, Name: name,
		SignalSources: []tradingstrategy.TradingStrategySignalSource{
			{Label: "A", StrategyScriptID: 9, AggregationInterval: "1h",
				ParameterValues: []tradingstrategy.TradingStrategySignalSourceParameterValue{
					{Name: "回看根數", Value: 20},
				}},
			{Label: "B", StrategyScriptID: 10, AggregationInterval: "5m"},
		},
		ConditionNodes: []tradingstrategy.TradingStrategyConditionNode{
			{Side: string(tradingstrategy.TradingStrategyConditionSideBuy), Position: 0,
				Operator: string(tradingstrategy.ConditionOperatorAnd),
				Children: []tradingstrategy.TradingStrategyConditionNode{
					{Side: string(tradingstrategy.TradingStrategyConditionSideBuy), Position: 0,
						SourceLabel: "A", ExpectedSignal: string(position.SignalBuy)},
					{Side: string(tradingstrategy.TradingStrategyConditionSideBuy), Position: 1,
						SourceLabel: "B", ExpectedSignal: string(position.SignalBuy)},
				}},
			{Side: string(tradingstrategy.TradingStrategyConditionSideSell), Position: 0,
				SourceLabel: "A", ExpectedSignal: string(position.SignalSell)},
		},
	}
}

func TestTradingStrategyRepositorySaveAndReadBackAWholeOne(t *testing.T) {
	database := newTradingStrategyTestDatabase(t)
	repository := persistence.NewTradingStrategyRepository(database)

	saved, saveError := repository.Save(t.Context(), aTradingStrategyRow("黃金交叉"))
	require.NoError(t, saveError)
	require.NotZero(t, saved.ID)

	read, findError := repository.FindOne(t.Context(), saved.ID)
	require.NoError(t, findError)

	assert.Equal(t, "黃金交叉", read.Name)
	require.Len(t, read.SignalSources, 2)
	require.Len(t, read.ConditionNodes, 4)

	tradingStrategyDto := read.ToDto()
	assert.Equal(t, string(tradingstrategy.ConditionOperatorAnd), tradingStrategyDto.BuyCondition.Operator)
	require.Len(t, tradingStrategyDto.BuyCondition.Conditions, 2)
	assert.Equal(t, "A", tradingStrategyDto.BuyCondition.Conditions[0].SourceLabel)
	assert.Equal(t, "B", tradingStrategyDto.BuyCondition.Conditions[1].SourceLabel)
	assert.Equal(t, "A", tradingStrategyDto.SellCondition.SourceLabel)
	assert.Equal(t, string(position.SignalSell), tradingStrategyDto.SellCondition.Signal)

	sourceValues := map[string][]float64{}
	for _, signalSource := range tradingStrategyDto.SignalSources {
		for _, parameterValue := range signalSource.ParameterValues {
			sourceValues[signalSource.Label] = append(
				sourceValues[signalSource.Label], parameterValue.Value)
		}
	}
	assert.Equal(t, []float64{20}, sourceValues["A"])
	assert.Empty(t, sourceValues["B"])
}

func TestTradingStrategyRepositorySaveReplacesTheSourcesAndTreesItHadBefore(t *testing.T) {
	database := newTradingStrategyTestDatabase(t)
	repository := persistence.NewTradingStrategyRepository(database)

	saved, saveError := repository.Save(t.Context(), aTradingStrategyRow("黃金交叉"))
	require.NoError(t, saveError)

	rewritten := aTradingStrategyRow("死亡交叉")
	rewritten.ID = saved.ID
	rewritten.SignalSources = []tradingstrategy.TradingStrategySignalSource{
		{Label: "C", StrategyScriptID: 11, AggregationInterval: "1d"},
	}
	rewritten.ConditionNodes = []tradingstrategy.TradingStrategyConditionNode{
		{Side: string(tradingstrategy.TradingStrategyConditionSideBuy), Position: 0,
			SourceLabel: "C", ExpectedSignal: string(position.SignalBuy)},
		{Side: string(tradingstrategy.TradingStrategyConditionSideSell), Position: 0,
			SourceLabel: "C", ExpectedSignal: string(position.SignalSell)},
	}

	rewrittenRow, rewriteError := repository.Save(t.Context(), rewritten)
	require.NoError(t, rewriteError)

	assert.Equal(t, saved.ID, rewrittenRow.ID)
	assert.Equal(t, "死亡交叉", rewrittenRow.Name)
	// Nothing of the old children remains after a rewrite.
	require.Len(t, rewrittenRow.SignalSources, 1)
	assert.Equal(t, "C", rewrittenRow.SignalSources[0].Label)
	require.Len(t, rewrittenRow.ConditionNodes, 2)
}

func TestTradingStrategyRepositorySaveLeavesTheOwnerAndCreationAlone(t *testing.T) {
	database := newTradingStrategyTestDatabase(t)
	repository := persistence.NewTradingStrategyRepository(database)

	stranger := aSecondOwner(t, database)

	saved, saveError := repository.Save(t.Context(), aTradingStrategyRow("黃金交叉"))
	require.NoError(t, saveError)

	rewritten := aTradingStrategyRow("黃金交叉")
	rewritten.ID = saved.ID
	rewritten.OwnerID = stranger

	rewrittenRow, rewriteError := repository.Save(t.Context(), rewritten)
	require.NoError(t, rewriteError)

	assert.Equal(t, tradingStrategyRowOwnerID, rewrittenRow.OwnerID)
	assert.Equal(t, saved.CreatedAt.UTC(), rewrittenRow.CreatedAt.UTC())
}

// The market data kind is fixed at creation because every source was validated against it.
func TestTradingStrategyRepositorySaveNeverRewritesTheKind(t *testing.T) {
	database := newTradingStrategyTestDatabase(t)
	repository := persistence.NewTradingStrategyRepository(database)

	contractRules := aTradingStrategyRow("合約黃金交叉")
	contractRules.MarketDataKind = string(market.MarketDataKindContractKCandle)
	saved, saveError := repository.Save(t.Context(), contractRules)
	require.NoError(t, saveError)
	assert.Equal(t, "contractKCandle", saved.MarketDataKind)

	rewritten := aTradingStrategyRow("合約黃金交叉")
	rewritten.ID = saved.ID
	rewritten.MarketDataKind = string(market.MarketDataKindKCandle)

	rewrittenRow, rewriteError := repository.Save(t.Context(), rewritten)
	require.NoError(t, rewriteError)

	assert.Equal(t, "contractKCandle", rewrittenRow.MarketDataKind)
}

func TestTradingStrategyRepositorySaveRefusesANameThisPersonAlreadyUses(t *testing.T) {
	database := newTradingStrategyTestDatabase(t)
	repository := persistence.NewTradingStrategyRepository(database)

	_, saveError := repository.Save(t.Context(), aTradingStrategyRow("黃金交叉"))
	require.NoError(t, saveError)

	_, secondError := repository.Save(t.Context(), aTradingStrategyRow("黃金交叉"))

	require.ErrorIs(t, secondError, tradingstrategy.ErrTradingStrategyNameConflict)
	assert.ErrorContains(t, secondError, "黃金交叉")
}

func TestTradingStrategyRepositoryLetsTwoPeopleUseOneName(t *testing.T) {
	database := newTradingStrategyTestDatabase(t)
	repository := persistence.NewTradingStrategyRepository(database)

	stranger := aSecondOwner(t, database)

	_, saveError := repository.Save(t.Context(), aTradingStrategyRow("黃金交叉"))
	require.NoError(t, saveError)

	strangersRow := aTradingStrategyRow("黃金交叉")
	strangersRow.OwnerID = stranger

	_, strangersError := repository.Save(t.Context(), strangersRow)
	require.NoError(t, strangersError)

	mine, listError := repository.FindAllByOwner(t.Context(), tradingStrategyRowOwnerID)
	require.NoError(t, listError)
	assert.Len(t, mine, 1)
}

func TestTradingStrategyRepositoryFindOneReportsTheDomainsNotFound(t *testing.T) {
	repository := persistence.NewTradingStrategyRepository(newTradingStrategyTestDatabase(t))

	_, findError := repository.FindOne(t.Context(), 4242)

	require.ErrorIs(t, findError, tradingstrategy.ErrTradingStrategyNotFound)
}

func TestTradingStrategyRepositoryDeleteTakesTheSourcesAndTreesWithIt(t *testing.T) {
	database := newTradingStrategyTestDatabase(t)
	repository := persistence.NewTradingStrategyRepository(database)

	saved, saveError := repository.Save(t.Context(), aTradingStrategyRow("黃金交叉"))
	require.NoError(t, saveError)

	require.NoError(t, repository.Delete(t.Context(), saved.ID))

	_, findError := repository.FindOne(t.Context(), saved.ID)
	require.ErrorIs(t, findError, tradingstrategy.ErrTradingStrategyNotFound)

	// The cascade is declared in the schema, not performed in Go.
	remainingSources := int64(0)
	require.NoError(t, database.WithContext(t.Context()).
		Model(&tradingstrategy.TradingStrategySignalSource{}).Count(&remainingSources).Error)
	assert.Zero(t, remainingSources)

	remainingNodes := int64(0)
	require.NoError(t, database.WithContext(t.Context()).
		Model(&tradingstrategy.TradingStrategyConditionNode{}).Count(&remainingNodes).Error)
	assert.Zero(t, remainingNodes)
}

func TestTradingStrategyRepositoryListsByName(t *testing.T) {
	database := newTradingStrategyTestDatabase(t)
	repository := persistence.NewTradingStrategyRepository(database)

	_, saveError := repository.Save(t.Context(), aTradingStrategyRow("死亡交叉"))
	require.NoError(t, saveError)
	_, saveError = repository.Save(t.Context(), aTradingStrategyRow("黃金交叉"))
	require.NoError(t, saveError)

	listed, listError := repository.FindAllByOwner(t.Context(), tradingStrategyRowOwnerID)
	require.NoError(t, listError)

	require.Len(t, listed, 2)
	assert.Equal(t, "死亡交叉", listed[0].Name)
	assert.Equal(t, "黃金交叉", listed[1].Name)
	assert.Len(t, listed[0].SignalSources, 2)
	assert.Len(t, listed[0].ConditionNodes, 4)
}

func TestTradingStrategyRepositorySaysSoWhenStorageCannotAnswer(t *testing.T) {
	repository := persistence.NewTradingStrategyRepository(closedDatabase(t))

	// A closed connection must fail loudly rather than read as an empty list.
	_, saveError := repository.Save(t.Context(), aTradingStrategyRow("黃金交叉"))
	assert.Error(t, saveError)
	assert.NotErrorIs(t, saveError, tradingstrategy.ErrTradingStrategyNameConflict)

	_, findError := repository.FindOne(t.Context(), 1)
	assert.Error(t, findError)
	assert.NotErrorIs(t, findError, tradingstrategy.ErrTradingStrategyNotFound)

	_, listError := repository.FindAllByOwner(t.Context(), tradingStrategyRowOwnerID)
	assert.Error(t, listError)

	assert.Error(t, repository.Delete(t.Context(), 1))
}

func TestTradingStrategyRepositorySaveReportsAFailedRewriteAsItself(t *testing.T) {
	database := newTradingStrategyTestDatabase(t)
	repository := persistence.NewTradingStrategyRepository(database)

	saved, saveError := repository.Save(t.Context(), aTradingStrategyRow("黃金交叉"))
	require.NoError(t, saveError)

	// A second strategy, so the rename breaks the name index on the rewrite path.
	_, secondError := repository.Save(t.Context(), aTradingStrategyRow("死亡交叉"))
	require.NoError(t, secondError)

	rewritten := aTradingStrategyRow("死亡交叉")
	rewritten.ID = saved.ID

	_, rewriteError := repository.Save(t.Context(), rewritten)

	require.ErrorIs(t, rewriteError, tradingstrategy.ErrTradingStrategyNameConflict)
}

func TestTradingStrategyRepositoryReadsSummariesOfTheOwnersStrategiesOnly(t *testing.T) {
	testCases := []struct {
		name          string
		requestedIDs  func(ownID uint, strangersID uint) []uint
		expectedNames []string
	}{
		{
			name:          "the owner's strategy is named without its rules",
			requestedIDs:  func(ownID uint, strangersID uint) []uint { return []uint{ownID} },
			expectedNames: []string{"均線突破"},
		},
		{
			name:          "another person's strategy is absent",
			requestedIDs:  func(ownID uint, strangersID uint) []uint { return []uint{ownID, strangersID} },
			expectedNames: []string{"均線突破"},
		},
		{
			name:          "asking for nothing answers nothing",
			requestedIDs:  func(ownID uint, strangersID uint) []uint { return []uint{} },
			expectedNames: []string{},
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			database := newTradingStrategyTestDatabase(t)
			repository := persistence.NewTradingStrategyRepository(database)
			own := aTradingStrategyRow("均線突破")
			own.MarketDataKind = string(market.MarketDataKindContractKCandle)
			saved, saveError := repository.Save(t.Context(), own)
			require.NoError(t, saveError)
			stranger := aDeliveryOwner(t, database, "stranger@example.com")
			strangers := aTradingStrategyRow("別人的策略")
			strangers.OwnerID = stranger.ID
			savedStrangers, strangersError := repository.Save(t.Context(), strangers)
			require.NoError(t, strangersError)

			summaries, findError := repository.FindSummariesByOwnerAndIDs(t.Context(), tradingStrategyRowOwnerID,
				testCase.requestedIDs(saved.ID, savedStrangers.ID))

			require.NoError(t, findError)
			names := []string{}
			for _, summary := range summaries {
				names = append(names, summary.Name)
				assert.Equal(t, string(market.MarketDataKindContractKCandle), summary.MarketDataKind)
				assert.Equal(t, tradingStrategyRowOwnerID, summary.OwnerID)
				assert.Empty(t, summary.SignalSources)
				assert.Empty(t, summary.ConditionNodes)
			}
			assert.Equal(t, testCase.expectedNames, names)
		})
	}
}

func TestTradingStrategyRepositoryFindSummariesReportsAStorageFailure(t *testing.T) {
	repository := persistence.NewTradingStrategyRepository(closedDatabase(t))

	_, findError := repository.FindSummariesByOwnerAndIDs(t.Context(), tradingStrategyRowOwnerID, []uint{1})

	require.Error(t, findError)
}
