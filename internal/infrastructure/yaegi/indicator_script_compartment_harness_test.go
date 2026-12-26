package yaegi

import (
	"encoding/gob"
	"os"
	"testing"
	"time"
)

// workerRoleVariable makes the test binary act as a compartment worker, as the server binary does in production.
const workerRoleVariable = "GO_TRADING_TEST_INDICATOR_SCRIPT_WORKER"

// shortAnswerRoleVariable makes the test binary answer a replay with one bar's values whatever it is sent, as a broken worker would.
const shortAnswerRoleVariable = "GO_TRADING_TEST_SHORT_ANSWER_WORKER"

// shortAnswerMessage carries only the field that marks a per-bar message; gob matches it by name.
type shortAnswerMessage struct {
	IsElement bool
}

// testMemoryLimitBytes matches the shipped cap.
const testMemoryLimitBytes = 512 << 20

func TestMain(m *testing.M) {
	if os.Getenv(workerRoleVariable) == "1" {
		os.Exit(NewIndicatorScriptWorker().Serve(os.Stdin, os.Stdout))
	}
	if os.Getenv(shortAnswerRoleVariable) == "1" {
		encoder := gob.NewEncoder(os.Stdout)
		_ = encoder.Encode(shortAnswerMessage{IsElement: true})
		_ = encoder.Encode(shortAnswerMessage{})
		os.Exit(0)
	}

	os.Exit(m.Run())
}

// isolationWith runs compartments as this test binary with the shipped cap, left uncapped under the race detector whose shadow memory would trip it.
func isolationWith(executionTimeout time.Duration) IndicatorScriptIsolation {
	memoryLimitBytes := int64(testMemoryLimitBytes)
	if raceDetectorOn {
		memoryLimitBytes = 0
	}

	return IndicatorScriptIsolation{
		WorkerCommand:     []string{os.Args[0]},
		WorkerEnvironment: []string{workerRoleVariable + "=1"},
		ExecutionTimeout:  executionTimeout,
		MemoryLimitBytes:  memoryLimitBytes,
		// Roomy enough that only the concurrency tests, which bring their own, ever wait.
		CompartmentSlots: NewIndicatorScriptCompartmentSlots(16, 0),
	}
}

func spotIndicatorScriptProxy(executionTimeout time.Duration) *YaegiIndicatorScriptProxy {
	return NewYaegiIndicatorScriptProxy(isolationWith(executionTimeout))
}

func contractIndicatorScriptProxy(executionTimeout time.Duration) *YaegiContractIndicatorScriptProxy {
	return NewYaegiContractIndicatorScriptProxy(isolationWith(executionTimeout))
}
