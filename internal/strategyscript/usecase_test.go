package strategyscript_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	"github.com/CodeMachine0121/go-trading/internal/contractmarketdata"
	"github.com/CodeMachine0121/go-trading/internal/strategybot"
	"github.com/CodeMachine0121/go-trading/internal/strategyscript"
	"github.com/CodeMachine0121/go-trading/internal/symbolscreening"
	"github.com/CodeMachine0121/go-trading/internal/testsupport"
	"github.com/CodeMachine0121/go-trading/internal/testsupport/autoordertest"
	"github.com/CodeMachine0121/go-trading/internal/tradingstrategy"
	"github.com/CodeMachine0121/go-trading/internal/tradingsymbol"
	"github.com/CodeMachine0121/go-trading/internal/user"
)

// strategyScriptOwnerID is the caller; every script saved or read here is theirs, so these tests
// are not about visibility.
const strategyScriptOwnerID = uint(1)

var errBotLookupUnreachable = errors.New("bot storage unreachable")

type strategyScriptApplicationUnderTest struct {
	strategyScriptApplication *strategyscript.StrategyScriptApplication
	// strategyScriptAccessUseCase is what every other feature resolves a script through.
	strategyScriptAccessUseCase       *strategyscript.StrategyScriptAccessUseCase
	strategyScriptRepository          *strategyscript.MockStrategyScriptRepository
	publishedStrategyScriptRepository *strategyscript.MockPublishedStrategyScriptRepository
	tradingStrategyRepository         *tradingstrategy.MockTradingStrategyRepository
	screeningProfileRepository        *symbolscreening.MockSymbolScreeningProfileRepository
	// botsUsingScript is what every bot lookup answers; empty unless a test says otherwise.
	botsUsingScript *[]strategybot.StrategyBot
	// botLookupError is what every bot lookup fails with; none unless a test says otherwise.
	botLookupError *error
}

// newStrategyScriptApplicationUnderTest wires the real domain service and model, mocking only
// storage.
func newStrategyScriptApplicationUnderTest(t *testing.T) strategyScriptApplicationUnderTest {
	controller := gomock.NewController(t)
	strategyScriptRepository := strategyscript.NewMockStrategyScriptRepository(controller)
	publishedStrategyScriptRepository := strategyscript.NewMockPublishedStrategyScriptRepository(controller)
	strategyBotRepository := strategybot.NewMockStrategyBotRepository(controller)
	tradingStrategyRepository := tradingstrategy.NewMockTradingStrategyRepository(controller)
	screeningProfileRepository := symbolscreening.NewMockSymbolScreeningProfileRepository(controller)
	botsUsingScript := &[]strategybot.StrategyBot{}
	botLookupError := new(error)
	strategyScriptAccessUseCase := strategyscript.NewStrategyScriptAccessUseCase(strategyScriptRepository, publishedStrategyScriptRepository)
	strategyBotRepository.EXPECT().FindAllByStrategyScript(gomock.Any(), gomock.Any()).
		DoAndReturn(func(context.Context, uint) ([]strategybot.StrategyBot, error) {
			return *botsUsingScript, *botLookupError
		}).AnyTimes()

	return strategyScriptApplicationUnderTest{
		strategyScriptApplication: strategyscript.NewStrategyScriptApplication(
			strategyscript.NewStrategyScriptService(strategyScriptRepository),
			strategybot.NewStrategyBotService(
				strategyBotRepository,
				strategybot.NewMockStrategyBotRunRecordRepository(controller),
				tradingsymbol.NewMockContractTradingSymbolRepository(controller),
				contractmarketdata.NewMockContractMaintenanceMarginTierRepository(controller),
				contractmarketdata.NewMockContractFundingRateSettlementRepository(controller), nil, autoordertest.NotInvolved(t), nil,
				testsupport.NeverReadsTime(t)),
			tradingstrategy.NewTradingStrategyService(tradingStrategyRepository),
			symbolscreening.NewSymbolScreeningProfileService(
				screeningProfileRepository, symbolscreening.NewMockSymbolScreeningRunRepository(controller), nil)),
		strategyScriptAccessUseCase:       strategyScriptAccessUseCase,
		strategyScriptRepository:          strategyScriptRepository,
		tradingStrategyRepository:         tradingStrategyRepository,
		screeningProfileRepository:        screeningProfileRepository,
		publishedStrategyScriptRepository: publishedStrategyScriptRepository,
		botsUsingScript:                   botsUsingScript,
		botLookupError:                    botLookupError,
	}
}

// expectStoredForRewrite stubs the two reads a rewrite makes of the script (the ownership check and
// the rewrite itself) and the bots using it.
func (fixture strategyScriptApplicationUnderTest) expectStoredForRewrite(
	strategyScript strategyscript.StrategyScript, botsUsingIt []strategybot.StrategyBot,
) {
	fixture.strategyScriptRepository.EXPECT().
		FindOne(gomock.Any(), strategyScript.ID).Return(strategyScript, nil).AnyTimes()
	*fixture.botsUsingScript = botsUsingIt
}

func aStrategyScriptWrite() strategyscript.StrategyScriptWriteDto {
	return strategyscript.StrategyScriptWriteDto{
		OwnerID:    strategyScriptOwnerID,
		Name:       "二十根均線",
		Script:     "func Calculate(candles []vo.KCandleVo) map[string][]float64 { return nil }",
		ResultType: "floatList",
	}
}

func aStoredStrategyScript(id uint, name string) strategyscript.StrategyScript {
	return strategyscript.StrategyScript{
		ID:         id,
		OwnerID:    strategyScriptOwnerID,
		Name:       name,
		Script:     aStrategyScriptWrite().Script,
		ResultType: "floatList",
		CreatedAt:  time.Date(2026, 9, 3, 8, 0, 0, 0, time.UTC),
		UpdatedAt:  time.Date(2026, 9, 3, 8, 0, 0, 0, time.UTC),
	}
}

// aMarketplaceCopy is one the caller adopted: theirs, marked as adopted.
func aMarketplaceCopy(id uint, name string) strategyscript.StrategyScript {
	copied := aStoredStrategyScript(id, name)
	copied.IsAdoptedFromMarketplace = true

	return copied
}

// aPublication is a marketplace strategy script owned by somebody other than the caller.
func aPublication(id uint, name string, ownerID uint) strategyscript.PublishedStrategyScript {
	strategyScript := aStoredStrategyScript(id, name)
	strategyScript.OwnerID = ownerID
	strategyScript.Owner = user.User{ID: ownerID, Email: "someone@example.com"}

	return strategyscript.PublishedStrategyScript{
		StrategyScriptID: id,
		PublishedAt:      time.Date(2026, 9, 10, 8, 0, 0, 0, time.UTC),
		StrategyScript:   strategyScript,
	}
}

