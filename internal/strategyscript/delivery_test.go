package strategyscript_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	"github.com/CodeMachine0121/go-trading/internal/contractmarketdata"
	"github.com/CodeMachine0121/go-trading/internal/domain/interface/mocks"
	"github.com/CodeMachine0121/go-trading/internal/domain/models/entities"
	"github.com/CodeMachine0121/go-trading/internal/domain/models/vo"
	"github.com/CodeMachine0121/go-trading/internal/domain/service"
	"github.com/CodeMachine0121/go-trading/internal/strategyscript"
	"github.com/CodeMachine0121/go-trading/internal/testsupport"
	"github.com/CodeMachine0121/go-trading/internal/testsupport/autoordertest"
	"github.com/CodeMachine0121/go-trading/internal/tradingstrategy"
	"github.com/CodeMachine0121/go-trading/internal/tradingsymbol"
	"github.com/CodeMachine0121/go-trading/internal/user"
)

type strategyScriptRouterUnderTest struct {
	engine                     *gin.Engine
	strategyScriptRepository   *strategyscript.MockStrategyScriptRepository
	tradingStrategyRepository  *tradingstrategy.MockTradingStrategyRepository
	screeningProfileRepository *mocks.MockISymbolScreeningProfileRepository
	// botsUsingScript is what every bot lookup answers; empty unless a test says otherwise.
	botsUsingScript *[]entities.StrategyBot
}

func newStrategyScriptRouterUnderTest(t *testing.T) strategyScriptRouterUnderTest {
	gin.SetMode(gin.TestMode)
	mockController := gomock.NewController(t)
	strategyScriptRepository := strategyscript.NewMockStrategyScriptRepository(mockController)
	publishedStrategyScriptRepository := strategyscript.NewMockPublishedStrategyScriptRepository(mockController)
	publishedStrategyScriptRepository.EXPECT().FindOne(gomock.Any(), gomock.Any()).
		Return(strategyscript.PublishedStrategyScript{}, strategyscript.ErrStrategyScriptNotPublished).AnyTimes()

	botsUsingScript := &[]entities.StrategyBot{}
	tradingStrategyRepository := tradingstrategy.NewMockTradingStrategyRepository(mockController)
	screeningProfileRepository := mocks.NewMockISymbolScreeningProfileRepository(mockController)
	strategyScriptHandler := strategyscript.NewStrategyScriptHandler(
		strategyscript.NewStrategyScriptApplication(
			strategyscript.NewStrategyScriptService(strategyScriptRepository, publishedStrategyScriptRepository),
			service.NewStrategyBotService(
				botsAnswering(mockController, botsUsingScript),
				mocks.NewMockIStrategyBotRunRecordRepository(mockController),
				tradingsymbol.NewMockContractTradingSymbolRepository(mockController),
				contractmarketdata.NewMockContractMaintenanceMarginTierRepository(mockController),
				contractmarketdata.NewMockContractFundingRateSettlementRepository(mockController), nil, autoordertest.NotInvolved(t), nil,
				mocks.NewMockIClockProxy(mockController)),
			tradingstrategy.NewTradingStrategyService(tradingStrategyRepository),
			service.NewSymbolScreeningProfileService(
				screeningProfileRepository,
				mocks.NewMockISymbolScreeningRunRepository(mockController), nil)))

	engine := gin.New()
	requiresSignIn := testsupport.DoorOpenFor(t, testsupport.SignedInViewerID)
	engine.POST("/strategy-scripts", requiresSignIn, strategyScriptHandler.CreateStrategyScript)
	engine.GET("/strategy-scripts", requiresSignIn, strategyScriptHandler.ListAvailableStrategyScripts)
	engine.GET("/strategy-scripts/:id", requiresSignIn, strategyScriptHandler.GetStrategyScript)
	engine.PUT("/strategy-scripts/:id", requiresSignIn, strategyScriptHandler.UpdateStrategyScript)
	engine.DELETE("/strategy-scripts/:id", requiresSignIn, strategyScriptHandler.DeleteStrategyScript)
	engine.PUT("/strategy-scripts/:id/usage", requiresSignIn, strategyScriptHandler.SwitchStrategyScriptUsage)

	return strategyScriptRouterUnderTest{
		engine: engine, strategyScriptRepository: strategyScriptRepository, botsUsingScript: botsUsingScript,
		tradingStrategyRepository: tradingStrategyRepository, screeningProfileRepository: screeningProfileRepository,
	}
}

