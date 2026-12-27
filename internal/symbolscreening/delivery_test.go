package symbolscreening

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	"github.com/CodeMachine0121/go-trading/internal/contractkcandle"
	"github.com/CodeMachine0121/go-trading/internal/contractmarketdata"
	"github.com/CodeMachine0121/go-trading/internal/market"
	"github.com/CodeMachine0121/go-trading/internal/strategyscript"
	"github.com/CodeMachine0121/go-trading/internal/testsupport"
	"github.com/CodeMachine0121/go-trading/internal/tradingsymbol"
)

type screeningRouterUnderTest struct {
	engine             *gin.Engine
	profileRepository  *MockSymbolScreeningProfileRepository
	runRepository      *MockSymbolScreeningRunRepository
	strategyScriptRepo *strategyscript.MockStrategyScriptRepository
}

func newScreeningRouterUnderTest(t *testing.T) screeningRouterUnderTest {
	gin.SetMode(gin.TestMode)
	mockController := gomock.NewController(t)
	now := func() time.Time { return time.Date(2026, 10, 19, 10, 0, 0, 0, time.UTC) }
	transactionRepository := NewMockTransactionRepository(t)
	transactionRepository.EXPECT().Atomically(mock.Anything, mock.Anything).
		RunAndReturn(func(executionContext context.Context, work func(context.Context) error) error {
			return work(executionContext)
		}).Maybe()
	underTest := screeningRouterUnderTest{
		profileRepository:  NewMockSymbolScreeningProfileRepository(t),
		runRepository:      NewMockSymbolScreeningRunRepository(t),
		strategyScriptRepo: strategyscript.NewMockStrategyScriptRepository(t),
	}
	candidateRepository := NewMockSymbolScreeningCandidateRepository(t)
	candidateRepository.EXPECT().FindByRun(mock.Anything, mock.Anything).Return([]SymbolScreeningCandidate{
		{Position: 1, Symbol: "LINKUSDT", Status: "passed"},
	}, nil).Maybe()
	candidateRepository.EXPECT().CancelUnfinished(mock.Anything, mock.Anything).Return(nil).Maybe()
	marketDataUseCase := NewSymbolScreeningMarketDataUseCase(
		NewMockSymbolScreeningKCandleRepository(t),
		NewMockSymbolScreeningFundingRateSettlementRepository(t),
		contractkcandle.NewMockContractMarketDataProxy(mockController), tradingsymbol.NewMockContractSymbolLookupProxy(mockController),
		contractmarketdata.NewMockContractFundingRateProxy(mockController), contractmarketdata.NewMockContractMaintenanceMarginTierProxy(mockController),
		now)
	profileUseCase := NewSymbolScreeningProfileUseCase(underTest.profileRepository, underTest.runRepository,
		strategyscript.NewStrategyScriptAccessUseCase(underTest.strategyScriptRepo,
			strategyscript.NewMockPublishedStrategyScriptRepository(t)))
	screeningHandler := NewSymbolScreeningHandler(profileUseCase,
		NewSymbolScreeningRunUseCase(underTest.runRepository, candidateRepository, transactionRepository,
			now, testsupport.NeverSleeps(t), profileUseCase, marketDataUseCase, nil, SymbolScreeningRunSettingsDto{
				ReplicaName: "replica-a", MaximumCandidateCount: 20, TimeAllowance: 2 * time.Hour,
				RunRetention: 90 * 24 * time.Hour, MarketDataRetention: 30 * 24 * time.Hour,
			}))

	door := testsupport.DoorOpenFor(t, testsupport.SignedInViewerID)
	engine := gin.New()
	engine.GET("/symbol-screening-profiles", door, screeningHandler.ListProfiles)
	engine.POST("/symbol-screening-profiles", door, screeningHandler.CreateProfile)
	engine.GET("/symbol-screening-profiles/:id", door, screeningHandler.GetProfile)
	engine.PUT("/symbol-screening-profiles/:id", door, screeningHandler.UpdateProfile)
	engine.DELETE("/symbol-screening-profiles/:id", door, screeningHandler.DeleteProfile)
	engine.POST("/symbol-screening-runs", door, screeningHandler.SubmitRun)
	engine.GET("/symbol-screening-runs", door, screeningHandler.ListRuns)
	engine.GET("/symbol-screening-runs/:id", door, screeningHandler.GetRun)
	engine.POST("/symbol-screening-runs/:id/cancel", door, screeningHandler.CancelRun)
	underTest.engine = engine

	return underTest
}

