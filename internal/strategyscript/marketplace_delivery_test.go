package strategyscript_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"github.com/CodeMachine0121/go-trading/internal/strategyscript"
	"github.com/CodeMachine0121/go-trading/internal/testsupport"
)

var marketplaceRouterNow = time.Date(2026, 9, 10, 8, 0, 0, 0, time.UTC)

type marketplaceRouterUnderTest struct {
	engine                            *gin.Engine
	strategyScriptRepository          *strategyscript.MockStrategyScriptRepository
	publishedStrategyScriptRepository *strategyscript.MockPublishedStrategyScriptRepository
}

func newMarketplaceRouterUnderTest(t *testing.T) marketplaceRouterUnderTest {
	gin.SetMode(gin.TestMode)
	strategyScriptRepository := strategyscript.NewMockStrategyScriptRepository(t)
	publishedStrategyScriptRepository := strategyscript.NewMockPublishedStrategyScriptRepository(t)
	now := func() time.Time { return marketplaceRouterNow }

	marketplaceHandler := strategyscript.NewStrategyScriptMarketplaceHandler(
		strategyscript.NewStrategyScriptMarketplaceUseCase(
			strategyScriptRepository, publishedStrategyScriptRepository, now))

	engine := gin.New()
	requiresSignIn := testsupport.DoorOpenFor(t, testsupport.SignedInViewerID)
	engine.POST("/strategy-scripts/:id/publication", requiresSignIn, marketplaceHandler.Publish)
	engine.DELETE("/strategy-scripts/:id/publication", requiresSignIn, marketplaceHandler.Withdraw)
	engine.GET("/marketplace/strategy-scripts", requiresSignIn, marketplaceHandler.Browse)
	engine.POST("/marketplace/strategy-scripts/:id/adoption", requiresSignIn, marketplaceHandler.Adopt)

	return marketplaceRouterUnderTest{
		engine:                            engine,
		strategyScriptRepository:          strategyScriptRepository,
		publishedStrategyScriptRepository: publishedStrategyScriptRepository,
	}
}

func (m marketplaceRouterUnderTest) send(method string, target string) *httptest.ResponseRecorder {
	request := httptest.NewRequest(method, target, nil)
	request.Header.Set("Authorization", testsupport.SignedInProof)
	recorder := httptest.NewRecorder()
	m.engine.ServeHTTP(recorder, request)

	return recorder
}

func (m marketplaceRouterUnderTest) sendUnproven(method string, target string) *httptest.ResponseRecorder {
	request := httptest.NewRequest(method, target, nil)
	recorder := httptest.NewRecorder()
	m.engine.ServeHTTP(recorder, request)

	return recorder
}

func TestStrategyScriptMarketplaceHandler_MarketplaceRouterPublishStrategyScript(t *testing.T) {
	t.Run("answers no content and says nothing more", func(t *testing.T) {
		fixture := newMarketplaceRouterUnderTest(t)
		fixture.strategyScriptRepository.EXPECT().
			FindByID(mock.Anything, uint(7)).Return(aStoredStrategyScriptRow(7, "二十根均線"), nil).Once()
		fixture.publishedStrategyScriptRepository.EXPECT().
			Publish(mock.Anything, uint(7), marketplaceRouterNow).Return(nil).Once()

		response := fixture.send(http.MethodPost, "/strategy-scripts/7/publication")

		assert.Equal(t, http.StatusNoContent, response.Code)
		assert.Empty(t, response.Body.String())
	})

	t.Run("answers not found for somebody else's strategy script", func(t *testing.T) {
		fixture := newMarketplaceRouterUnderTest(t)
		strangersStrategyScript := aStoredStrategyScriptRow(7, "別人的")
		strangersStrategyScript.OwnerID = testsupport.SignedInViewerID + 1
		fixture.strategyScriptRepository.EXPECT().FindByID(mock.Anything, uint(7)).Return(strangersStrategyScript, nil).Once()

		response := fixture.send(http.MethodPost, "/strategy-scripts/7/publication")

		assert.Equal(t, http.StatusNotFound, response.Code)
	})

	t.Run("answers bad request for an identifier that is not one", func(t *testing.T) {
		fixture := newMarketplaceRouterUnderTest(t)

		response := fixture.send(http.MethodPost, "/strategy-scripts/0/publication")

		assert.Equal(t, http.StatusBadRequest, response.Code)
	})

	t.Run("turns away a request carrying no proof of identity", func(t *testing.T) {
		fixture := newMarketplaceRouterUnderTest(t)

		response := fixture.sendUnproven(http.MethodPost, "/strategy-scripts/7/publication")

		assert.Equal(t, http.StatusUnauthorized, response.Code)
	})
}

