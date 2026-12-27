package autoorder

import (
	"context"
	"log"
	"sync"
	"sync/atomic"
	"time"

	"github.com/CodeMachine0121/go-trading/internal/binancetradingkey"
	"github.com/CodeMachine0121/go-trading/internal/pendingmessage"
	"github.com/CodeMachine0121/go-trading/internal/tradingsymbol"
)

// contractAutoOrderReadLimit bounds one look at the queue; each bot contributes only its oldest order.
const contractAutoOrderReadLimit = 200

// ContractAutoOrderUseCase carries out queued auto orders, each step at most once at the venue; every replica runs it, and the queue makes sure each order is held by one at a time.
type ContractAutoOrderUseCase struct {
	contractAutoOrderRepository IContractAutoOrderRepository
	contractOrderProxy          IContractOrderProxy
	tradingKeyVerificationProxy binancetradingkey.ITradingKeyVerificationProxy
	now                         func() time.Time
	replicaName                 string
	// executionTimeout is how long a replica holds an order it is carrying out; past it, another replica resumes it.
	executionTimeout        time.Duration
	maxConcurrentExecutions int
	runPreparer             orderRunPreparer
	progressWriter          contractAutoOrderProgressWriter
}

func NewContractAutoOrderUseCase(
	contractAutoOrderRepository IContractAutoOrderRepository,
	autoOrderBotReader IAutoOrderBotReader,
	strategyBotPositionRecorder IStrategyBotPositionRecorder,
	strategyBotAutoOrderDisabler IStrategyBotAutoOrderDisabler,
	binanceTradingKeyRepository binancetradingkey.IBinanceTradingKeyRepository,
	contractTradingSymbolRepository tradingsymbol.IContractTradingSymbolRepository,
	pendingMessageRepository pendingmessage.IPendingMessageRepository,
	transactionRepository ITransactionRepository,
	secretSealProxy binancetradingkey.ISecretSealProxy,
	contractOrderProxy IContractOrderProxy,
	tradingKeyVerificationProxy binancetradingkey.ITradingKeyVerificationProxy,
	now func() time.Time,
	replicaName string,
	executionTimeout time.Duration,
	maxConcurrentExecutions int,
) *ContractAutoOrderUseCase {
	return &ContractAutoOrderUseCase{
		contractAutoOrderRepository: contractAutoOrderRepository,
		contractOrderProxy:          contractOrderProxy,
		tradingKeyVerificationProxy: tradingKeyVerificationProxy,
		now:                         now,
		replicaName:                 replicaName,
		executionTimeout:            executionTimeout,
		maxConcurrentExecutions:     max(maxConcurrentExecutions, 1),
		runPreparer: orderRunPreparer{
			autoOrderBotReader:              autoOrderBotReader,
			contractTradingSymbolRepository: contractTradingSymbolRepository,
			binanceTradingKeyRepository:     binanceTradingKeyRepository,
			secretSealProxy:                 secretSealProxy,
		},
		progressWriter: contractAutoOrderProgressWriter{
			contractAutoOrderRepository:  contractAutoOrderRepository,
			strategyBotPositionRecorder:  strategyBotPositionRecorder,
			strategyBotAutoOrderDisabler: strategyBotAutoOrderDisabler,
			pendingMessageRepository:     pendingMessageRepository,
			transactionRepository:        transactionRepository,
			now:                          now,
			replicaName:                  replicaName,
			writeTimeout:                 executionTimeout,
		},
	}
}

// ExecuteDueAutoOrders carries out each bot's oldest due order and reports how many it settled.
// A failure on one order is logged and left for its claim to run out, so it never stops the others.
func (contractAutoOrderUseCase *ContractAutoOrderUseCase) ExecuteDueAutoOrders(
	executionContext context.Context,
) (int, error) {
	candidates, findError := contractAutoOrderUseCase.contractAutoOrderRepository.FindDispatchCandidates(
		executionContext, contractAutoOrderReadLimit)
	if findError != nil {
		return 0, findError
	}

	lookedAt := contractAutoOrderUseCase.now()
	settledCount := atomic.Int64{}
	waitGroup := sync.WaitGroup{}
	executionSlots := make(chan struct{}, contractAutoOrderUseCase.maxConcurrentExecutions)

	for _, candidate := range candidates {
		order := NewContractAutoOrderDomain(candidate)
		if !order.IsDispatchableAt(lookedAt) {
			continue
		}

		waitGroup.Add(1)
		executionSlots <- struct{}{}

		go func() {
			defer waitGroup.Done()
			defer func() { <-executionSlots }()

			run := &orderRun{useCase: contractAutoOrderUseCase, order: order}
			settled, executeError := run.carryOut(executionContext)
			if executeError != nil {
				log.Printf("contract auto order %d stopped for now: %v", order.ID(), executeError)

				return
			}
			if settled {
				settledCount.Add(1)
			}
		}()
	}

	waitGroup.Wait()

	return int(settledCount.Load()), nil
}