func (fixture strategyScriptRouterUnderTest) send(
	method string, target string, body string,
) *httptest.ResponseRecorder {
	request := httptest.NewRequest(method, target, strings.NewReader(body))
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Authorization", testsupport.SignedInProof)
	recorder := httptest.NewRecorder()
	fixture.engine.ServeHTTP(recorder, request)

	return recorder
}

const aStrategyScriptBody = `{
	"name": "二十根均線",
	"script": "func Calculate(candles []vo.KCandleVo) map[string][]float64 { return nil }",
	"resultType": "floatList"
}`

// aMarketplaceCopyRow is one the caller adopted, holding an algorithm that is never theirs to read.
func aMarketplaceCopyRow(id uint, name string) strategyscript.StrategyScript {
	copied := aStoredStrategyScriptRow(id, name)
	copied.IsAdoptedFromMarketplace = true

	return copied
}

func aStoredStrategyScriptRow(id uint, name string) strategyscript.StrategyScript {
	return strategyscript.StrategyScript{
		ID:         id,
		OwnerID:    testsupport.SignedInViewerID,
		Name:       name,
		Script:     "func Calculate(candles []vo.KCandleVo) map[string][]float64 { return nil }",
		ResultType: "floatList",
		CreatedAt:  time.Date(2026, 9, 3, 8, 0, 0, 0, time.UTC),
		UpdatedAt:  time.Date(2026, 9, 3, 8, 0, 0, 0, time.UTC),
	}
}

// aPublishedStrategyScriptRow is a marketplace script owned by someone other than the viewer.
func aPublishedStrategyScriptRow(id uint, name string) strategyscript.PublishedStrategyScript {
	strategyScript := aStoredStrategyScriptRow(id, name)
	strategyScript.OwnerID = testsupport.SignedInViewerID + 1
	strategyScript.Owner = user.User{ID: strategyScript.OwnerID, Email: "someone@example.com"}

	return strategyscript.PublishedStrategyScript{
		StrategyScriptID: id,
		PublishedAt:      time.Date(2026, 9, 10, 8, 0, 0, 0, time.UTC),
		StrategyScript:   strategyScript,
	}
}