func TestStrategyScriptApplicationCreateStrategyScript(t *testing.T) {
	t.Run("saves the strategy script and hands back what was stored", func(t *testing.T) {
		fixture := newStrategyScriptApplicationUnderTest(t)
		fixture.strategyScriptRepository.EXPECT().
			Save(gomock.Any(), gomock.Any()).
			DoAndReturn(func(_ context.Context, strategyScript strategyscript.StrategyScript) (strategyscript.StrategyScript, error) {
				// A strategy script that does not exist yet carries no identifier of its own.
				assert.Equal(t, uint(0), strategyScript.ID)
				assert.Equal(t, "二十根均線", strategyScript.Name)
				assert.Equal(t, "floatList", strategyScript.ResultType)

				return aStoredStrategyScript(7, strategyScript.Name), nil
			})

		strategyScriptDto, err := fixture.strategyScriptApplication.CreateStrategyScript(t.Context(), aStrategyScriptWrite())

		require.NoError(t, err)
		assert.Equal(t, uint(7), strategyScriptDto.ID)
		assert.Equal(t, "二十根均線", strategyScriptDto.Name)
	})

	t.Run("saves a name without the blanks around it", func(t *testing.T) {
		fixture := newStrategyScriptApplicationUnderTest(t)
		fixture.strategyScriptRepository.EXPECT().
			Save(gomock.Any(), gomock.Any()).
			DoAndReturn(func(_ context.Context, strategyScript strategyscript.StrategyScript) (strategyscript.StrategyScript, error) {
				assert.Equal(t, "二十根均線", strategyScript.Name)

				return aStoredStrategyScript(7, strategyScript.Name), nil
			})

		writeDto := aStrategyScriptWrite()
		writeDto.Name = "　二十根均線　"

		_, err := fixture.strategyScriptApplication.CreateStrategyScript(t.Context(), writeDto)

		require.NoError(t, err)
	})

	t.Run("a name differing only by its blanks reaches storage as the same name", func(t *testing.T) {
		// Names differing only by surrounding whitespace are stored as one name; the duplicate
		// conflict itself is asserted in the repository tests.
		fixture := newStrategyScriptApplicationUnderTest(t)
		storedNames := make([]string, 0, 2)
		fixture.strategyScriptRepository.EXPECT().
			Save(gomock.Any(), gomock.Any()).
			DoAndReturn(func(_ context.Context, strategyScript strategyscript.StrategyScript) (strategyscript.StrategyScript, error) {
				storedNames = append(storedNames, strategyScript.Name)

				return aStoredStrategyScript(uint(len(storedNames)), strategyScript.Name), nil
			}).Times(2)

		plainly := aStrategyScriptWrite()
		plainly.Name = "二十根均線"
		padded := aStrategyScriptWrite()
		padded.Name = "　二十根均線　"

		_, plainError := fixture.strategyScriptApplication.CreateStrategyScript(t.Context(), plainly)
		_, paddedError := fixture.strategyScriptApplication.CreateStrategyScript(t.Context(), padded)

		require.NoError(t, plainError)
		require.NoError(t, paddedError)
		assert.Equal(t, []string{"二十根均線", "二十根均線"}, storedNames)
	})

	t.Run("falls back on the same default the rest of the system uses", func(t *testing.T) {
		fixture := newStrategyScriptApplicationUnderTest(t)
		fixture.strategyScriptRepository.EXPECT().
			Save(gomock.Any(), gomock.Any()).
			DoAndReturn(func(_ context.Context, strategyScript strategyscript.StrategyScript) (strategyscript.StrategyScript, error) {
				assert.Equal(t, "float", strategyScript.ResultType)

				return aStoredStrategyScript(7, strategyScript.Name), nil
			})

		writeDto := aStrategyScriptWrite()
		writeDto.ResultType = ""

		_, err := fixture.strategyScriptApplication.CreateStrategyScript(t.Context(), writeDto)

		require.NoError(t, err)
	})

	t.Run("saves a script it cannot vouch for", func(t *testing.T) {
		fixture := newStrategyScriptApplicationUnderTest(t)
		fixture.strategyScriptRepository.EXPECT().
			Save(gomock.Any(), gomock.Any()).Return(aStoredStrategyScript(7, "二十根均線"), nil)

		writeDto := aStrategyScriptWrite()
		writeDto.Script = "這根本不是一段程式碼"

		_, err := fixture.strategyScriptApplication.CreateStrategyScript(t.Context(), writeDto)

		require.NoError(t, err)
	})

	t.Run("reports a name another strategy script already holds", func(t *testing.T) {
		fixture := newStrategyScriptApplicationUnderTest(t)
		fixture.strategyScriptRepository.EXPECT().
			Save(gomock.Any(), gomock.Any()).Return(strategyscript.StrategyScript{}, strategyscript.ErrStrategyScriptNameConflict)

		_, err := fixture.strategyScriptApplication.CreateStrategyScript(t.Context(), aStrategyScriptWrite())

		require.ErrorIs(t, err, strategyscript.ErrStrategyScriptNameConflict)
	})

	t.Run("reports a storage failure as it is", func(t *testing.T) {
		fixture := newStrategyScriptApplicationUnderTest(t)
		storageFailure := errors.New("connection refused")
		fixture.strategyScriptRepository.EXPECT().
			Save(gomock.Any(), gomock.Any()).Return(strategyscript.StrategyScript{}, storageFailure)

		_, err := fixture.strategyScriptApplication.CreateStrategyScript(t.Context(), aStrategyScriptWrite())

		require.ErrorIs(t, err, storageFailure)
	})
}

func TestStrategyScriptApplicationRefusesContentBeforeAnythingIsWritten(t *testing.T) {
	// The repository has no expectations, so any call to it fails the test.
	testCases := []struct {
		name            string
		breakIt         func(writeDto *strategyscript.StrategyScriptWriteDto)
		expectedMessage string
	}{
		{
			name:            "no name",
			breakIt:         func(writeDto *strategyscript.StrategyScriptWriteDto) { writeDto.Name = "" },
			expectedMessage: "必須給策略腳本取一個名稱",
		},
		{
			name:            "no script",
			breakIt:         func(writeDto *strategyscript.StrategyScriptWriteDto) { writeDto.Script = "" },
			expectedMessage: "策略腳本必須帶一段指標算式",
		},
		{
			name:            "a result type nobody offers",
			breakIt:         func(writeDto *strategyscript.StrategyScriptWriteDto) { writeDto.ResultType = "string" },
			expectedMessage: "指標值種類只能是 float、floatList、bool、boolList、signal 其中之一",
		},
	}

	for _, testCase := range testCases {
		t.Run("creating with "+testCase.name, func(t *testing.T) {
			fixture := newStrategyScriptApplicationUnderTest(t)
			writeDto := aStrategyScriptWrite()
			testCase.breakIt(&writeDto)

			_, err := fixture.strategyScriptApplication.CreateStrategyScript(t.Context(), writeDto)

			require.ErrorIs(t, err, strategyscript.ErrStrategyScriptValidation)
			assert.Contains(t, err.Error(), testCase.expectedMessage)
		})

		t.Run("rewriting with "+testCase.name, func(t *testing.T) {
			// The script exists but its new content is invalid; Update is unstubbed, so any write
			// fails the test.
			fixture := newStrategyScriptApplicationUnderTest(t)
			fixture.expectStoredForRewrite(aStoredStrategyScript(7, "二十根均線"), nil)
			writeDto := aStrategyScriptWrite()
			writeDto.ID = 7
			testCase.breakIt(&writeDto)

			_, err := fixture.strategyScriptApplication.UpdateStrategyScript(t.Context(), writeDto)

			require.ErrorIs(t, err, strategyscript.ErrStrategyScriptValidation)
			assert.Contains(t, err.Error(), testCase.expectedMessage)
		})
	}
}

func TestStrategyScriptApplicationGetStrategyScript(t *testing.T) {
	t.Run("hands back the strategy script carrying that identifier", func(t *testing.T) {
		fixture := newStrategyScriptApplicationUnderTest(t)
		fixture.strategyScriptRepository.EXPECT().
			FindOne(gomock.Any(), uint(7)).Return(aStoredStrategyScript(7, "二十根均線"), nil)

		strategyScriptDto, err := fixture.strategyScriptAccessUseCase.GetStrategyScript(t.Context(), strategyScriptOwnerID, 7)

		require.NoError(t, err)
		assert.Equal(t, uint(7), strategyScriptDto.ID)
		assert.Equal(t, "二十根均線", strategyScriptDto.Name)
		assert.Equal(t, aStrategyScriptWrite().Script, strategyScriptDto.Script)
		assert.Equal(t, "floatList", strategyScriptDto.ResultType)
		assert.False(t, strategyScriptDto.CreatedAt.IsZero())
		assert.False(t, strategyScriptDto.UpdatedAt.IsZero())
	})

	t.Run("reports a strategy script that is not there", func(t *testing.T) {
		fixture := newStrategyScriptApplicationUnderTest(t)
		fixture.strategyScriptRepository.EXPECT().
			FindOne(gomock.Any(), uint(7)).Return(strategyscript.StrategyScript{}, strategyscript.ErrStrategyScriptNotFound)

		_, err := fixture.strategyScriptAccessUseCase.GetStrategyScript(t.Context(), strategyScriptOwnerID, 7)

		require.ErrorIs(t, err, strategyscript.ErrStrategyScriptNotFound)
	})
}