func TestStrategyScriptMarketplaceHandler_MarketplaceRouterWithdrawStrategyScript(t *testing.T) {
	t.Run("answers no content", func(t *testing.T) {
		fixture := newMarketplaceRouterUnderTest(t)
		fixture.strategyScriptRepository.EXPECT().
			FindByID(mock.Anything, uint(7)).Return(aStoredStrategyScriptRow(7, "二十根均線"), nil).Once()
		fixture.publishedStrategyScriptRepository.EXPECT().Withdraw(mock.Anything, uint(7)).Return(nil).Once()

		response := fixture.send(http.MethodDelete, "/strategy-scripts/7/publication")

		assert.Equal(t, http.StatusNoContent, response.Code)
	})

	t.Run("answers not found for somebody else's strategy script", func(t *testing.T) {
		fixture := newMarketplaceRouterUnderTest(t)
		strangersStrategyScript := aStoredStrategyScriptRow(7, "別人的")
		strangersStrategyScript.OwnerID = testsupport.SignedInViewerID + 1
		fixture.strategyScriptRepository.EXPECT().FindByID(mock.Anything, uint(7)).Return(strangersStrategyScript, nil).Once()

		response := fixture.send(http.MethodDelete, "/strategy-scripts/7/publication")

		assert.Equal(t, http.StatusNotFound, response.Code)
	})
}

func TestStrategyScriptMarketplaceHandler_MarketplaceRouterBrowseMarketplace(t *testing.T) {
	t.Run("answers with what is out there and never an algorithm", func(t *testing.T) {
		fixture := newMarketplaceRouterUnderTest(t)
		fixture.strategyScriptRepository.EXPECT().ListPublished(mock.Anything).
			Return([]strategyscript.PublishedStrategyScript{aPublishedStrategyScriptRow(3, "別人的")}, nil).Once()

		response := fixture.send(http.MethodGet, "/marketplace/strategy-scripts")

		require.Equal(t, http.StatusOK, response.Code)
		publishedStrategyScriptDtos := make([]strategyscript.PublishedStrategyScriptDto, 0)
		require.NoError(t, json.Unmarshal(response.Body.Bytes(), &publishedStrategyScriptDtos))
		require.Len(t, publishedStrategyScriptDtos, 1)
		assert.Equal(t, "別人的", publishedStrategyScriptDtos[0].Name)
		assert.Equal(t, "someone@example.com", publishedStrategyScriptDtos[0].PublisherEmail)
		assert.NotContains(t, response.Body.String(), "func Calculate")
		assert.NotContains(t, response.Body.String(), `"script"`)
	})

	t.Run("answers with an empty collection rather than nothing at all", func(t *testing.T) {
		fixture := newMarketplaceRouterUnderTest(t)
		fixture.strategyScriptRepository.EXPECT().ListPublished(mock.Anything).
			Return([]strategyscript.PublishedStrategyScript{}, nil).Once()

		response := fixture.send(http.MethodGet, "/marketplace/strategy-scripts")

		require.Equal(t, http.StatusOK, response.Code)
		assert.JSONEq(t, "[]", response.Body.String())
	})

	t.Run("reports a storage failure as this system's own", func(t *testing.T) {
		fixture := newMarketplaceRouterUnderTest(t)
		fixture.strategyScriptRepository.EXPECT().ListPublished(mock.Anything).
			Return(nil, errors.New("connection refused")).Once()

		response := fixture.send(http.MethodGet, "/marketplace/strategy-scripts")

		assert.Equal(t, http.StatusInternalServerError, response.Code)
	})
}