func (underTest screeningRouterUnderTest) send(method string, target string, body string) *httptest.ResponseRecorder {
	request := httptest.NewRequest(method, target, strings.NewReader(body))
	request.Header.Set("Authorization", testsupport.SignedInProof)
	request.Header.Set("Content-Type", "application/json")
	recorder := httptest.NewRecorder()
	underTest.engine.ServeHTTP(recorder, request)

	return recorder
}

func (underTest screeningRouterUnderTest) theProfileAndScriptAreMine() {
	underTest.strategyScriptRepo.EXPECT().FindOne(mock.Anything, uint(108)).Return(strategyscript.StrategyScript{
		ID: 108, OwnerID: testsupport.SignedInViewerID, Script: "the script", ResultType: "signal",
		MarketDataKind: string(market.MarketDataKindContractKCandle),
	}, nil).Maybe()
	underTest.profileRepository.EXPECT().FindOneOwned(mock.Anything, testsupport.SignedInViewerID, uint(4)).
		Return(SymbolScreeningProfile{
			ID: 4, OwnerID: testsupport.SignedInViewerID, Name: "趨勢 V3", StrategyScriptID: 108, AggregationInterval: "4h",
			ParameterValues: []strategyscript.StrategyScriptParameterValueDto{}, TradingMode: "longOnly",
			Leverage: decimal.NewFromInt(1), HistoryDays: 730, SegmentCount: 3, MinimumTradeCount: 6,
		}, true, nil).Maybe()
	underTest.profileRepository.EXPECT().ExistsName(mock.Anything, mock.Anything, mock.Anything, mock.Anything).
		Return(false, nil).Maybe()
}

func TestSubmitSymbolScreeningRunEndpoint(t *testing.T) {
	t.Run("an accepted run answers 202 while it waits in the queue", func(t *testing.T) {
		underTest := newScreeningRouterUnderTest(t)
		underTest.theProfileAndScriptAreMine()
		underTest.runRepository.EXPECT().CountActiveByOwner(mock.Anything, testsupport.SignedInViewerID).Return(0, nil).Once()
		underTest.runRepository.EXPECT().Save(mock.Anything, mock.Anything).
			RunAndReturn(func(_ context.Context, run SymbolScreeningRun) (SymbolScreeningRun, error) {
				run.ID = 9
				return run, nil
			}).Once()

		recorder := underTest.send(http.MethodPost, "/symbol-screening-runs", `{"profileId":4,"symbols":"xrpusdt,linkusdt"}`)

		require.Equal(t, http.StatusAccepted, recorder.Code)
		assert.Contains(t, recorder.Body.String(), `"status":"queued"`)
		assert.Contains(t, recorder.Body.String(), `"candidateCount":2`)
	})

	t.Run("a run of mine already waiting answers 429", func(t *testing.T) {
		underTest := newScreeningRouterUnderTest(t)
		underTest.theProfileAndScriptAreMine()
		underTest.runRepository.EXPECT().CountActiveByOwner(mock.Anything, testsupport.SignedInViewerID).Return(1, nil).Once()

		recorder := underTest.send(http.MethodPost, "/symbol-screening-runs", `{"profileId":4,"symbols":"XRPUSDT"}`)

		require.Equal(t, http.StatusTooManyRequests, recorder.Code)
		assert.JSONEq(t, `{"message":"你已經有一筆篩選在排隊或進行中，等它結束再送"}`, recorder.Body.String())
	})

	t.Run("an unreadable list answers 400 naming the symbol", func(t *testing.T) {
		underTest := newScreeningRouterUnderTest(t)
		underTest.theProfileAndScriptAreMine()

		recorder := underTest.send(http.MethodPost, "/symbol-screening-runs", `{"profileId":4,"symbols":"BTC-USDT"}`)

		require.Equal(t, http.StatusBadRequest, recorder.Code)
		assert.Contains(t, recorder.Body.String(), "BTC-USDT 只能有英文字母與數字")
	})
}