func TestStrategyScriptRouterCreateStrategyScript(t *testing.T) {
	t.Run("answers created and hands back the strategy script", func(t *testing.T) {
		fixture := newStrategyScriptRouterUnderTest(t)
		fixture.strategyScriptRepository.EXPECT().
			Save(gomock.Any(), gomock.Any()).
			DoAndReturn(func(_ context.Context, strategyScript strategyscript.StrategyScript) (strategyscript.StrategyScript, error) {
				// Every body field must arrive, and a new script has no identifier.
				assert.Equal(t, uint(0), strategyScript.ID)
				assert.Equal(t, "二十根均線", strategyScript.Name)
				assert.Equal(t, aStoredStrategyScriptRow(0, "").Script, strategyScript.Script)
				assert.Equal(t, "floatList", strategyScript.ResultType)

				return aStoredStrategyScriptRow(7, strategyScript.Name), nil
			})

		response := fixture.send(http.MethodPost, "/strategy-scripts", aStrategyScriptBody)

		require.Equal(t, http.StatusCreated, response.Code)
		strategyScriptDto := strategyscript.StrategyScriptDto{}
		require.NoError(t, json.Unmarshal(response.Body.Bytes(), &strategyScriptDto))
		assert.Equal(t, uint(7), strategyScriptDto.ID)
		assert.Equal(t, "二十根均線", strategyScriptDto.Name)
	})

	t.Run("a plan for feeding the algorithm is not part of a strategy script", func(t *testing.T) {
		// Legacy interval/count fields are not refused; they bind to nothing and are not echoed.
		fixture := newStrategyScriptRouterUnderTest(t)
		fixture.strategyScriptRepository.EXPECT().
			Save(gomock.Any(), gomock.Any()).
			DoAndReturn(func(_ context.Context, strategyScript strategyscript.StrategyScript) (strategyscript.StrategyScript, error) {
				assert.Equal(t, "二十根均線", strategyScript.Name)
				assert.Equal(t, "floatList", strategyScript.ResultType)

				return aStoredStrategyScriptRow(7, strategyScript.Name), nil
			})

		response := fixture.send(http.MethodPost, "/strategy-scripts",
			`{"name": "二十根均線", "script": "package main", "resultType": "floatList",`+
				` "aggregationInterval": "1h", "candleCount": 45}`)

		require.Equal(t, http.StatusCreated, response.Code)
		assert.NotContains(t, response.Body.String(), "aggregationInterval")
		assert.NotContains(t, response.Body.String(), "candleCount")
	})

	t.Run("answers bad request when the body cannot be read", func(t *testing.T) {
		fixture := newStrategyScriptRouterUnderTest(t)

		response := fixture.send(http.MethodPost, "/strategy-scripts", "{ not json")

		assert.Equal(t, http.StatusBadRequest, response.Code)
	})

	t.Run("says the body could not be read rather than blaming its content", func(t *testing.T) {
		// Only the name is mistyped as a number, so the caller must be told the body is unreadable, not that a name is missing.
		fixture := newStrategyScriptRouterUnderTest(t)

		response := fixture.send(http.MethodPost, "/strategy-scripts",
			`{"name": 20, "script": "x", "resultType": "float"}`)

		require.Equal(t, http.StatusBadRequest, response.Code)
		assert.Contains(t, response.Body.String(), "name")
		assert.NotContains(t, response.Body.String(), "必須給策略腳本取一個名稱")
	})

	t.Run("answers bad request when the content breaks a rule", func(t *testing.T) {
		fixture := newStrategyScriptRouterUnderTest(t)

		response := fixture.send(http.MethodPost, "/strategy-scripts",
			`{"name": "無此種類", "script": "x", "resultType": "string"}`)

		require.Equal(t, http.StatusBadRequest, response.Code)
		assert.Contains(t, response.Body.String(), "指標值種類只能是")
	})

	t.Run("answers conflict when the name is already held", func(t *testing.T) {
		fixture := newStrategyScriptRouterUnderTest(t)
		fixture.strategyScriptRepository.EXPECT().
			Save(gomock.Any(), gomock.Any()).Return(strategyscript.StrategyScript{}, strategyscript.ErrStrategyScriptNameConflict)

		response := fixture.send(http.MethodPost, "/strategy-scripts", aStrategyScriptBody)

		assert.Equal(t, http.StatusConflict, response.Code)
	})

	t.Run("answers bad gateway when storage will not answer", func(t *testing.T) {
		fixture := newStrategyScriptRouterUnderTest(t)
		fixture.strategyScriptRepository.EXPECT().
			Save(gomock.Any(), gomock.Any()).Return(strategyscript.StrategyScript{}, errors.New("connection refused"))

		response := fixture.send(http.MethodPost, "/strategy-scripts", aStrategyScriptBody)

		assert.Equal(t, http.StatusBadGateway, response.Code)
	})
}

func TestStrategyScriptRouterSavesTheStrategyScriptForWhoeverCameThroughTheDoor(t *testing.T) {
	// The owner comes from the proof, never the body; otherwise a middleware treating everyone as one person would pass every other test.
	fixture := newStrategyScriptRouterUnderTest(t)
	storedOwnerID := uint(0)
	fixture.strategyScriptRepository.EXPECT().Save(gomock.Any(), gomock.Any()).
		DoAndReturn(func(_ any, strategyScript strategyscript.StrategyScript) (strategyscript.StrategyScript, error) {
			storedOwnerID = strategyScript.OwnerID

			return aStoredStrategyScriptRow(7, strategyScript.Name), nil
		})

	response := fixture.send(http.MethodPost, "/strategy-scripts", aStrategyScriptBody)

	require.Equal(t, http.StatusCreated, response.Code)
	assert.Equal(t, testsupport.SignedInViewerID, storedOwnerID)
}

func TestStrategyScriptRouterSavesNothingForARequestCarryingNoProof(t *testing.T) {
	// Nothing is stubbed on the repository: nothing may reach storage.
	fixture := newStrategyScriptRouterUnderTest(t)

	request := httptest.NewRequest(http.MethodPost, "/strategy-scripts", strings.NewReader(aStrategyScriptBody))
	request.Header.Set("Content-Type", "application/json")
	recorder := httptest.NewRecorder()
	fixture.engine.ServeHTTP(recorder, request)

	assert.Equal(t, http.StatusUnauthorized, recorder.Code)
}