func TestStrategyScriptApplicationListAvailableStrategyScripts(t *testing.T) {
	t.Run("hands back the caller's own strategy scripts in the order it was given them", func(t *testing.T) {
		fixture := newStrategyScriptApplicationUnderTest(t)
		fixture.strategyScriptRepository.EXPECT().
			FindAllOwnedBy(gomock.Any(), strategyScriptOwnerID).Return([]strategyscript.StrategyScript{
			aStoredStrategyScript(1, "二十根均線"),
			aStoredStrategyScript(2, "六十根均線"),
		}, nil)

		availableStrategyScriptsDto, err := fixture.strategyScriptApplication.ListAvailableStrategyScripts(
			t.Context(), strategyScriptOwnerID)

		require.NoError(t, err)
		require.Len(t, availableStrategyScriptsDto.Mine, 2)
		assert.Equal(t, "二十根均線", availableStrategyScriptsDto.Mine[0].Name)
		assert.Equal(t, "六十根均線", availableStrategyScriptsDto.Mine[1].Name)

		// Each carries its full content, not just its name, so the reader needs no follow-up
		// lookups.
		for _, strategyScriptDto := range availableStrategyScriptsDto.Mine {
			assert.NotZero(t, strategyScriptDto.ID)
			assert.NotEmpty(t, strategyScriptDto.Name)
			assert.Equal(t, aStrategyScriptWrite().Script, strategyScriptDto.Script)
			assert.Equal(t, "floatList", strategyScriptDto.ResultType)
			assert.False(t, strategyScriptDto.CreatedAt.IsZero())
			assert.False(t, strategyScriptDto.UpdatedAt.IsZero())
		}
	})

	t.Run("hands back marketplace copies apart from the caller's own work, and without their scripts", func(t *testing.T) {
		fixture := newStrategyScriptApplicationUnderTest(t)
		copied := aStoredStrategyScript(2, "別人的")
		copied.IsAdoptedFromMarketplace = true
		fixture.strategyScriptRepository.EXPECT().
			FindAllOwnedBy(gomock.Any(), strategyScriptOwnerID).
			Return([]strategyscript.StrategyScript{aStoredStrategyScript(1, "我的"), copied}, nil)

		availableStrategyScriptsDto, err := fixture.strategyScriptApplication.ListAvailableStrategyScripts(
			t.Context(), strategyScriptOwnerID)

		require.NoError(t, err)
		require.Len(t, availableStrategyScriptsDto.Mine, 1)
		require.Len(t, availableStrategyScriptsDto.Adopted, 1)
		assert.Equal(t, "我的", availableStrategyScriptsDto.Mine[0].Name)
		assert.False(t, availableStrategyScriptsDto.Mine[0].IsAdoptedFromMarketplace)
		assert.Equal(t, uint(2), availableStrategyScriptsDto.Adopted[0].ID)
		assert.Equal(t, "別人的", availableStrategyScriptsDto.Adopted[0].Name)
		assert.True(t, availableStrategyScriptsDto.Adopted[0].IsAdoptedFromMarketplace)
		assert.Empty(t, availableStrategyScriptsDto.Adopted[0].Script)
	})

	t.Run("holding none is an answer, not a failure", func(t *testing.T) {
		fixture := newStrategyScriptApplicationUnderTest(t)
		fixture.strategyScriptRepository.EXPECT().
			FindAllOwnedBy(gomock.Any(), strategyScriptOwnerID).Return([]strategyscript.StrategyScript{}, nil)

		availableStrategyScriptsDto, err := fixture.strategyScriptApplication.ListAvailableStrategyScripts(
			t.Context(), strategyScriptOwnerID)

		require.NoError(t, err)
		assert.NotNil(t, availableStrategyScriptsDto.Mine)
		assert.NotNil(t, availableStrategyScriptsDto.Adopted)
		assert.Empty(t, availableStrategyScriptsDto.Mine)
		assert.Empty(t, availableStrategyScriptsDto.Adopted)
	})

	t.Run("reports a storage failure", func(t *testing.T) {
		fixture := newStrategyScriptApplicationUnderTest(t)
		storageFailure := errors.New("connection refused")
		fixture.strategyScriptRepository.EXPECT().
			FindAllOwnedBy(gomock.Any(), strategyScriptOwnerID).Return(nil, storageFailure)

		_, err := fixture.strategyScriptApplication.ListAvailableStrategyScripts(t.Context(), strategyScriptOwnerID)

		require.ErrorIs(t, err, storageFailure)
	})
}

func TestStrategyScriptApplicationUpdateStrategyScript(t *testing.T) {
	t.Run("rewrites the strategy script the write names", func(t *testing.T) {
		fixture := newStrategyScriptApplicationUnderTest(t)
		fixture.expectStoredForRewrite(aStoredStrategyScript(7, "二十根均線"), nil)
		fixture.strategyScriptRepository.EXPECT().
			Update(gomock.Any(), gomock.Any()).
			DoAndReturn(func(_ context.Context, strategyScript strategyscript.StrategyScript) (strategyscript.StrategyScript, error) {
				assert.Equal(t, uint(7), strategyScript.ID)
				assert.Equal(t, "六十根均線", strategyScript.Name)
				assert.Equal(t, "boolList", strategyScript.ResultType)

				return aStoredStrategyScript(7, strategyScript.Name), nil
			})

		writeDto := aStrategyScriptWrite()
		writeDto.ID = 7
		writeDto.Name = "六十根均線"
		writeDto.ResultType = "boolList"

		strategyScriptDto, err := fixture.strategyScriptApplication.UpdateStrategyScript(t.Context(), writeDto)

		require.NoError(t, err)
		assert.Equal(t, uint(7), strategyScriptDto.ID)
		assert.Equal(t, "六十根均線", strategyScriptDto.Name)
	})

	t.Run("reports a strategy script that is not there", func(t *testing.T) {
		fixture := newStrategyScriptApplicationUnderTest(t)
		fixture.strategyScriptRepository.EXPECT().
			FindOne(gomock.Any(), uint(7)).Return(strategyscript.StrategyScript{}, strategyscript.ErrStrategyScriptNotFound)

		writeDto := aStrategyScriptWrite()
		writeDto.ID = 7

		_, err := fixture.strategyScriptApplication.UpdateStrategyScript(t.Context(), writeDto)

		require.ErrorIs(t, err, strategyscript.ErrStrategyScriptNotFound)
	})

	t.Run("a strategy script that is not there is reported as such, not as bad content", func(t *testing.T) {
		// Both are wrong; the missing identifier is reported, since fixing the name would still
		// leave nothing to rewrite.
		fixture := newStrategyScriptApplicationUnderTest(t)
		fixture.strategyScriptRepository.EXPECT().
			FindOne(gomock.Any(), uint(999999)).Return(strategyscript.StrategyScript{}, strategyscript.ErrStrategyScriptNotFound)

		writeDto := aStrategyScriptWrite()
		writeDto.ID = 999999
		writeDto.Name = ""

		_, err := fixture.strategyScriptApplication.UpdateStrategyScript(t.Context(), writeDto)

		require.ErrorIs(t, err, strategyscript.ErrStrategyScriptNotFound)
		assert.NotErrorIs(t, err, strategyscript.ErrStrategyScriptValidation)
	})

	t.Run("reports a name another strategy script already holds", func(t *testing.T) {
		fixture := newStrategyScriptApplicationUnderTest(t)
		fixture.expectStoredForRewrite(aStoredStrategyScript(7, "二十根均線"), nil)
		fixture.strategyScriptRepository.EXPECT().
			Update(gomock.Any(), gomock.Any()).Return(strategyscript.StrategyScript{}, strategyscript.ErrStrategyScriptNameConflict)

		writeDto := aStrategyScriptWrite()
		writeDto.ID = 7

		_, err := fixture.strategyScriptApplication.UpdateStrategyScript(t.Context(), writeDto)

		require.ErrorIs(t, err, strategyscript.ErrStrategyScriptNameConflict)
	})

	t.Run("refuses a rewrite that names no strategy script without writing anything", func(t *testing.T) {
		// A missing identifier is refused; the repository is unstubbed, so any write fails the
		// test.
		fixture := newStrategyScriptApplicationUnderTest(t)
		writeDto := aStrategyScriptWrite()
		writeDto.ID = 0

		_, err := fixture.strategyScriptApplication.UpdateStrategyScript(t.Context(), writeDto)

		require.ErrorIs(t, err, strategyscript.ErrStrategyScriptNotFound)
	})
}

func TestStrategyScriptApplicationDeleteStrategyScript(t *testing.T) {
	t.Run("removes the strategy script", func(t *testing.T) {
		fixture := newStrategyScriptApplicationUnderTest(t)
		fixture.strategyScriptRepository.EXPECT().
			FindOne(gomock.Any(), uint(7)).Return(aStoredStrategyScript(7, "二十根均線"), nil)
		fixture.strategyScriptRepository.EXPECT().Delete(gomock.Any(), uint(7)).Return(nil)

		require.NoError(t, fixture.strategyScriptApplication.DeleteStrategyScript(t.Context(), strategyScriptOwnerID, 7))
	})

	t.Run("reports a strategy script that is not there", func(t *testing.T) {
		fixture := newStrategyScriptApplicationUnderTest(t)
		fixture.strategyScriptRepository.EXPECT().
			FindOne(gomock.Any(), uint(7)).Return(strategyscript.StrategyScript{}, strategyscript.ErrStrategyScriptNotFound)

		err := fixture.strategyScriptApplication.DeleteStrategyScript(t.Context(), strategyScriptOwnerID, 7)

		require.ErrorIs(t, err, strategyscript.ErrStrategyScriptNotFound)
	})
}

// A rewrite naming no strategy script is refused with the same sentence the store gives.
func TestStrategyScriptApplicationUpdateWithNoIdentifierSpeaksTheLanguageEveryOtherRefusalSpeaks(t *testing.T) {
	// Nothing is stubbed on the repository: nothing may reach storage.
	fixture := newStrategyScriptApplicationUnderTest(t)
	writeDto := aStrategyScriptWrite()
	writeDto.ID = 0

	_, err := fixture.strategyScriptApplication.UpdateStrategyScript(t.Context(), writeDto)

	require.ErrorIs(t, err, strategyscript.ErrStrategyScriptNotFound)
	assert.Equal(t, "strategy script not found: 找不到識別碼為 0 的策略腳本", err.Error())
	assert.NotEqual(t, strategyscript.ErrStrategyScriptNotFound.Error(), err.Error())
}

func aBotUsingTheScript(ownerID uint, name string, runState strategybot.StrategyBotRunStateVo) strategybot.StrategyBot {
	return strategybot.StrategyBot{OwnerID: ownerID, Name: name, RunState: string(runState)}
}