func TestSymbolScreeningRunEndpoints(t *testing.T) {
	t.Run("an identifier that is not a positive whole number answers 400", func(t *testing.T) {
		recorder := newScreeningRouterUnderTest(t).send(http.MethodGet, "/symbol-screening-runs/abc", "")

		assert.Equal(t, http.StatusBadRequest, recorder.Code)
	})

	t.Run("someone else's run answers 404", func(t *testing.T) {
		underTest := newScreeningRouterUnderTest(t)
		underTest.runRepository.EXPECT().FindOneOwned(mock.Anything, testsupport.SignedInViewerID, uint(70)).
			Return(SymbolScreeningRun{}, false, nil).Once()

		recorder := underTest.send(http.MethodGet, "/symbol-screening-runs/70", "")

		assert.Equal(t, http.StatusNotFound, recorder.Code)
	})

	t.Run("cancelling an ended run answers 409", func(t *testing.T) {
		underTest := newScreeningRouterUnderTest(t)
		underTest.runRepository.EXPECT().FindOneOwned(mock.Anything, testsupport.SignedInViewerID, uint(9)).
			Return(SymbolScreeningRun{ID: 9, OwnerID: testsupport.SignedInViewerID, Status: "succeeded"}, true, nil).Once()

		recorder := underTest.send(http.MethodPost, "/symbol-screening-runs/9/cancel", "")

		require.Equal(t, http.StatusConflict, recorder.Code)
		assert.JSONEq(t, `{"message":"這筆篩選已經結束，不能取消"}`, recorder.Body.String())
	})
}

func TestSymbolScreeningProfileEndpoints(t *testing.T) {
	t.Run("a new profile answers 201", func(t *testing.T) {
		underTest := newScreeningRouterUnderTest(t)
		underTest.theProfileAndScriptAreMine()
		underTest.profileRepository.EXPECT().Save(mock.Anything, mock.Anything).
			RunAndReturn(func(_ context.Context, profile SymbolScreeningProfile) (SymbolScreeningProfile, error) {
				profile.ID = 5
				return profile, nil
			}).Once()

		recorder := underTest.send(http.MethodPost, "/symbol-screening-profiles",
			`{"name":"趨勢 V3","strategyScriptId":108,"aggregationInterval":"4h"}`)

		require.Equal(t, http.StatusCreated, recorder.Code)
		assert.Contains(t, recorder.Body.String(), `"historyDays":730`)
	})

	t.Run("a fifteen-minute interval answers 400 with why", func(t *testing.T) {
		recorder := newScreeningRouterUnderTest(t).send(http.MethodPost, "/symbol-screening-profiles",
			`{"name":"太細","strategyScriptId":108,"aggregationInterval":"15m"}`)

		require.Equal(t, http.StatusBadRequest, recorder.Code)
		assert.Contains(t, recorder.Body.String(), "看盤間隔只能是每 4 小時或每天")
	})

	t.Run("a profile a waiting run uses answers 409 on delete", func(t *testing.T) {
		underTest := newScreeningRouterUnderTest(t)
		underTest.theProfileAndScriptAreMine()
		underTest.runRepository.EXPECT().CountActiveByProfile(mock.Anything, uint(4)).Return(1, nil).Once()

		recorder := underTest.send(http.MethodDelete, "/symbol-screening-profiles/4", "")

		require.Equal(t, http.StatusConflict, recorder.Code)
		assert.JSONEq(t, `{"message":"有篩選正在使用這份設定，等它結束再刪除"}`, recorder.Body.String())
	})

	t.Run("an unreadable body answers 400", func(t *testing.T) {
		recorder := newScreeningRouterUnderTest(t).send(http.MethodPost, "/symbol-screening-profiles", `{not json`)

		assert.Equal(t, http.StatusBadRequest, recorder.Code)
	})
}