func TestStrategyScriptRouterListAvailableStrategyScripts(t *testing.T) {
	t.Run("answers with the caller's own strategy scripts and the ones they adopted", func(t *testing.T) {
		fixture := newStrategyScriptRouterUnderTest(t)
		fixture.strategyScriptRepository.EXPECT().
			FindAllOwnedBy(gomock.Any(), testsupport.SignedInViewerID).Return([]strategyscript.StrategyScript{
			aStoredStrategyScriptRow(1, "二十根均線"),
			aStoredStrategyScriptRow(2, "六十根均線"),
			aMarketplaceCopyRow(3, "別人的"),
		}, nil)

		response := fixture.send(http.MethodGet, "/strategy-scripts", "")

		require.Equal(t, http.StatusOK, response.Code)
		availableStrategyScriptsDto := strategyscript.AvailableStrategyScriptsDto{}
		require.NoError(t, json.Unmarshal(response.Body.Bytes(), &availableStrategyScriptsDto))
		require.Len(t, availableStrategyScriptsDto.Mine, 2)
		require.Len(t, availableStrategyScriptsDto.Adopted, 1)
		assert.Equal(t, "二十根均線", availableStrategyScriptsDto.Mine[0].Name)
		assert.Equal(t, "別人的", availableStrategyScriptsDto.Adopted[0].Name)
	})

	t.Run("never puts an adopted strategy script's algorithm on the wire", func(t *testing.T) {
		fixture := newStrategyScriptRouterUnderTest(t)
		fixture.strategyScriptRepository.EXPECT().
			FindAllOwnedBy(gomock.Any(), testsupport.SignedInViewerID).Return([]strategyscript.StrategyScript{aMarketplaceCopyRow(3, "別人的")}, nil)

		response := fixture.send(http.MethodGet, "/strategy-scripts", "")

		require.Equal(t, http.StatusOK, response.Code)
		assert.NotContains(t, response.Body.String(), "func Calculate")
	})

	t.Run("answers with empty collections rather than nothing at all", func(t *testing.T) {
		// Holding none still answers [] rather than null, so readers need no null guard.
		fixture := newStrategyScriptRouterUnderTest(t)
		fixture.strategyScriptRepository.EXPECT().
			FindAllOwnedBy(gomock.Any(), testsupport.SignedInViewerID).Return([]strategyscript.StrategyScript{}, nil)

		response := fixture.send(http.MethodGet, "/strategy-scripts", "")

		require.Equal(t, http.StatusOK, response.Code)
		assert.JSONEq(t, `{"mine":[],"adopted":[]}`, response.Body.String())
	})

	t.Run("answers bad gateway when storage will not answer", func(t *testing.T) {
		fixture := newStrategyScriptRouterUnderTest(t)
		fixture.strategyScriptRepository.EXPECT().
			FindAllOwnedBy(gomock.Any(), testsupport.SignedInViewerID).Return(nil, errors.New("connection refused"))

		response := fixture.send(http.MethodGet, "/strategy-scripts", "")

		assert.Equal(t, http.StatusBadGateway, response.Code)
	})

	t.Run("turns away a request carrying no proof of identity", func(t *testing.T) {
		// Nothing is stubbed on the repository: nothing may reach storage.
		fixture := newStrategyScriptRouterUnderTest(t)

		request := httptest.NewRequest(http.MethodGet, "/strategy-scripts", nil)
		recorder := httptest.NewRecorder()
		fixture.engine.ServeHTTP(recorder, request)

		assert.Equal(t, http.StatusUnauthorized, recorder.Code)
	})
}

func TestStrategyScriptRouterGetStrategyScript(t *testing.T) {
	t.Run("answers with the named strategy script", func(t *testing.T) {
		fixture := newStrategyScriptRouterUnderTest(t)
		fixture.strategyScriptRepository.EXPECT().
			FindOne(gomock.Any(), uint(7)).Return(aStoredStrategyScriptRow(7, "二十根均線"), nil)

		response := fixture.send(http.MethodGet, "/strategy-scripts/7", "")

		require.Equal(t, http.StatusOK, response.Code)
		assert.Contains(t, response.Body.String(), "二十根均線")
	})

	t.Run("answers not found when no strategy script carries that identifier", func(t *testing.T) {
		fixture := newStrategyScriptRouterUnderTest(t)
		fixture.strategyScriptRepository.EXPECT().
			FindOne(gomock.Any(), uint(7)).Return(strategyscript.StrategyScript{}, strategyscript.ErrStrategyScriptNotFound)

		response := fixture.send(http.MethodGet, "/strategy-scripts/7", "")

		assert.Equal(t, http.StatusNotFound, response.Code)
	})
}