func TestStrategyScriptApplicationUpdateStrategyScriptWhileBotsUseIt(t *testing.T) {
	testCases := []struct {
		name               string
		botsUsingIt        []strategybot.StrategyBot
		expectedRefusal    string
		unexpectedBotNames []string
	}{
		{
			name:            "a running bot of the owner refuses the rewrite and is named",
			botsUsingIt:     []strategybot.StrategyBot{aBotUsingTheScript(strategyScriptOwnerID, "早盤突破", strategybot.StrategyBotRunning)},
			expectedRefusal: "這幾台機器人正在用它跑：早盤突破，請先停止它們",
		},
		{
			name: "one running bot is enough, and only the running one is named",
			botsUsingIt: []strategybot.StrategyBot{
				aBotUsingTheScript(strategyScriptOwnerID, "早盤突破", strategybot.StrategyBotRunning),
				aBotUsingTheScript(strategyScriptOwnerID, "尾盤回補", strategybot.StrategyBotStopped),
			},
			expectedRefusal:    "這幾台機器人正在用它跑：早盤突破，請先停止它們",
			unexpectedBotNames: []string{"尾盤回補"},
		},
		{
			name:        "a stopped bot does not stand in the way",
			botsUsingIt: []strategybot.StrategyBot{aBotUsingTheScript(strategyScriptOwnerID, "尾盤回補", strategybot.StrategyBotStopped)},
		},
		{
			name:        "someone else's running bot on a published script does not stand in the way",
			botsUsingIt: []strategybot.StrategyBot{aBotUsingTheScript(strategyScriptOwnerID+1, "別人的機器人", strategybot.StrategyBotRunning)},
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := newStrategyScriptApplicationUnderTest(t)
			fixture.expectStoredForRewrite(aStoredStrategyScript(7, "二十根均線"), testCase.botsUsingIt)
			if testCase.expectedRefusal == "" {
				fixture.strategyScriptRepository.EXPECT().Update(gomock.Any(), gomock.Any()).
					Return(aStoredStrategyScript(7, "六十根均線"), nil)
			}

			writeDto := aStrategyScriptWrite()
			writeDto.ID = 7
			writeDto.Name = "六十根均線"

			strategyScriptDto, err := fixture.strategyScriptApplication.UpdateStrategyScript(t.Context(), writeDto)

			if testCase.expectedRefusal == "" {
				require.NoError(t, err)
				assert.Equal(t, "六十根均線", strategyScriptDto.Name)
				return
			}

			require.ErrorIs(t, err, strategyscript.ErrStrategyScriptBotRunning)
			assert.Contains(t, err.Error(), testCase.expectedRefusal)
			for _, unexpectedBotName := range testCase.unexpectedBotNames {
				assert.NotContains(t, err.Error(), unexpectedBotName)
			}
		})
	}
}

func TestStrategyScriptApplicationUpdateChecksOwnershipThenRunningBotsThenContent(t *testing.T) {
	t.Run("a running bot is reported before bad content", func(t *testing.T) {
		fixture := newStrategyScriptApplicationUnderTest(t)
		fixture.expectStoredForRewrite(aStoredStrategyScript(7, "二十根均線"), []strategybot.StrategyBot{
			aBotUsingTheScript(strategyScriptOwnerID, "早盤突破", strategybot.StrategyBotRunning),
		})
		writeDto := aStrategyScriptWrite()
		writeDto.ID = 7
		writeDto.Name = ""

		_, err := fixture.strategyScriptApplication.UpdateStrategyScript(t.Context(), writeDto)

		require.ErrorIs(t, err, strategyscript.ErrStrategyScriptBotRunning)
		assert.NotErrorIs(t, err, strategyscript.ErrStrategyScriptValidation)
	})

	t.Run("someone else's script reads as missing even while the caller's bot runs on it", func(t *testing.T) {
		fixture := newStrategyScriptApplicationUnderTest(t)
		someoneElses := aStoredStrategyScript(7, "二十根均線")
		someoneElses.OwnerID = strategyScriptOwnerID + 1
		fixture.expectStoredForRewrite(someoneElses, []strategybot.StrategyBot{
			aBotUsingTheScript(strategyScriptOwnerID, "早盤突破", strategybot.StrategyBotRunning),
		})
		writeDto := aStrategyScriptWrite()
		writeDto.ID = 7

		_, err := fixture.strategyScriptApplication.UpdateStrategyScript(t.Context(), writeDto)

		require.ErrorIs(t, err, strategyscript.ErrStrategyScriptNotFound)
		assert.Contains(t, err.Error(), "找不到識別碼為 7 的策略腳本")
	})
}

func TestStrategyScriptApplicationKeepsAMarketplaceCopyAsItWasAdopted(t *testing.T) {
	t.Run("reading it shows no algorithm and says it was adopted", func(t *testing.T) {
		fixture := newStrategyScriptApplicationUnderTest(t)
		fixture.strategyScriptRepository.EXPECT().FindOne(gomock.Any(), uint(8)).Return(aMarketplaceCopy(8, "動能"), nil)

		strategyScriptDto, err := fixture.strategyScriptAccessUseCase.GetStrategyScript(t.Context(), strategyScriptOwnerID, 8)

		require.NoError(t, err)
		assert.Equal(t, "動能", strategyScriptDto.Name)
		assert.True(t, strategyScriptDto.IsAdoptedFromMarketplace)
		assert.Empty(t, strategyScriptDto.Script)
	})

	t.Run("rewriting it is refused and nothing is written", func(t *testing.T) {
		// Update is unstubbed.
		fixture := newStrategyScriptApplicationUnderTest(t)
		fixture.expectStoredForRewrite(aMarketplaceCopy(8, "動能"), nil)
		writeDto := aStrategyScriptWrite()
		writeDto.ID = 8

		_, err := fixture.strategyScriptApplication.UpdateStrategyScript(t.Context(), writeDto)

		require.ErrorIs(t, err, strategyscript.ErrStrategyScriptFromMarketplace)
		assert.Contains(t, err.Error(), "從市集加入的策略腳本不能改寫")
	})

	t.Run("deleting it works like deleting any of one's scripts", func(t *testing.T) {
		fixture := newStrategyScriptApplicationUnderTest(t)
		fixture.strategyScriptRepository.EXPECT().FindOne(gomock.Any(), uint(8)).Return(aMarketplaceCopy(8, "動能"), nil)
		fixture.strategyScriptRepository.EXPECT().Delete(gomock.Any(), uint(8)).Return(nil)

		require.NoError(t, fixture.strategyScriptApplication.DeleteStrategyScript(t.Context(), strategyScriptOwnerID, 8))
	})
}

func TestStrategyScriptApplicationReportsBotsThatCannotBeRead(t *testing.T) {
	testCases := []struct {
		name string
		act  func(fixture strategyScriptApplicationUnderTest) error
	}{
		{
			name: "while rewriting",
			act: func(fixture strategyScriptApplicationUnderTest) error {
				writeDto := aStrategyScriptWrite()
				writeDto.ID = 7
				_, updateError := fixture.strategyScriptApplication.UpdateStrategyScript(t.Context(), writeDto)

				return updateError
			},
		},
		{
			name: "while inspecting a rewrite",
			act: func(fixture strategyScriptApplicationUnderTest) error {
				writeDto := aStrategyScriptWrite()
				writeDto.ID = 7
				_, inspectError := fixture.strategyScriptApplication.InspectStrategyScriptRewrite(t.Context(), writeDto)

				return inspectError
			},
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := newStrategyScriptApplicationUnderTest(t)
			fixture.strategyScriptRepository.EXPECT().FindOne(gomock.Any(), uint(7)).
				Return(aStoredStrategyScript(7, "二十根均線"), nil).AnyTimes()
			*fixture.botLookupError = errBotLookupUnreachable

			assert.ErrorIs(t, testCase.act(fixture), errBotLookupUnreachable)
		})
	}
}

func TestStrategyScriptApplicationInspectRewriteCountsEveryBotUsingTheScript(t *testing.T) {
	// Update is unstubbed: an inspection never writes, and a running bot is counted rather than refused.
	fixture := newStrategyScriptApplicationUnderTest(t)
	fixture.expectStoredForRewrite(aStoredStrategyScript(7, "二十根均線"), []strategybot.StrategyBot{
		aBotUsingTheScript(strategyScriptOwnerID, "早盤突破", strategybot.StrategyBotRunning),
		aBotUsingTheScript(strategyScriptOwnerID+1, "別人的機器人", strategybot.StrategyBotStopped),
	})
	writeDto := aStrategyScriptWrite()
	writeDto.ID = 7

	target, inspectError := fixture.strategyScriptApplication.InspectStrategyScriptRewrite(t.Context(), writeDto)

	require.NoError(t, inspectError)
	assert.Equal(t, uint(7), target.ID)
	assert.Equal(t, "二十根均線", target.Name)
	assert.Equal(t, time.Date(2026, 9, 3, 8, 0, 0, 0, time.UTC), target.UpdatedAt)
	assert.Equal(t, 2, target.BotReferenceCount)
}

// strategyScriptStrangerID is somebody who owns none of the strategy scripts in this file.
const strategyScriptStrangerID = uint(2)

func aStrangersStrategyScript(id uint) strategyscript.StrategyScript {
	strategyScript := aStoredStrategyScript(id, "別人的")
	strategyScript.OwnerID = strategyScriptStrangerID

	return strategyScript
}