func TestSymbolScreeningEndpointsAnswerWhatTheyRead(t *testing.T) {
	testCases := []struct {
		name           string
		method         string
		target         string
		body           string
		arrange        func(underTest screeningRouterUnderTest)
		expectedCode   int
		expectedInBody string
	}{
		{name: "my profiles", method: http.MethodGet, target: "/symbol-screening-profiles",
			arrange: func(underTest screeningRouterUnderTest) {
				underTest.profileRepository.EXPECT().FindAllByOwner(mock.Anything, testsupport.SignedInViewerID).
					Return([]SymbolScreeningProfile{{ID: 4, Name: "趨勢 V3"}}, nil).Once()
			}, expectedCode: http.StatusOK, expectedInBody: `"name":"趨勢 V3"`},
		{name: "one of my profiles", method: http.MethodGet, target: "/symbol-screening-profiles/4",
			arrange:      func(underTest screeningRouterUnderTest) { underTest.theProfileAndScriptAreMine() },
			expectedCode: http.StatusOK, expectedInBody: `"historyDays":730`},
		{name: "a profile with an unreadable identifier", method: http.MethodGet, target: "/symbol-screening-profiles/0",
			arrange: func(screeningRouterUnderTest) {}, expectedCode: http.StatusBadRequest},
		{name: "changing my profile", method: http.MethodPut, target: "/symbol-screening-profiles/4",
			body: `{"name":"趨勢 V3","strategyScriptId":108,"aggregationInterval":"1d","historyDays":365}`,
			arrange: func(underTest screeningRouterUnderTest) {
				underTest.theProfileAndScriptAreMine()
				underTest.profileRepository.EXPECT().Save(mock.Anything, mock.Anything).
					RunAndReturn(func(_ context.Context, profile SymbolScreeningProfile) (SymbolScreeningProfile, error) {
						return profile, nil
					}).Once()
			}, expectedCode: http.StatusOK, expectedInBody: `"historyDays":365`},
		{name: "a knob the script does not declare", method: http.MethodPost, target: "/symbol-screening-profiles",
			body:         `{"name":"多旋鈕","strategyScriptId":108,"aggregationInterval":"4h","parameterValues":[{"name":"不存在","value":3}]}`,
			arrange:      func(underTest screeningRouterUnderTest) { underTest.theProfileAndScriptAreMine() },
			expectedCode: http.StatusBadRequest, expectedInBody: "不存在"},
		{name: "changing with an unreadable body", method: http.MethodPut, target: "/symbol-screening-profiles/4",
			body: `{nope`, arrange: func(screeningRouterUnderTest) {}, expectedCode: http.StatusBadRequest},
		{name: "changing a profile with an unreadable identifier", method: http.MethodPut,
			target: "/symbol-screening-profiles/x", body: `{}`, arrange: func(screeningRouterUnderTest) {},
			expectedCode: http.StatusBadRequest},
		{name: "deleting my profile", method: http.MethodDelete, target: "/symbol-screening-profiles/4",
			arrange: func(underTest screeningRouterUnderTest) {
				underTest.theProfileAndScriptAreMine()
				underTest.runRepository.EXPECT().CountActiveByProfile(mock.Anything, uint(4)).Return(0, nil).Once()
				underTest.profileRepository.EXPECT().DeleteOwned(mock.Anything, testsupport.SignedInViewerID, uint(4)).Return(nil).Once()
			}, expectedCode: http.StatusNoContent},
		{name: "deleting with an unreadable identifier", method: http.MethodDelete, target: "/symbol-screening-profiles/x",
			arrange: func(screeningRouterUnderTest) {}, expectedCode: http.StatusBadRequest},
		{name: "my runs", method: http.MethodGet, target: "/symbol-screening-runs?status=queued&limit=5",
			arrange: func(underTest screeningRouterUnderTest) {
				underTest.runRepository.EXPECT().FindPageByOwner(mock.Anything, testsupport.SignedInViewerID,
					SymbolScreeningRunListQueryDto{Status: "queued", Limit: 5}).
					Return([]SymbolScreeningRun{{ID: 9, Status: "queued"}}, int64(1), nil).Once()
			}, expectedCode: http.StatusOK, expectedInBody: `"totalCount":1`},
		{name: "one of my runs with its candidates", method: http.MethodGet, target: "/symbol-screening-runs/9",
			arrange: func(underTest screeningRouterUnderTest) {
				underTest.runRepository.EXPECT().FindOneOwned(mock.Anything, testsupport.SignedInViewerID, uint(9)).
					Return(SymbolScreeningRun{ID: 9, Status: "succeeded"}, true, nil).Once()
			}, expectedCode: http.StatusOK, expectedInBody: `"symbol":"LINKUSDT"`},
		{name: "cancelling my queued run", method: http.MethodPost, target: "/symbol-screening-runs/9/cancel",
			arrange: func(underTest screeningRouterUnderTest) {
				underTest.runRepository.EXPECT().FindOneOwned(mock.Anything, testsupport.SignedInViewerID, uint(9)).
					Return(SymbolScreeningRun{ID: 9, OwnerID: testsupport.SignedInViewerID, Status: "queued"}, true, nil).Once()
				underTest.runRepository.EXPECT().CancelIfActive(mock.Anything, mock.Anything).Return(true, nil).Once()
			}, expectedCode: http.StatusOK, expectedInBody: `"status":"cancelled"`},
		{name: "cancelling with an unreadable identifier", method: http.MethodPost, target: "/symbol-screening-runs/x/cancel",
			arrange: func(screeningRouterUnderTest) {}, expectedCode: http.StatusBadRequest},
		{name: "submitting an unreadable body", method: http.MethodPost, target: "/symbol-screening-runs", body: `[`,
			arrange: func(screeningRouterUnderTest) {}, expectedCode: http.StatusBadRequest},
		{name: "a profile naming a script I cannot use", method: http.MethodPost, target: "/symbol-screening-profiles",
			body: `{"name":"別人的","strategyScriptId":40,"aggregationInterval":"4h"}`,
			arrange: func(underTest screeningRouterUnderTest) {
				underTest.strategyScriptRepo.EXPECT().FindOne(mock.Anything, uint(40)).
					Return(strategyscript.StrategyScript{ID: 40, OwnerID: 99}, nil).Once()
			}, expectedCode: http.StatusNotFound, expectedInBody: "找不到這支策略腳本"},
		{name: "a broken store answers 502", method: http.MethodGet, target: "/symbol-screening-profiles",
			arrange: func(underTest screeningRouterUnderTest) {
				underTest.profileRepository.EXPECT().FindAllByOwner(mock.Anything, testsupport.SignedInViewerID).
					Return(nil, errors.New("storage unavailable")).Once()
			}, expectedCode: http.StatusBadGateway},
		{name: "a broken store answers 502 for runs too", method: http.MethodGet, target: "/symbol-screening-runs",
			arrange: func(underTest screeningRouterUnderTest) {
				underTest.runRepository.EXPECT().FindPageByOwner(mock.Anything, mock.Anything, mock.Anything).
					Return(nil, int64(0), errors.New("storage unavailable")).Once()
			}, expectedCode: http.StatusBadGateway},
		{name: "a broken store while reading a profile", method: http.MethodGet, target: "/symbol-screening-profiles/5",
			arrange: func(underTest screeningRouterUnderTest) {
				underTest.profileRepository.EXPECT().FindOneOwned(mock.Anything, mock.Anything, uint(5)).
					Return(SymbolScreeningProfile{}, false, errors.New("storage unavailable")).Once()
			}, expectedCode: http.StatusBadGateway},
		{name: "a broken store while changing a profile", method: http.MethodPut, target: "/symbol-screening-profiles/5",
			body: `{"name":"x","strategyScriptId":108,"aggregationInterval":"4h"}`,
			arrange: func(underTest screeningRouterUnderTest) {
				underTest.profileRepository.EXPECT().FindOneOwned(mock.Anything, mock.Anything, uint(5)).
					Return(SymbolScreeningProfile{}, false, errors.New("storage unavailable")).Once()
			}, expectedCode: http.StatusBadGateway},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			underTest := newScreeningRouterUnderTest(t)
			testCase.arrange(underTest)

			recorder := underTest.send(testCase.method, testCase.target, testCase.body)

			require.Equal(t, testCase.expectedCode, recorder.Code)
			assert.Contains(t, recorder.Body.String(), testCase.expectedInBody)
		})
	}
}