func TestStrategyScriptRouterRefusesAnIdentifierThatIsNotOne(t *testing.T) {
	// Nothing is stubbed on the repository; the last two exceed an identifier's range and must answer "not found" rather than wrap onto a real script or reach storage.
	for _, id := range []string{
		"abc", "0", "-1", "1.5", "%20", "18446744073709551616", "9223372036854775808",
	} {
		for _, method := range []string{http.MethodGet, http.MethodPut, http.MethodDelete} {
			t.Run(method+" /strategy-scripts/"+id, func(t *testing.T) {
				fixture := newStrategyScriptRouterUnderTest(t)

				response := fixture.send(method, "/strategy-scripts/"+id, aStrategyScriptBody)

				require.Equal(t, http.StatusBadRequest, response.Code)
				assert.Contains(t, response.Body.String(), "策略腳本識別碼必須是正整數")
			})
		}
	}
}

func TestStrategyScriptRouterUpdateStrategyScript(t *testing.T) {
	t.Run("answers with the strategy script as it now stands", func(t *testing.T) {
		fixture := newStrategyScriptRouterUnderTest(t)
		fixture.strategyScriptRepository.EXPECT().
			FindOne(gomock.Any(), uint(7)).Return(aStoredStrategyScriptRow(7, "二十根均線"), nil).AnyTimes()
		fixture.strategyScriptRepository.EXPECT().
			Update(gomock.Any(), gomock.Any()).
			DoAndReturn(func(_ context.Context, strategyScript strategyscript.StrategyScript) (strategyscript.StrategyScript, error) {
				// Which strategy script is meant comes from the path, never from the body.
				assert.Equal(t, uint(7), strategyScript.ID)

				return aStoredStrategyScriptRow(7, strategyScript.Name), nil
			})

		response := fixture.send(http.MethodPut, "/strategy-scripts/7", aStrategyScriptBody)

		require.Equal(t, http.StatusOK, response.Code)
		assert.Contains(t, response.Body.String(), "二十根均線")
	})

	t.Run("answers bad request when the body cannot be read", func(t *testing.T) {
		fixture := newStrategyScriptRouterUnderTest(t)

		response := fixture.send(http.MethodPut, "/strategy-scripts/7", "{ not json")

		assert.Equal(t, http.StatusBadRequest, response.Code)
	})

	t.Run("says the body could not be read rather than blaming its content", func(t *testing.T) {
		fixture := newStrategyScriptRouterUnderTest(t)

		response := fixture.send(http.MethodPut, "/strategy-scripts/7",
			`{"name": 20, "script": "x", "resultType": "float"}`)

		require.Equal(t, http.StatusBadRequest, response.Code)
		assert.Contains(t, response.Body.String(), "name")
		assert.NotContains(t, response.Body.String(), "必須給策略腳本取一個名稱")
	})

	t.Run("answers bad request when the content breaks a rule", func(t *testing.T) {
		fixture := newStrategyScriptRouterUnderTest(t)
		fixture.strategyScriptRepository.EXPECT().
			FindOne(gomock.Any(), uint(7)).Return(aStoredStrategyScriptRow(7, "二十根均線"), nil).AnyTimes()

		response := fixture.send(http.MethodPut, "/strategy-scripts/7",
			`{"name": "", "script": "x", "resultType": "float"}`)

		assert.Equal(t, http.StatusBadRequest, response.Code)
	})

	t.Run("answers not found when no strategy script carries that identifier", func(t *testing.T) {
		fixture := newStrategyScriptRouterUnderTest(t)
		fixture.strategyScriptRepository.EXPECT().
			FindOne(gomock.Any(), uint(7)).Return(strategyscript.StrategyScript{}, strategyscript.ErrStrategyScriptNotFound)

		response := fixture.send(http.MethodPut, "/strategy-scripts/7", aStrategyScriptBody)

		assert.Equal(t, http.StatusNotFound, response.Code)
	})

	t.Run("answers conflict when the new name is already held", func(t *testing.T) {
		fixture := newStrategyScriptRouterUnderTest(t)
		fixture.strategyScriptRepository.EXPECT().
			FindOne(gomock.Any(), uint(7)).Return(aStoredStrategyScriptRow(7, "二十根均線"), nil).AnyTimes()
		fixture.strategyScriptRepository.EXPECT().
			Update(gomock.Any(), gomock.Any()).Return(strategyscript.StrategyScript{}, strategyscript.ErrStrategyScriptNameConflict)

		response := fixture.send(http.MethodPut, "/strategy-scripts/7", aStrategyScriptBody)

		assert.Equal(t, http.StatusConflict, response.Code)
	})
}

