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
	"github.com/CodeMachine0121/go-trading/internal/domain/interface/mocks"
	"github.com/CodeMachine0121/go-trading/internal/domain/models/entities"
	"github.com/CodeMachine0121/go-trading/internal/domain/models/vo"
	"github.com/CodeMachine0121/go-trading/internal/domain/service"
	"github.com/CodeMachine0121/go-trading/internal/strategyscript"
	"github.com/CodeMachine0121/go-trading/internal/testsupport/autoordertest"
	"github.com/CodeMachine0121/go-trading/internal/tradingsymbol"
	"github.com/CodeMachine0121/go-trading/internal/user"
)

// strategyScriptOwnerID is the caller; every script saved or read here is theirs, so these tests
// are not about visibility.
const strategyScriptOwnerID = uint(1)

var errBotLookupUnreachable = errors.New("bot storage unreachable")

type strategyScriptApplicationUnderTest struct {
	strategyScriptApplication *strategyscript.StrategyScriptApplication
	// strategyScriptService is the one behind the application, for the resolving that other applications ask it for.
	strategyScriptService             *strategyscript.StrategyScriptService
	strategyScriptRepository          *strategyscript.MockStrategyScriptRepository
	publishedStrategyScriptRepository *strategyscript.MockPublishedStrategyScriptRepository
	tradingStrategyRepository         *mocks.MockITradingStrategyRepository
	screeningProfileRepository        *mocks.MockISymbolScreeningProfileRepository
	// botsUsingScript is what every bot lookup answers; empty unless a test says otherwise.
	botsUsingScript *[]entities.StrategyBot
	// botLookupError is what every bot lookup fails with; none unless a test says otherwise.
	botLookupError *error
}

// newStrategyScriptApplicationUnderTest wires the real domain service and model, mocking only
// storage.
func newStrategyScriptApplicationUnderTest(t *testing.T) strategyScriptApplicationUnderTest {
	controller := gomock.NewController(t)
	strategyScriptRepository := strategyscript.NewMockStrategyScriptRepository(controller)
	publishedStrategyScriptRepository := strategyscript.NewMockPublishedStrategyScriptRepository(controller)
	strategyBotRepository := mocks.NewMockIStrategyBotRepository(controller)
	tradingStrategyRepository := mocks.NewMockITradingStrategyRepository(controller)
	screeningProfileRepository := mocks.NewMockISymbolScreeningProfileRepository(controller)
	botsUsingScript := &[]entities.StrategyBot{}
	botLookupError := new(error)
	strategyScriptService := strategyscript.NewStrategyScriptService(strategyScriptRepository, publishedStrategyScriptRepository)
	strategyBotRepository.EXPECT().FindAllByStrategyScript(gomock.Any(), gomock.Any()).
		DoAndReturn(func(context.Context, uint) ([]entities.StrategyBot, error) {
			return *botsUsingScript, *botLookupError
		}).AnyTimes()

	return strategyScriptApplicationUnderTest{
		strategyScriptApplication: strategyscript.NewStrategyScriptApplication(
			strategyScriptService,
			service.NewStrategyBotService(
				strategyBotRepository,
				mocks.NewMockIStrategyBotRunRecordRepository(controller),
				tradingsymbol.NewMockContractTradingSymbolRepository(controller),
				contractmarketdata.NewMockContractMaintenanceMarginTierRepository(controller),
				contractmarketdata.NewMockContractFundingRateSettlementRepository(controller), nil, autoordertest.NotInvolved(t), nil,
				mocks.NewMockIClockProxy(controller)),
			service.NewTradingStrategyService(tradingStrategyRepository),
			service.NewSymbolScreeningProfileService(
				screeningProfileRepository, mocks.NewMockISymbolScreeningRunRepository(controller), nil)),
		strategyScriptService:             strategyScriptService,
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
	strategyScript strategyscript.StrategyScript, botsUsingIt []entities.StrategyBot,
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

		strategyScriptDto, err := fixture.strategyScriptApplication.GetStrategyScript(t.Context(), strategyScriptOwnerID, 7)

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

		_, err := fixture.strategyScriptApplication.GetStrategyScript(t.Context(), strategyScriptOwnerID, 7)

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

func aBotUsingTheScript(ownerID uint, name string, runState vo.StrategyBotRunStateVo) entities.StrategyBot {
	return entities.StrategyBot{OwnerID: ownerID, Name: name, RunState: string(runState)}
}

func TestStrategyScriptApplicationUpdateStrategyScriptWhileBotsUseIt(t *testing.T) {
	testCases := []struct {
		name               string
		botsUsingIt        []entities.StrategyBot
		expectedRefusal    string
		unexpectedBotNames []string
	}{
		{
			name:            "a running bot of the owner refuses the rewrite and is named",
			botsUsingIt:     []entities.StrategyBot{aBotUsingTheScript(strategyScriptOwnerID, "早盤突破", vo.StrategyBotRunning)},
			expectedRefusal: "這幾台機器人正在用它跑：早盤突破，請先停止它們",
		},
		{
			name: "one running bot is enough, and only the running one is named",
			botsUsingIt: []entities.StrategyBot{
				aBotUsingTheScript(strategyScriptOwnerID, "早盤突破", vo.StrategyBotRunning),
				aBotUsingTheScript(strategyScriptOwnerID, "尾盤回補", vo.StrategyBotStopped),
			},
			expectedRefusal:    "這幾台機器人正在用它跑：早盤突破，請先停止它們",
			unexpectedBotNames: []string{"尾盤回補"},
		},
		{
			name:        "a stopped bot does not stand in the way",
			botsUsingIt: []entities.StrategyBot{aBotUsingTheScript(strategyScriptOwnerID, "尾盤回補", vo.StrategyBotStopped)},
		},
		{
			name:        "someone else's running bot on a published script does not stand in the way",
			botsUsingIt: []entities.StrategyBot{aBotUsingTheScript(strategyScriptOwnerID+1, "別人的機器人", vo.StrategyBotRunning)},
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
		fixture.expectStoredForRewrite(aStoredStrategyScript(7, "二十根均線"), []entities.StrategyBot{
			aBotUsingTheScript(strategyScriptOwnerID, "早盤突破", vo.StrategyBotRunning),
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
		fixture.expectStoredForRewrite(someoneElses, []entities.StrategyBot{
			aBotUsingTheScript(strategyScriptOwnerID, "早盤突破", vo.StrategyBotRunning),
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

		strategyScriptDto, err := fixture.strategyScriptApplication.GetStrategyScript(t.Context(), strategyScriptOwnerID, 8)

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
	fixture.expectStoredForRewrite(aStoredStrategyScript(7, "二十根均線"), []entities.StrategyBot{
		aBotUsingTheScript(strategyScriptOwnerID, "早盤突破", vo.StrategyBotRunning),
		aBotUsingTheScript(strategyScriptOwnerID+1, "別人的機器人", vo.StrategyBotStopped),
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