func TestStrategyScriptApplicationRefusesEverySortOfSomebodyElsesStrategyScriptTheSameWay(t *testing.T) {
	// All five refusals must read the same, or comparing them would reveal which identifiers exist.
	fixture := newStrategyScriptApplicationUnderTest(t)
	fixture.strategyScriptRepository.EXPECT().
		FindOne(gomock.Any(), uint(7)).Return(aStrangersStrategyScript(7), nil).Times(3)
	fixture.strategyScriptRepository.EXPECT().
		FindOne(gomock.Any(), uint(8)).Return(strategyscript.StrategyScript{}, strategyscript.StrategyScriptNotFound(8))
	fixture.publishedStrategyScriptRepository.EXPECT().
		FindOne(gomock.Any(), uint(7)).Return(strategyscript.PublishedStrategyScript{}, strategyscript.ErrStrategyScriptNotPublished)

	_, readError := fixture.strategyScriptAccessUseCase.GetStrategyScript(t.Context(), strategyScriptOwnerID, 7)
	deleteError := fixture.strategyScriptApplication.DeleteStrategyScript(t.Context(), strategyScriptOwnerID, 7)
	_, resolveError := fixture.strategyScriptAccessUseCase.ResolveRunnableStrategyScript(t.Context(), strategyScriptOwnerID, 7)
	_, missingError := fixture.strategyScriptAccessUseCase.GetStrategyScript(t.Context(), strategyScriptOwnerID, 8)

	require.ErrorIs(t, readError, strategyscript.ErrStrategyScriptNotFound)
	require.ErrorIs(t, deleteError, strategyscript.ErrStrategyScriptNotFound)
	require.ErrorIs(t, resolveError, strategyscript.ErrStrategyScriptNotFound)
	require.ErrorIs(t, missingError, strategyscript.ErrStrategyScriptNotFound)
	assert.Equal(t, readError.Error(), deleteError.Error())
	assert.Equal(t, readError.Error(), resolveError.Error())
}

func TestStrategyScriptApplicationLeavesSomebodyElsesStrategyScriptExactlyAsItWas(t *testing.T) {
	// Nothing is stubbed on the writing side: the refusal must come before storage and before the
	// content is judged, or it reveals the target exists.
	fixture := newStrategyScriptApplicationUnderTest(t)
	fixture.strategyScriptRepository.EXPECT().FindOne(gomock.Any(), uint(7)).Return(aStrangersStrategyScript(7), nil)

	writeDto := aStrategyScriptWrite()
	writeDto.ID = 7
	writeDto.Name = ""

	_, err := fixture.strategyScriptApplication.UpdateStrategyScript(t.Context(), writeDto)

	require.ErrorIs(t, err, strategyscript.ErrStrategyScriptNotFound)
	assert.NotContains(t, err.Error(), "必須給策略腳本取一個名稱",
		"telling them what is wrong with what they sent tells them the strategy script is there")
}

func TestStrategyScriptApplicationResolvesAPublishedStrategyScriptForAnybody(t *testing.T) {
	// Not having adopted it makes no difference: a marketplace script can be tried before it is
	// taken.
	fixture := newStrategyScriptApplicationUnderTest(t)
	fixture.strategyScriptRepository.EXPECT().FindOne(gomock.Any(), uint(7)).Return(aStrangersStrategyScript(7), nil)
	fixture.publishedStrategyScriptRepository.EXPECT().
		FindOne(gomock.Any(), uint(7)).Return(strategyscript.PublishedStrategyScript{StrategyScriptID: 7}, nil)

	runnableStrategyScriptDto, err := fixture.strategyScriptAccessUseCase.ResolveRunnableStrategyScript(
		t.Context(), strategyScriptOwnerID, 7)

	require.NoError(t, err)
	assert.Equal(t, aStrategyScriptWrite().Script, runnableStrategyScriptDto.Script)
	assert.Equal(t, "floatList", runnableStrategyScriptDto.ResultType)
}

func TestStrategyScriptApplicationWillNotResolveAnUnpublishedStrangersStrategyScript(t *testing.T) {
	fixture := newStrategyScriptApplicationUnderTest(t)
	fixture.strategyScriptRepository.EXPECT().FindOne(gomock.Any(), uint(7)).Return(aStrangersStrategyScript(7), nil)
	fixture.publishedStrategyScriptRepository.EXPECT().
		FindOne(gomock.Any(), uint(7)).Return(strategyscript.PublishedStrategyScript{}, strategyscript.ErrStrategyScriptNotPublished)

	_, err := fixture.strategyScriptAccessUseCase.ResolveRunnableStrategyScript(t.Context(), strategyScriptOwnerID, 7)

	require.ErrorIs(t, err, strategyscript.ErrStrategyScriptNotFound)
}

func TestStrategyScriptApplicationNeverSavesAStrategyScriptBelongingToNobody(t *testing.T) {
	// Nothing is stubbed on the repository: nothing may reach storage.
	fixture := newStrategyScriptApplicationUnderTest(t)
	writeDto := aStrategyScriptWrite()
	writeDto.OwnerID = 0

	_, err := fixture.strategyScriptApplication.CreateStrategyScript(t.Context(), writeDto)

	require.ErrorIs(t, err, strategyscript.ErrStrategyScriptValidation)
	assert.Contains(t, err.Error(), "必須屬於一位使用者")
}

func TestStrategyScriptApplicationDescription(t *testing.T) {
	t.Run("keeps what the owner wrote, without the blanks around it", func(t *testing.T) {
		fixture := newStrategyScriptApplicationUnderTest(t)
		writeDto := aStrategyScriptWrite()
		writeDto.Description = "　抓短線轉折　"

		assertStoredDescription(t, fixture, writeDto, "抓短線轉折")
	})

	t.Run("a description of only blanks is no description at all", func(t *testing.T) {
		fixture := newStrategyScriptApplicationUnderTest(t)
		writeDto := aStrategyScriptWrite()
		writeDto.Description = "   "

		assertStoredDescription(t, fixture, writeDto, "")
	})

	t.Run("no description at all is not a failure", func(t *testing.T) {
		fixture := newStrategyScriptApplicationUnderTest(t)

		assertStoredDescription(t, fixture, aStrategyScriptWrite(), "")
	})

	t.Run("a description at the limit is kept", func(t *testing.T) {
		fixture := newStrategyScriptApplicationUnderTest(t)
		writeDto := aStrategyScriptWrite()
		writeDto.Description = descriptionOfLength(512)

		assertStoredDescription(t, fixture, writeDto, writeDto.Description)
	})

	t.Run("a description past the limit is refused", func(t *testing.T) {
		// Nothing is stubbed on the repository: nothing may reach storage.
		fixture := newStrategyScriptApplicationUnderTest(t)
		writeDto := aStrategyScriptWrite()
		writeDto.Description = descriptionOfLength(513)

		_, err := fixture.strategyScriptApplication.CreateStrategyScript(t.Context(), writeDto)

		require.ErrorIs(t, err, strategyscript.ErrStrategyScriptValidation)
		assert.Contains(t, err.Error(), "512")
	})

	t.Run("a rewrite past the limit leaves the strategy script alone", func(t *testing.T) {
		fixture := newStrategyScriptApplicationUnderTest(t)
		fixture.strategyScriptRepository.EXPECT().
			FindOne(gomock.Any(), uint(7)).Return(aStoredStrategyScript(7, "二十根均線"), nil).AnyTimes()

		writeDto := aStrategyScriptWrite()
		writeDto.ID = 7
		writeDto.Description = descriptionOfLength(513)

		_, err := fixture.strategyScriptApplication.UpdateStrategyScript(t.Context(), writeDto)

		require.ErrorIs(t, err, strategyscript.ErrStrategyScriptValidation)
	})
}

func descriptionOfLength(characterCount int) string {
	description := make([]rune, characterCount)
	for position := range description {
		description[position] = '轉'
	}

	return string(description)
}

// assertStoredDescription checks the stored description rather than the returned one, because
// trimming happens on the way in.
func assertStoredDescription(
	t *testing.T, fixture strategyScriptApplicationUnderTest, writeDto strategyscript.StrategyScriptWriteDto, expected string,
) {
	t.Helper()

	storedDescription := "<nothing was stored>"
	fixture.strategyScriptRepository.EXPECT().Save(gomock.Any(), gomock.Any()).
		DoAndReturn(func(_ any, strategyScript strategyscript.StrategyScript) (strategyscript.StrategyScript, error) {
			storedDescription = strategyScript.Description

			return strategyScript, nil
		})

	_, err := fixture.strategyScriptApplication.CreateStrategyScript(t.Context(), writeDto)

	require.NoError(t, err)
	assert.Equal(t, expected, storedDescription)
}

func TestStrategyScriptApplicationReportsAFailureToAskWhetherSomethingIsPublished(t *testing.T) {
	// A store outage must not be read as "not published", or it would look like a genuine refusal.
	fixture := newStrategyScriptApplicationUnderTest(t)
	storageFailure := errors.New("connection refused")
	fixture.strategyScriptRepository.EXPECT().FindOne(gomock.Any(), uint(7)).Return(aStrangersStrategyScript(7), nil)
	fixture.publishedStrategyScriptRepository.EXPECT().
		FindOne(gomock.Any(), uint(7)).Return(strategyscript.PublishedStrategyScript{}, storageFailure)

	_, err := fixture.strategyScriptAccessUseCase.ResolveRunnableStrategyScript(t.Context(), strategyScriptOwnerID, 7)

	require.ErrorIs(t, err, storageFailure)
	require.NotErrorIs(t, err, strategyscript.ErrStrategyScriptNotFound)
}