func TestStrategyScriptRouterRefusesARewriteWhileTheOwnersRunningBotUsesIt(t *testing.T) {
	// Update is unstubbed, so any write fails the test.
	fixture := newStrategyScriptRouterUnderTest(t)
	fixture.strategyScriptRepository.EXPECT().
		FindOne(gomock.Any(), uint(7)).Return(aStoredStrategyScriptRow(7, "二十根均線"), nil).AnyTimes()
	*fixture.botsUsingScript = []entities.StrategyBot{
		{OwnerID: testsupport.SignedInViewerID, Name: "早盤突破", RunState: string(vo.StrategyBotRunning)},
	}

	response := fixture.send(http.MethodPut, "/strategy-scripts/7", aStrategyScriptBody)

	assert.Equal(t, http.StatusConflict, response.Code)
	assert.Contains(t, response.Body.String(), "這幾台機器人正在用它跑：早盤突破，請先停止它們")
}

func TestStrategyScriptRouterDeleteStrategyScript(t *testing.T) {
	t.Run("answers no content and says nothing more", func(t *testing.T) {
		fixture := newStrategyScriptRouterUnderTest(t)
		fixture.strategyScriptRepository.EXPECT().
			FindOne(gomock.Any(), uint(7)).Return(aStoredStrategyScriptRow(7, "二十根均線"), nil)
		fixture.strategyScriptRepository.EXPECT().Delete(gomock.Any(), uint(7)).Return(nil)

		response := fixture.send(http.MethodDelete, "/strategy-scripts/7", "")

		require.Equal(t, http.StatusNoContent, response.Code)
		assert.Empty(t, response.Body.String())
	})

	t.Run("answers not found when no strategy script carries that identifier", func(t *testing.T) {
		fixture := newStrategyScriptRouterUnderTest(t)
		fixture.strategyScriptRepository.EXPECT().
			FindOne(gomock.Any(), uint(7)).Return(strategyscript.StrategyScript{}, strategyscript.ErrStrategyScriptNotFound)

		response := fixture.send(http.MethodDelete, "/strategy-scripts/7", "")

		assert.Equal(t, http.StatusNotFound, response.Code)
	})

	t.Run("answers bad gateway when storage will not answer", func(t *testing.T) {
		fixture := newStrategyScriptRouterUnderTest(t)
		fixture.strategyScriptRepository.EXPECT().
			FindOne(gomock.Any(), uint(7)).Return(aStoredStrategyScriptRow(7, "二十根均線"), nil)
		fixture.strategyScriptRepository.EXPECT().
			Delete(gomock.Any(), uint(7)).Return(errors.New("connection refused"))

		response := fixture.send(http.MethodDelete, "/strategy-scripts/7", "")

		assert.Equal(t, http.StatusBadGateway, response.Code)
	})
}

// A NUL byte is valid JSON but the database rejects it as a broken encoding, which would surface as 502 for the caller's mistake.
func TestStrategyScriptRouterRefusesTextThatCannotBeStored(t *testing.T) {
	testCases := []struct {
		name string
		body string
	}{
		{
			name: "a name carrying a NUL",
			body: `{"name":"a\u0000b","script":"package main","resultType":"float"}`,
		},
		{
			name: "a script carrying a NUL",
			body: `{"name":"二十根均線","script":"package \u0000main","resultType":"float"}`,
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			// No expectation is set on the repository: nothing may reach storage.
			fixture := newStrategyScriptRouterUnderTest(t)

			recorder := fixture.send(http.MethodPost, "/strategy-scripts", testCase.body)

			assert.Equal(t, http.StatusBadRequest, recorder.Code)
			assert.Contains(t, recorder.Body.String(), "NUL")
		})
	}
}

