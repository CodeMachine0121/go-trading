package script

import (
	"bytes"
	"context"
	"encoding/gob"
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"time"

	domaininterface "github.com/CodeMachine0121/go-trading/internal/domain/interface"
	"github.com/CodeMachine0121/go-trading/internal/domain/models/vo"
	"github.com/CodeMachine0121/go-trading/internal/strategyscript"
)

// compartmentGracePeriod is how long past the script's allowance the service waits for a compartment that cannot time itself out.
const compartmentGracePeriod = 5 * time.Second

// outOfMemoryMark is what the Go runtime prints when the memory cap is hit; it is the only way to tell out-of-memory apart from other endings.
const outOfMemoryMark = "out of memory"

// indicatorScriptCompartment runs one request in a child process so a script's crash or memory blow-up ends only the child, which is always killed and reaped.
type indicatorScriptCompartment[Input any] struct {
	isolation IndicatorScriptIsolation
	input     indicatorScriptInput
}

func (indicatorScriptCompartment indicatorScriptCompartment[Input]) execute(
	executionContext context.Context,
	script string,
	resultType strategyscript.IndicatorResultTypeDomain,
	input []Input,
	parameters strategyscript.StrategyScriptParametersDomain,
) (map[string]vo.IndicatorValueVo, error) {
	outcome, runError := indicatorScriptCompartment.run(executionContext, indicatorScriptRequest[Input]{
		Script:     script,
		ResultType: string(resultType.Value()),
		Parameters: parameters.ToDtos(),
		Input:      input,
	}, 1, nil)
	if runError != nil {
		return nil, runError
	}

	return outcome.closing.values(), nil
}

// executeForEachElement runs the whole replay in one compartment so the script is read only once; each bar's values arrive as they are computed, so progress is reported as it happens.
func (indicatorScriptCompartment indicatorScriptCompartment[Input]) executeForEachElement(
	executionContext context.Context,
	script string,
	resultType strategyscript.IndicatorResultTypeDomain,
	input []Input,
	parameters strategyscript.StrategyScriptParametersDomain,
	progress domaininterface.IReplayProgressSink,
) ([]map[string]vo.IndicatorValueVo, error) {
	outcome, runError := indicatorScriptCompartment.run(executionContext, indicatorScriptRequest[Input]{
		Script:         script,
		ResultType:     string(resultType.Value()),
		Parameters:     parameters.ToDtos(),
		ForEachElement: true,
		Input:          input,
	}, len(input), progress)
	if runError != nil {
		return nil, runError
	}
	// A short answer would leave bars without signals, so it fails the replay rather than reaching the replay's indexing.
	if len(outcome.perElementValues) != len(input) {
		return nil, fmt.Errorf("%w: 算式執行失敗：算式隔間交回 %d 根的結果，應有 %d 根",
			strategyscript.ErrIndicatorScriptFailed, len(outcome.perElementValues), len(input))
	}

	return outcome.perElementValues, nil
}

type compartmentOutcome struct {
	perElementValues []map[string]vo.IndicatorValueVo
	closing          indicatorScriptResponse
	readError        error
}

// run starts one compartment; runCount scales the outermost time limit and is the total every element message is measured against.
func (indicatorScriptCompartment indicatorScriptCompartment[Input]) run(
	executionContext context.Context,
	request indicatorScriptRequest[Input],
	runCount int,
	progress domaininterface.IReplayProgressSink,
) (compartmentOutcome, error) {
	if executionContext.Err() != nil {
		return compartmentOutcome{}, fmt.Errorf(
			"%w: 算式已中止，因為發動它的請求已經結束", strategyscript.ErrIndicatorScriptFailed)
	}

	isolation := indicatorScriptCompartment.isolation

	if takeError := isolation.CompartmentSlots.take(
		executionContext, isolation.Workload); takeError != nil {
		return compartmentOutcome{}, takeError
	}
	// Deferred first so the slot is returned only after the child has been reaped on every path.
	defer isolation.CompartmentSlots.release(isolation.Workload)

	// One allowance bounds both the parent's wait and the child's processor time.
	allowance := isolation.ExecutionTimeout*time.Duration(max(runCount, 1)) + compartmentGracePeriod

	command := exec.Command(isolation.WorkerCommand[0], isolation.WorkerCommand[1:]...)
	// An explicit empty environment, since a nil Env would inherit the service's.
	command.Env = append([]string{}, isolation.WorkerEnvironment...)
	var deathNotice bytes.Buffer
	command.Stderr = &deathNotice
	// Bounds how long to wait for output to close after the child ends, in case a leftover descendant holds the pipes.
	command.WaitDelay = time.Second

	requestPipe, requestPipeError := command.StdinPipe()
	answerPipe, answerPipeError := command.StdoutPipe()
	startError := errors.Join(requestPipeError, answerPipeError)
	if startError == nil {
		startError = command.Start()
	}
	if startError != nil {
		return compartmentOutcome{}, fmt.Errorf(
			"%w: 算式執行失敗：算式隔間無法啟動：%w", strategyscript.ErrIndicatorScriptFailed, startError)
	}

	// If the child dies mid-write, the failure is read from its exit rather than from this write.
	go func() {
		defer func() { _ = requestPipe.Close() }()
		encoder := gob.NewEncoder(requestPipe)
		_ = encoder.Encode(indicatorScriptRequestHeader{
			MarketKind:         indicatorScriptCompartment.input.marketKind,
			MemoryLimitBytes:   isolation.MemoryLimitBytes,
			ExecutionTimeout:   isolation.ExecutionTimeout,
			ProcessorTimeLimit: allowance,
		})
		_ = encoder.Encode(request)
	}()

	outcomes := make(chan compartmentOutcome, 1)
	go func() {
		decoder := gob.NewDecoder(answerPipe)
		outcome := compartmentOutcome{perElementValues: make([]map[string]vo.IndicatorValueVo, 0, runCount)}
		for {
			var message indicatorScriptResponse
			if outcome.readError = decoder.Decode(&message); outcome.readError != nil || !message.IsElement {
				outcome.closing = message
				outcomes <- outcome
				return
			}

			outcome.perElementValues = append(outcome.perElementValues, message.ElementValues.toIndicatorValues())
			if progress != nil {
				progress.ReplayAdvanced(len(outcome.perElementValues), runCount)
			}
		}
	}()

	outermostLimit := time.NewTimer(allowance)
	defer outermostLimit.Stop()

	select {
	case <-executionContext.Done():
		_ = command.Process.Kill()
		_ = command.Wait()
		return compartmentOutcome{}, fmt.Errorf(
			"%w: 算式已中止，因為發動它的請求已經結束", strategyscript.ErrIndicatorScriptFailed)
	case <-outermostLimit.C:
		_ = command.Process.Kill()
		_ = command.Wait()
		return compartmentOutcome{}, fmt.Errorf(
			"%w: 算式在 %s 內未能算完，已中止", strategyscript.ErrIndicatorScriptFailed, isolation.ExecutionTimeout)
	case outcome := <-outcomes:
		_ = command.Wait()
		if outcome.readError == nil {
			return outcome, outcome.closing.failure()
		}
		if strings.Contains(deathNotice.String(), outOfMemoryMark) {
			return compartmentOutcome{}, fmt.Errorf(
				"%w: 算式超出記憶體上限（%dMB），已中止",
				strategyscript.ErrIndicatorScriptFailed, isolation.MemoryLimitBytes/(1<<20))
		}

		return compartmentOutcome{}, fmt.Errorf(
			"%w: 算式執行失敗：算式隔間意外結束", strategyscript.ErrIndicatorScriptFailed)
	}
}