func TestResolvingAStrategyScriptToRunItWritesNothingBack(t *testing.T) {
	// Running somebody else's script with your own numbers must not write to either store; nothing
	// is stubbed on the writing side.
	fixture := newStrategyScriptApplicationUnderTest(t)
	strangersStrategyScript := aStrangersStrategyScript(7)
	strangersStrategyScript.Parameters = []strategyscript.StrategyScriptParameter{
		{Name: "期數", Kind: "lookbackCount", DefaultValue: 20},
	}
	fixture.strategyScriptRepository.EXPECT().FindOne(gomock.Any(), uint(7)).Return(strangersStrategyScript, nil)
	fixture.publishedStrategyScriptRepository.EXPECT().
		FindOne(gomock.Any(), uint(7)).Return(strategyscript.PublishedStrategyScript{StrategyScriptID: 7}, nil)

	runnableStrategyScriptDto, err := fixture.strategyScriptAccessUseCase.ResolveRunnableStrategyScript(
		t.Context(), strategyScriptOwnerID, 7)

	require.NoError(t, err)
	require.Len(t, runnableStrategyScriptDto.Parameters, 1)
	assert.InDelta(t, 20.0, runnableStrategyScriptDto.Parameters[0].DefaultValue, 0,
		"解析交出來的是策略腳本記著的預設值，這一次帶什麼是執行那一端的事")
}

func TestStrategyScriptApplicationDoesNotAskTheMarketplaceAboutTheCallersOwnStrategyScript(t *testing.T) {
	// 自己的策略腳本先短路、不問市集；常駐機器人每輪都解析每個來源，白問會一直累積。
	fixture := newStrategyScriptApplicationUnderTest(t)
	fixture.strategyScriptRepository.EXPECT().
		FindOne(gomock.Any(), uint(7)).Return(aStoredStrategyScript(7, "我的"), nil)
	fixture.publishedStrategyScriptRepository.EXPECT().
		FindOne(gomock.Any(), gomock.Any()).Times(0)

	_, runError := fixture.strategyScriptAccessUseCase.ResolveRunnableStrategyScript(
		t.Context(), strategyScriptOwnerID, 7)

	require.NoError(t, runError)
}

func TestStrategyScriptApplicationStillAsksTheMarketplaceAboutSomebodyElsesStrategyScript(t *testing.T) {
	// 別人的那一支就非問不可：第二道關卡沒開，第三道才是答案。
	fixture := newStrategyScriptApplicationUnderTest(t)
	fixture.strategyScriptRepository.EXPECT().
		FindOne(gomock.Any(), uint(7)).Return(aStrangersStrategyScript(7), nil)
	fixture.publishedStrategyScriptRepository.EXPECT().
		FindOne(gomock.Any(), uint(7)).
		Return(strategyscript.PublishedStrategyScript{StrategyScriptID: 7}, nil)

	_, runError := fixture.strategyScriptAccessUseCase.ResolveRunnableStrategyScript(
		t.Context(), strategyScriptOwnerID, 7)

	require.NoError(t, runError)
}

// aStoredContractStrategyScript is a strategy script that eats perpetual contract bars.
func aStoredContractStrategyScript(id uint, name string) strategyscript.StrategyScript {
	strategyScript := aStoredStrategyScript(id, name)
	strategyScript.MarketDataKind = "contractKCandle"

	return strategyScript
}

func TestStrategyScriptApplicationCreateSettlesTheKindOfMarketTheScriptEats(t *testing.T) {
	testCases := []struct {
		name         string
		declared     string
		expectedKind string
	}{
		{name: "a script declared to eat contract bars eats contract bars", declared: "contractKCandle", expectedKind: "contractKCandle"},
		{name: "a script that declares nothing eats spot K candles", declared: "", expectedKind: "kCandle"},
		{name: "the spelling is forgiving about blanks and letter case", declared: " ContractKCandle ", expectedKind: "contractKCandle"},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := newStrategyScriptApplicationUnderTest(t)
			fixture.strategyScriptRepository.EXPECT().
				Save(gomock.Any(), gomock.Any()).
				DoAndReturn(func(_ context.Context, strategyScript strategyscript.StrategyScript) (strategyscript.StrategyScript, error) {
					assert.Equal(t, testCase.expectedKind, strategyScript.MarketDataKind)

					stored := aStoredStrategyScript(7, strategyScript.Name)
					stored.MarketDataKind = strategyScript.MarketDataKind

					return stored, nil
				})
			writeDto := aStrategyScriptWrite()
			writeDto.MarketDataKind = testCase.declared

			strategyScriptDto, err := fixture.strategyScriptApplication.CreateStrategyScript(t.Context(), writeDto)

			require.NoError(t, err)
			assert.Equal(t, testCase.expectedKind, strategyScriptDto.MarketDataKind)
		})
	}
}

func TestStrategyScriptApplicationCreateRefusesAKindOfMarketItDoesNotKnow(t *testing.T) {
	// Nothing is stubbed on the repository: a refusal that still wrote would fail here.
	fixture := newStrategyScriptApplicationUnderTest(t)
	writeDto := aStrategyScriptWrite()
	writeDto.MarketDataKind = "選擇權"

	_, err := fixture.strategyScriptApplication.CreateStrategyScript(t.Context(), writeDto)

	require.ErrorIs(t, err, strategyscript.ErrStrategyScriptValidation)
	assert.Contains(t, err.Error(), "kCandle")
	assert.Contains(t, err.Error(), "contractKCandle")
}

func TestStrategyScriptApplicationUpdateKeepsTheKindOfMarketTheScriptWasCreatedWith(t *testing.T) {
	t.Run("switching a spot script to contract bars is refused and nothing is written", func(t *testing.T) {
		fixture := newStrategyScriptApplicationUnderTest(t)
		fixture.strategyScriptRepository.EXPECT().
			FindOne(gomock.Any(), uint(7)).Return(aStoredStrategyScript(7, "二十根均線"), nil).AnyTimes()
		writeDto := aStrategyScriptWrite()
		writeDto.ID = 7
		writeDto.MarketDataKind = "contractKCandle"

		_, err := fixture.strategyScriptApplication.UpdateStrategyScript(t.Context(), writeDto)

		require.ErrorIs(t, err, strategyscript.ErrStrategyScriptValidation)
		assert.Contains(t, err.Error(), "行情種類建立後不得更換")
	})

	t.Run("a rewrite that says nothing about the kind keeps contract bars", func(t *testing.T) {
		fixture := newStrategyScriptApplicationUnderTest(t)
		fixture.strategyScriptRepository.EXPECT().
			FindOne(gomock.Any(), uint(7)).Return(aStoredContractStrategyScript(7, "費率反轉"), nil).AnyTimes()
		fixture.strategyScriptRepository.EXPECT().
			Update(gomock.Any(), gomock.Any()).
			DoAndReturn(func(_ context.Context, strategyScript strategyscript.StrategyScript) (strategyscript.StrategyScript, error) {
				assert.Equal(t, "contractKCandle", strategyScript.MarketDataKind)
				assert.Equal(t, "費率反轉二號", strategyScript.Name)

				return aStoredContractStrategyScript(7, strategyScript.Name), nil
			})
		writeDto := aStrategyScriptWrite()
		writeDto.ID = 7
		writeDto.Name = "費率反轉二號"

		strategyScriptDto, err := fixture.strategyScriptApplication.UpdateStrategyScript(t.Context(), writeDto)

		require.NoError(t, err)
		assert.Equal(t, "contractKCandle", strategyScriptDto.MarketDataKind)
	})

	t.Run("a rewrite that restates the same kind is not a change", func(t *testing.T) {
		fixture := newStrategyScriptApplicationUnderTest(t)
		fixture.strategyScriptRepository.EXPECT().
			FindOne(gomock.Any(), uint(7)).Return(aStoredContractStrategyScript(7, "費率反轉"), nil).AnyTimes()
		fixture.strategyScriptRepository.EXPECT().
			Update(gomock.Any(), gomock.Any()).Return(aStoredContractStrategyScript(7, "費率反轉二號"), nil)
		writeDto := aStrategyScriptWrite()
		writeDto.ID = 7
		writeDto.Name = "費率反轉二號"
		writeDto.MarketDataKind = "contractKCandle"

		_, err := fixture.strategyScriptApplication.UpdateStrategyScript(t.Context(), writeDto)

		require.NoError(t, err)
	})

	t.Run("a rewrite naming a kind nobody knows is refused as bad content", func(t *testing.T) {
		fixture := newStrategyScriptApplicationUnderTest(t)
		fixture.strategyScriptRepository.EXPECT().
			FindOne(gomock.Any(), uint(7)).Return(aStoredStrategyScript(7, "二十根均線"), nil).AnyTimes()
		writeDto := aStrategyScriptWrite()
		writeDto.ID = 7
		writeDto.MarketDataKind = "選擇權"

		_, err := fixture.strategyScriptApplication.UpdateStrategyScript(t.Context(), writeDto)

		require.ErrorIs(t, err, strategyscript.ErrStrategyScriptValidation)
	})
}