func TestStrategyScriptRouterCarriesTheKindOfMarketTheScriptEats(t *testing.T) {
	fixture := newStrategyScriptRouterUnderTest(t)
	fixture.strategyScriptRepository.EXPECT().
		Save(gomock.Any(), gomock.Any()).
		DoAndReturn(func(_ context.Context, strategyScript strategyscript.StrategyScript) (strategyscript.StrategyScript, error) {
			assert.Equal(t, "contractKCandle", strategyScript.MarketDataKind)

			stored := aStoredStrategyScriptRow(7, strategyScript.Name)
			stored.MarketDataKind = strategyScript.MarketDataKind

			return stored, nil
		})

	recorder := fixture.send(http.MethodPost, "/strategy-scripts", `{
		"name": "費率反轉",
		"script": "func Calculate(data []indicator.ContractKCandle) map[string]float64 { return nil }",
		"resultType": "float",
		"marketDataKind": "contractKCandle"
	}`)

	require.Equal(t, http.StatusCreated, recorder.Code)
	responseBody := map[string]any{}
	require.NoError(t, json.Unmarshal(recorder.Body.Bytes(), &responseBody))
	assert.Equal(t, "contractKCandle", responseBody["marketDataKind"])
}

// botsAnswering answers every bot lookup with whatever botsUsingScript holds at the time of the call.
func botsAnswering(
	mockController *gomock.Controller, botsUsingScript *[]entities.StrategyBot,
) *mocks.MockIStrategyBotRepository {
	strategyBotRepository := mocks.NewMockIStrategyBotRepository(mockController)
	strategyBotRepository.EXPECT().FindAllByStrategyScript(gomock.Any(), gomock.Any()).
		DoAndReturn(func(context.Context, uint) ([]entities.StrategyBot, error) {
			return *botsUsingScript, nil
		}).AnyTimes()

	return strategyBotRepository
}

// Both refusals come from a rule that several features share. What a caller of the API receives keeps the status and the
// whole body of the feature that was asked.
func TestStrategyScriptRouterRefusesWordForWord(t *testing.T) {
	t.Run("rewriting a spot script as a contract one", func(t *testing.T) {
		fixture := newStrategyScriptRouterUnderTest(t)
		fixture.strategyScriptRepository.EXPECT().FindOne(gomock.Any(), uint(7)).
			Return(aStoredStrategyScriptRow(7, "二十根均線"), nil).AnyTimes()

		response := fixture.send(http.MethodPut, "/strategy-scripts/7",
			strings.Replace(aStrategyScriptBody, "{", `{"marketDataKind": "contractKCandle",`, 1))

		assert.Equal(t, http.StatusBadRequest, response.Code)
		assert.JSONEq(t,
			`{"message": "strategy script validation failed: 行情種類建立後不得更換——這支策略腳本吃的是 K 線；要吃合約行情請另建一支"}`,
			response.Body.String())
	})

	t.Run("a script parameter of an unknown kind", func(t *testing.T) {
		response := newStrategyScriptRouterUnderTest(t).send(http.MethodPost, "/strategy-scripts",
			`{"name": "均線", "script": "package main", "resultType": "float",`+
				` "parameters": [{"name": "period", "kind": "text", "defaultValue": 1}]}`)

		assert.Equal(t, http.StatusBadRequest, response.Code)
		assert.Equal(t,
			`{"message":"strategy script validation failed: strategy script parameter validation failed: 參數種類 \"text\" 不在可宣告的種類之內：lookbackCount、number、boolean、orderFlowPriceStep"}`,
			response.Body.String())
	})
}

// aStoredScriptOfTheViewer is the signed-in viewer's script with the given usage.
func aStoredScriptOfTheViewer(usage string) strategyscript.StrategyScript {
	return strategyscript.StrategyScript{
		ID: 4, OwnerID: testsupport.SignedInViewerID, Name: "均線", Script: "package main", ResultType: "floatList", Usage: usage,
	}
}

