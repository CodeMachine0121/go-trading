package controller_test

import (
	"net/http"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"go.uber.org/mock/gomock"

	"github.com/CodeMachine0121/go-trading/internal/infrastructure/script"
)

// The failure is the real one of a compartment whose program is missing, so what it carries inside is real too.
func TestCalculateIndicatorAnswersAScriptThatCouldNotRunAsUnprocessable(t *testing.T) {
	missingWorker := filepath.Join(t.TempDir(), "missing-worker")
	fixture := newIndicatorRouterUnderTest(t)
	fixture.expectTwoUsableCandles()
	fixture.indicatorScriptProxy.EXPECT().
		Execute(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).
		DoAndReturn(script.NewYaegiIndicatorScriptProxy(script.IndicatorScriptIsolation{
			WorkerCommand:    []string{missingWorker},
			ExecutionTimeout: time.Second,
			CompartmentSlots: script.NewIndicatorScriptCompartmentSlots(1, 0),
		}).Execute)

	recorder := fixture.post(indicatorBody)

	assert.Equal(t, http.StatusUnprocessableEntity, recorder.Code)
	assert.JSONEq(t, `{"message":"indicator script failed: 算式執行失敗：算式隔間無法啟動：fork/exec `+missingWorker+
		`: no such file or directory"}`, recorder.Body.String())
}