func TestStrategyScriptApplicationUpdateRefusesToGuessAStoredKindOfMarketItDoesNotKnow(t *testing.T) {
	// A stored kind nobody recognises is not read as the spot K candle: guessing
	// would let the rewrite quietly turn the script into something else.
	fixture := newStrategyScriptApplicationUnderTest(t)
	stored := aStoredStrategyScript(7, "二十根均線")
	stored.MarketDataKind = "選擇權"
	fixture.strategyScriptRepository.EXPECT().FindOne(gomock.Any(), uint(7)).Return(stored, nil).AnyTimes()
	writeDto := aStrategyScriptWrite()
	writeDto.ID = 7

	_, err := fixture.strategyScriptApplication.UpdateStrategyScript(t.Context(), writeDto)

	require.Error(t, err)
}

func TestStrategyScriptApplicationAvailableScriptsEachCarryTheirOwnKindOfMarket(t *testing.T) {
	fixture := newStrategyScriptApplicationUnderTest(t)
	adopted := aMarketplaceCopy(2, "別人的均線")
	adopted.MarketDataKind = "kCandle"
	fixture.strategyScriptRepository.EXPECT().
		FindAllOwnedBy(gomock.Any(), strategyScriptOwnerID).
		Return([]strategyscript.StrategyScript{aStoredContractStrategyScript(1, "費率反轉"), adopted}, nil)

	availableStrategyScriptsDto, err := fixture.strategyScriptApplication.ListAvailableStrategyScripts(
		t.Context(), strategyScriptOwnerID)

	require.NoError(t, err)
	require.Len(t, availableStrategyScriptsDto.Mine, 1)
	require.Len(t, availableStrategyScriptsDto.Adopted, 1)
	assert.Equal(t, "contractKCandle", availableStrategyScriptsDto.Mine[0].MarketDataKind)
	assert.Equal(t, "kCandle", availableStrategyScriptsDto.Adopted[0].MarketDataKind)
}

func TestStrategyScriptMarketplaceShowsWhichKindOfMarketAPublishedScriptEats(t *testing.T) {
	fixture := newMarketplaceUnderTest(t)
	publication := aPublication(2, "別人的費率反轉", 8)
	publication.StrategyScript.MarketDataKind = "contractKCandle"
	fixture.strategyScriptRepository.EXPECT().FindAllPublished(gomock.Any()).
		Return([]strategyscript.PublishedStrategyScript{publication}, nil)

	publishedStrategyScriptDtos, err := fixture.marketplaceApplication.BrowseMarketplace(t.Context())

	require.NoError(t, err)
	require.Len(t, publishedStrategyScriptDtos, 1)
	assert.Equal(t, "contractKCandle", publishedStrategyScriptDtos[0].MarketDataKind)
}

// aStoredScriptUsedAs is the caller's script with a usage already decided.
func aStoredScriptUsedAs(id uint, usage string) strategyscript.StrategyScript {
	strategyScript := aStoredStrategyScript(id, "均線")
	strategyScript.Usage = usage

	return strategyScript
}

// expectComputingWith answers what computes with the script.
func (fixture strategyScriptApplicationUnderTest) expectComputingWith(
	strategyScriptID uint, tradingStrategyNames []string, screeningProfileNames []string,
) {
	fixture.tradingStrategyRepository.EXPECT().
		FindNamesByStrategyScript(gomock.Any(), strategyScriptID).Return(tradingStrategyNames, nil).AnyTimes()
	fixture.screeningProfileRepository.EXPECT().
		FindNamesByStrategyScript(gomock.Any(), strategyScriptID).Return(screeningProfileNames, nil).AnyTimes()
}

func TestStrategyScriptApplicationSwitchesUsage(t *testing.T) {
	testCases := []struct {
		name          string
		stored        strategyscript.StrategyScript
		requested     string
		expectedUsage string
	}{
		{name: "a calculation script nothing computes with becomes a chart script",
			stored: aStoredScriptUsedAs(4, "calculation"), requested: "chart", expectedUsage: "chart"},
		{name: "a chart script becomes a calculation script",
			stored: aStoredScriptUsedAs(4, "chart"), requested: "calculation", expectedUsage: "calculation"},
		{name: "a marketplace copy switches too",
			stored: func() strategyscript.StrategyScript {
				copied := aMarketplaceCopy(4, "均線")
				copied.Usage = "calculation"
				return copied
			}(), requested: "chart", expectedUsage: "chart"},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := newStrategyScriptApplicationUnderTest(t)
			fixture.expectComputingWith(4, []string{}, []string{})
			fixture.strategyScriptRepository.EXPECT().FindOne(gomock.Any(), uint(4)).Return(testCase.stored, nil)
			switched := testCase.stored
			switched.Usage = testCase.expectedUsage
			fixture.strategyScriptRepository.EXPECT().
				UpdateUsage(gomock.Any(), uint(4), testCase.expectedUsage).Return(switched, nil)

			strategyScriptDto, switchError := fixture.strategyScriptApplication.SwitchStrategyScriptUsage(
				t.Context(), strategyScriptOwnerID, 4, testCase.requested)

			require.NoError(t, switchError)
			assert.Equal(t, testCase.expectedUsage, strategyScriptDto.Usage)
			if testCase.stored.IsAdoptedFromMarketplace {
				assert.Empty(t, strategyScriptDto.Script, "a copy's algorithm stays its author's")
			}
		})
	}
}

func TestStrategyScriptApplicationKeepsASwitchedCopyUnrewritable(t *testing.T) {
	// No Update is stubbed: the copy's algorithm stays locked whatever its usage.
	fixture := newStrategyScriptApplicationUnderTest(t)
	copied := aMarketplaceCopy(4, "均線")
	copied.Usage = "chart"
	fixture.expectStoredForRewrite(copied, nil)
	writeDto := aStrategyScriptWrite()
	writeDto.ID = 4

	_, rewriteError := fixture.strategyScriptApplication.UpdateStrategyScript(t.Context(), writeDto)

	require.ErrorIs(t, rewriteError, strategyscript.ErrStrategyScriptFromMarketplace)
}

func TestStrategyScriptApplicationKeepsAUsageSwitchedToItself(t *testing.T) {
	// No UpdateUsage is stubbed: switching to the usage it has writes nothing.
	fixture := newStrategyScriptApplicationUnderTest(t)
	fixture.expectComputingWith(4, []string{"4H 趨勢"}, []string{})
	fixture.strategyScriptRepository.EXPECT().FindOne(gomock.Any(), uint(4)).
		Return(aStoredScriptUsedAs(4, "calculation"), nil)

	strategyScriptDto, switchError := fixture.strategyScriptApplication.SwitchStrategyScriptUsage(
		t.Context(), strategyScriptOwnerID, 4, "calculation")

	require.NoError(t, switchError)
	assert.Equal(t, "calculation", strategyScriptDto.Usage)
}

func TestStrategyScriptApplicationRefusesAUsageSwitch(t *testing.T) {
	testCases := []struct {
		name                  string
		stored                strategyscript.StrategyScript
		requested             string
		tradingStrategyNames  []string
		screeningProfileNames []string
		expectedError         error
		expectedMessage       string
	}{
		{name: "to the chart while a trading strategy computes with it",
			stored: aStoredScriptUsedAs(4, "calculation"), requested: "chart",
			tradingStrategyNames: []string{"4H 趨勢"}, screeningProfileNames: []string{},
			expectedError: strategyscript.ErrStrategyScriptUsageInUse, expectedMessage: "交易策略「4H 趨勢」"},
		{name: "to the chart while a screening profile computes with it",
			stored: aStoredScriptUsedAs(4, "calculation"), requested: "chart",
			tradingStrategyNames: []string{}, screeningProfileNames: []string{"新幣"},
			expectedError: strategyscript.ErrStrategyScriptUsageInUse, expectedMessage: "篩選設定「新幣」"},
		{name: "somebody else's script reads as missing",
			stored: func() strategyscript.StrategyScript {
				strangers := aStoredScriptUsedAs(4, "calculation")
				strangers.OwnerID = strategyScriptOwnerID + 1
				return strangers
			}(), requested: "chart",
			tradingStrategyNames: []string{}, screeningProfileNames: []string{},
			expectedError: strategyscript.ErrStrategyScriptNotFound, expectedMessage: "找不到識別碼為 4 的策略腳本"},
		{name: "a usage outside the two",
			stored: aStoredScriptUsedAs(4, "calculation"), requested: "backtest",
			tradingStrategyNames: []string{}, screeningProfileNames: []string{},
			expectedError: strategyscript.ErrStrategyScriptValidation, expectedMessage: "用途只能是"},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			// No UpdateUsage is stubbed: every refusal lands before anything is written.
			fixture := newStrategyScriptApplicationUnderTest(t)
			fixture.expectComputingWith(4, testCase.tradingStrategyNames, testCase.screeningProfileNames)
			fixture.strategyScriptRepository.EXPECT().FindOne(gomock.Any(), uint(4)).Return(testCase.stored, nil)

			_, switchError := fixture.strategyScriptApplication.SwitchStrategyScriptUsage(
				t.Context(), strategyScriptOwnerID, 4, testCase.requested)

			require.ErrorIs(t, switchError, testCase.expectedError)
			assert.Contains(t, switchError.Error(), testCase.expectedMessage)
		})
	}
}