func TestStrategyScriptRouterSwitchesUsage(t *testing.T) {
	testCases := []struct {
		name                 string
		tradingStrategyNames []string
		requestBody          string
		expectedStatus       int
		expectedReason       string
		expectedUsage        string
	}{
		{name: "switched when nothing computes with it", tradingStrategyNames: []string{},
			requestBody: `{"usage":"chart"}`, expectedStatus: http.StatusOK, expectedUsage: "chart"},
		{name: "refused with a reason while a trading strategy computes with it",
			tradingStrategyNames: []string{"4H 趨勢"},
			requestBody:          `{"usage":"chart"}`, expectedStatus: http.StatusConflict,
			expectedReason: "strategyScriptUsageInUse"},
		{name: "a usage outside the two is a bad request", tradingStrategyNames: []string{},
			requestBody: `{"usage":"backtest"}`, expectedStatus: http.StatusBadRequest},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := newStrategyScriptRouterUnderTest(t)
			fixture.strategyScriptRepository.EXPECT().FindOne(gomock.Any(), uint(4)).
				Return(aStoredScriptOfTheViewer("calculation"), nil)
			fixture.tradingStrategyRepository.EXPECT().FindNamesByStrategyScript(gomock.Any(), uint(4)).
				Return(testCase.tradingStrategyNames, nil)
			fixture.screeningProfileRepository.EXPECT().FindNamesByStrategyScript(gomock.Any(), uint(4)).
				Return([]string{}, nil)
			fixture.strategyScriptRepository.EXPECT().UpdateUsage(gomock.Any(), uint(4), "chart").
				Return(aStoredScriptOfTheViewer("chart"), nil).MaxTimes(1)

			recorder := fixture.send(http.MethodPut, "/strategy-scripts/4/usage", testCase.requestBody)

			require.Equal(t, testCase.expectedStatus, recorder.Code, recorder.Body.String())
			body := map[string]any{}
			require.NoError(t, json.Unmarshal(recorder.Body.Bytes(), &body))
			if testCase.expectedReason != "" {
				assert.Equal(t, testCase.expectedReason, body["reason"])
			}
			if testCase.expectedUsage != "" {
				assert.Equal(t, testCase.expectedUsage, body["usage"])
			}
		})
	}
}

func TestStrategyScriptRouterRefusesAUsageInARewriteWithAReason(t *testing.T) {
	fixture := newStrategyScriptRouterUnderTest(t)
	fixture.strategyScriptRepository.EXPECT().FindOne(gomock.Any(), uint(4)).
		Return(aStoredScriptOfTheViewer("calculation"), nil).AnyTimes()

	recorder := fixture.send(http.MethodPut, "/strategy-scripts/4",
		`{"name":"均線","script":"package main","resultType":"floatList","usage":"chart"}`)

	require.Equal(t, http.StatusBadRequest, recorder.Code, recorder.Body.String())
	body := map[string]any{}
	require.NoError(t, json.Unmarshal(recorder.Body.Bytes(), &body))
	assert.Equal(t, "strategyScriptUsageNotRewritable", body["reason"])
}

func TestStrategyScriptRouterRefusesAUsageSwitchItCannotRead(t *testing.T) {
	testCases := []struct {
		name   string
		target string
		body   string
	}{
		{name: "an identifier that is not one", target: "/strategy-scripts/abc/usage", body: `{"usage":"chart"}`},
		{name: "a body that is not JSON", target: "/strategy-scripts/4/usage", body: "not json"},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			// Nothing is stubbed: the refusal lands before anything is read.
			fixture := newStrategyScriptRouterUnderTest(t)

			recorder := fixture.send(http.MethodPut, testCase.target, testCase.body)

			assert.Equal(t, http.StatusBadRequest, recorder.Code)
		})
	}
}

func TestStrategyScriptRouterAnswersWithTheUsage(t *testing.T) {
	fixture := newStrategyScriptRouterUnderTest(t)
	fixture.strategyScriptRepository.EXPECT().FindOne(gomock.Any(), uint(4)).
		Return(aStoredScriptOfTheViewer("chart"), nil)
	fixture.strategyScriptRepository.EXPECT().FindAllOwnedBy(gomock.Any(), testsupport.SignedInViewerID).
		Return([]strategyscript.StrategyScript{aStoredScriptOfTheViewer("chart")}, nil)

	readResponse := fixture.send(http.MethodGet, "/strategy-scripts/4", "")
	listResponse := fixture.send(http.MethodGet, "/strategy-scripts", "")

	require.Equal(t, http.StatusOK, readResponse.Code, readResponse.Body.String())
	read := map[string]any{}
	require.NoError(t, json.Unmarshal(readResponse.Body.Bytes(), &read))
	assert.Equal(t, "chart", read["usage"])
	require.Equal(t, http.StatusOK, listResponse.Code, listResponse.Body.String())
	assert.Contains(t, listResponse.Body.String(), `"usage":"chart"`)
}