// aStrangersPublishedStrategyScriptRow is somebody else's script on the marketplace.
func aStrangersPublishedStrategyScriptRow() strategyscript.StrategyScript {
	strangersStrategyScript := aStoredStrategyScriptRow(7, "別人的")
	strangersStrategyScript.OwnerID = testsupport.SignedInViewerID + 1
	strangersStrategyScript.Publication = &strategyscript.PublishedStrategyScript{StrategyScriptID: 7, PublishedAt: marketplaceRouterNow}

	return strangersStrategyScript
}

func TestStrategyScriptMarketplaceHandler_MarketplaceRouterAdoption(t *testing.T) {
	t.Run("adopting copies it and answers no content", func(t *testing.T) {
		fixture := newMarketplaceRouterUnderTest(t)
		fixture.strategyScriptRepository.EXPECT().FindByID(mock.Anything, uint(7)).
			Return(aStrangersPublishedStrategyScriptRow(), nil).Once()
		fixture.strategyScriptRepository.EXPECT().Save(mock.Anything, mock.Anything).
			RunAndReturn(func(_ context.Context, copied strategyscript.StrategyScript) (strategyscript.StrategyScript, error) {
				assert.Equal(t, testsupport.SignedInViewerID, copied.OwnerID)
				assert.True(t, copied.IsAdoptedFromMarketplace)

				return copied, nil
			}).Once()

		response := fixture.send(http.MethodPost, "/marketplace/strategy-scripts/7/adoption")

		assert.Equal(t, http.StatusNoContent, response.Code)
	})

	t.Run("adopting something not on the marketplace answers not found", func(t *testing.T) {
		fixture := newMarketplaceRouterUnderTest(t)
		unpublished := aStrangersPublishedStrategyScriptRow()
		unpublished.Publication = nil
		fixture.strategyScriptRepository.EXPECT().FindByID(mock.Anything, uint(7)).Return(unpublished, nil).Once()

		response := fixture.send(http.MethodPost, "/marketplace/strategy-scripts/7/adoption")

		assert.Equal(t, http.StatusNotFound, response.Code)
	})

	t.Run("adopting under a name already held answers conflict", func(t *testing.T) {
		fixture := newMarketplaceRouterUnderTest(t)
		fixture.strategyScriptRepository.EXPECT().FindByID(mock.Anything, uint(7)).
			Return(aStrangersPublishedStrategyScriptRow(), nil).Once()
		fixture.strategyScriptRepository.EXPECT().Save(mock.Anything, mock.Anything).
			Return(strategyscript.StrategyScript{}, strategyscript.ErrStrategyScriptNameConflict).Once()

		response := fixture.send(http.MethodPost, "/marketplace/strategy-scripts/7/adoption")

		assert.Equal(t, http.StatusConflict, response.Code)
	})

	t.Run("turns away a request carrying no proof of identity", func(t *testing.T) {
		fixture := newMarketplaceRouterUnderTest(t)

		response := fixture.sendUnproven(http.MethodPost, "/marketplace/strategy-scripts/7/adoption")

		assert.Equal(t, http.StatusUnauthorized, response.Code)
	})
}

func TestStrategyScriptMarketplaceHandler_MarketplaceRouterRefusesAnIdentifierThatIsNotOne(t *testing.T) {
	// Every path naming a script parses it the same way, so all reject the same nonsense before any storage access.
	testCases := []struct {
		name   string
		method string
		target string
	}{
		{name: "withdrawing", method: http.MethodDelete, target: "/strategy-scripts/nought/publication"},
		{name: "adopting", method: http.MethodPost, target: "/marketplace/strategy-scripts/0/adoption"},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			// Nothing is stubbed: nothing may reach storage.
			fixture := newMarketplaceRouterUnderTest(t)

			response := fixture.send(testCase.method, testCase.target)

			assert.Equal(t, http.StatusBadRequest, response.Code)
		})
	}
}