func TestStrategyScriptApplicationRefusesAUsageCarriedByARewrite(t *testing.T) {
	// No Update is stubbed: the refusal lands before anything is written.
	fixture := newStrategyScriptApplicationUnderTest(t)
	fixture.expectStoredForRewrite(aStoredScriptUsedAs(4, "calculation"), nil)
	writeDto := aStrategyScriptWrite()
	writeDto.ID = 4
	writeDto.Usage = "chart"

	_, rewriteError := fixture.strategyScriptApplication.UpdateStrategyScript(t.Context(), writeDto)

	require.ErrorIs(t, rewriteError, strategyscript.ErrStrategyScriptUsageNotRewritable)
	assert.Contains(t, rewriteError.Error(), "請改用切換用途")
}

func TestStrategyScriptApplicationRewriteKeepsTheStoredUsage(t *testing.T) {
	fixture := newStrategyScriptApplicationUnderTest(t)
	fixture.expectStoredForRewrite(aStoredScriptUsedAs(4, "chart"), nil)
	writeDto := aStrategyScriptWrite()
	writeDto.ID = 4
	fixture.strategyScriptRepository.EXPECT().Update(gomock.Any(), gomock.Any()).
		DoAndReturn(func(_ any, rewritten strategyscript.StrategyScript) (strategyscript.StrategyScript, error) {
			return rewritten, nil
		})

	strategyScriptDto, rewriteError := fixture.strategyScriptApplication.UpdateStrategyScript(t.Context(), writeDto)

	require.NoError(t, rewriteError)
	assert.Equal(t, "chart", strategyScriptDto.Usage)
}

func TestStrategyScriptApplicationReportsAUsageSwitchItCouldNotCarryOut(t *testing.T) {
	storageFailure := errors.New("storage unreachable")
	testCases := []struct {
		name  string
		setUp func(fixture strategyScriptApplicationUnderTest)
	}{
		{name: "the trading strategies could not be read", setUp: func(fixture strategyScriptApplicationUnderTest) {
			fixture.tradingStrategyRepository.EXPECT().FindNamesByStrategyScript(gomock.Any(), uint(4)).Return(nil, storageFailure)
		}},
		{name: "the screening profiles could not be read", setUp: func(fixture strategyScriptApplicationUnderTest) {
			fixture.tradingStrategyRepository.EXPECT().FindNamesByStrategyScript(gomock.Any(), uint(4)).Return([]string{}, nil)
			fixture.screeningProfileRepository.EXPECT().FindNamesByStrategyScript(gomock.Any(), uint(4)).Return(nil, storageFailure)
		}},
		{name: "the usage could not be written", setUp: func(fixture strategyScriptApplicationUnderTest) {
			fixture.expectComputingWith(4, []string{}, []string{})
			fixture.strategyScriptRepository.EXPECT().FindOne(gomock.Any(), uint(4)).Return(aStoredScriptUsedAs(4, "calculation"), nil)
			fixture.strategyScriptRepository.EXPECT().UpdateUsage(gomock.Any(), uint(4), "chart").
				Return(strategyscript.StrategyScript{}, storageFailure)
		}},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := newStrategyScriptApplicationUnderTest(t)
			testCase.setUp(fixture)

			_, switchError := fixture.strategyScriptApplication.SwitchStrategyScriptUsage(
				t.Context(), strategyScriptOwnerID, 4, "chart")

			require.ErrorIs(t, switchError, storageFailure)
		})
	}
}

func TestStrategyScriptApplicationRefusesASwitchThatSaysNoUsage(t *testing.T) {
	// No UpdateUsage is stubbed: a blank switch never reaches storage.
	fixture := newStrategyScriptApplicationUnderTest(t)
	fixture.expectComputingWith(4, []string{}, []string{})
	fixture.strategyScriptRepository.EXPECT().FindOne(gomock.Any(), uint(4)).Return(aStoredScriptUsedAs(4, "chart"), nil)

	_, switchError := fixture.strategyScriptApplication.SwitchStrategyScriptUsage(
		t.Context(), strategyScriptOwnerID, 4, "  ")

	require.ErrorIs(t, switchError, strategyscript.ErrStrategyScriptValidation)
	assert.Contains(t, switchError.Error(), "切換用途時必須說要切成 chart 或 calculation")
}

// What a bot depends on has to be the viewer's own script, and for a signal source one that computes.
func TestResolvingAScriptABotDependsOn(t *testing.T) {
	storageFailure := errors.New("storage unreachable")
	published := aStrangersStrategyScript(7)
	published.Publication = &strategyscript.PublishedStrategyScript{StrategyScriptID: 7}
	unreadable := aStoredScriptUsedAs(7, "somewhere")
	testCases := []struct {
		name               string
		stored             strategyscript.StrategyScript
		findError          error
		expectedOwnedError error
		expectedError      error
	}{
		{name: "the viewer's own calculation script", stored: aStoredScriptUsedAs(7, "calculation")},
		{name: "a script stored before usage existed", stored: aStoredScriptUsedAs(7, "")},
		{name: "the viewer's own chart script", stored: aStoredScriptUsedAs(7, "chart"),
			expectedError: strategyscript.ErrStrategyScriptUsageNotCalculation},
		{name: "a usage nobody knows", stored: unreadable, expectedError: strategyscript.ErrStrategyScriptValidation},
		{name: "a stranger's published script", stored: published,
			expectedOwnedError: strategyscript.ErrStrategyScriptNotYours, expectedError: strategyscript.ErrStrategyScriptNotYours},
		{name: "a stranger's private script", stored: aStrangersStrategyScript(7),
			expectedOwnedError: strategyscript.ErrStrategyScriptNotFound, expectedError: strategyscript.ErrStrategyScriptNotFound},
		{name: "storage that cannot answer", findError: storageFailure,
			expectedOwnedError: storageFailure, expectedError: storageFailure},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := newStrategyScriptApplicationUnderTest(t)
			// Once for each question: neither reads the marketplace, which would fail the test.
			fixture.strategyScriptRepository.EXPECT().FindOne(gomock.Any(), uint(7)).
				Return(testCase.stored, testCase.findError).Times(2)

			_, ownedError := fixture.strategyScriptAccessUseCase.ResolveOwnedStrategyScript(t.Context(), strategyScriptOwnerID, 7)
			resolved, resolveError := fixture.strategyScriptAccessUseCase.ResolveOwnedCalculationScript(
				t.Context(), strategyScriptOwnerID, 7)

			assert.ErrorIs(t, ownedError, testCase.expectedOwnedError)
			assert.ErrorIs(t, resolveError, testCase.expectedError)
			if testCase.expectedError == nil {
				assert.Equal(t, testCase.stored.Script, resolved.Script)
				assert.True(t, resolved.AuthoredByViewer)
			}
		})
	}
}

func TestStrategyScriptApplicationReportsAScriptThatCannotBeReadOrRewritten(t *testing.T) {
	storageFailure := errors.New("storage unreachable")
	writeDto := aStrategyScriptWrite()
	writeDto.ID = 7

	t.Run("the script goes missing between the ownership check and the rewrite", func(t *testing.T) {
		fixture := newStrategyScriptApplicationUnderTest(t)
		gomock.InOrder(
			fixture.strategyScriptRepository.EXPECT().FindOne(gomock.Any(), uint(7)).Return(aStoredStrategyScript(7, "均線"), nil),
			fixture.strategyScriptRepository.EXPECT().FindOne(gomock.Any(), uint(7)).Return(strategyscript.StrategyScript{}, storageFailure),
		)

		_, updateError := fixture.strategyScriptApplication.UpdateStrategyScript(t.Context(), writeDto)

		assert.ErrorIs(t, updateError, storageFailure)
	})

	t.Run("the rewrite cannot be stored", func(t *testing.T) {
		fixture := newStrategyScriptApplicationUnderTest(t)
		fixture.expectStoredForRewrite(aStoredStrategyScript(7, "均線"), nil)
		fixture.strategyScriptRepository.EXPECT().Update(gomock.Any(), gomock.Any()).Return(strategyscript.StrategyScript{}, storageFailure)

		_, updateError := fixture.strategyScriptApplication.UpdateStrategyScript(t.Context(), writeDto)

		assert.ErrorIs(t, updateError, storageFailure)
	})

	t.Run("an inspected rewrite that breaks a rule asks nothing of the bots", func(t *testing.T) {
		fixture := newStrategyScriptApplicationUnderTest(t)
		fixture.strategyScriptRepository.EXPECT().FindOne(gomock.Any(), uint(7)).Return(aStoredStrategyScript(7, "均線"), nil)
		*fixture.botLookupError = errBotLookupUnreachable
		nameless := writeDto
		nameless.Name = " "

		_, inspectError := fixture.strategyScriptApplication.InspectStrategyScriptRewrite(t.Context(), nameless)

		assert.ErrorIs(t, inspectError, strategyscript.ErrStrategyScriptValidation)
	})
}
