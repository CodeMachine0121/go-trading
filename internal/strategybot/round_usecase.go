package strategybot

import (
	"context"
	"log"
	"sync"
	"time"

	"github.com/CodeMachine0121/go-trading/internal/contractkcandle"
	"github.com/CodeMachine0121/go-trading/internal/contractmarketdata"
	"github.com/CodeMachine0121/go-trading/internal/indicator"
	"github.com/CodeMachine0121/go-trading/internal/kcandle"
	"github.com/CodeMachine0121/go-trading/internal/strategyscript"
	"github.com/CodeMachine0121/go-trading/internal/tradingstrategy"
)

// strategyBotRecordTimeout is separate from the round's deadline so booking a round in
// never inherits time the round has already spent.
const strategyBotRecordTimeout = 15 * time.Second

// StrategyBotRunApplication is the only thing that runs due rounds.
type StrategyBotRunApplication struct {
	accessUseCase  *StrategyBotAccessUseCase
	bookingUseCase *StrategyBotRoundBookingUseCase
	roundPlayer    roundPlayer
	// replicaName is who this replica's round claims say is running the bot.
	replicaName         string
	maxConcurrentRounds int
	roundTimeout        time.Duration
}

func NewStrategyBotRunApplication(
	accessUseCase *StrategyBotAccessUseCase,
	bookingUseCase *StrategyBotRoundBookingUseCase,
	tradingStrategyUseCase *tradingstrategy.TradingStrategyUseCase,
	strategyScriptAccessUseCase *strategyscript.StrategyScriptAccessUseCase,
	spotIndicatorCalculationUseCase *indicator.SpotIndicatorCalculationUseCase,
	contractIndicatorCalculationUseCase *indicator.ContractIndicatorCalculationUseCase,
	kCandleUseCase *kcandle.KCandleUseCase,
	kCandleContractUseCase *contractkcandle.KCandleContractUseCase,
	contractTradingSymbolReader IContractTradingSymbolReader,
	contractMaintenanceMarginTierRepository contractmarketdata.IContractMaintenanceMarginTierRepository,
	contractFundingRateSettlementRepository contractmarketdata.IContractFundingRateSettlementRepository,
	journalLinkOfferer IJournalLinkOfferer,
	now func() time.Time,
	replicaName string,
	maxConcurrentRounds int,
	roundTimeout time.Duration,
	orderFlowPreparationAllowance time.Duration,
) *StrategyBotRunApplication {
	return &StrategyBotRunApplication{
		accessUseCase:       accessUseCase,
		bookingUseCase:      bookingUseCase,
		replicaName:         replicaName,
		maxConcurrentRounds: maxConcurrentRounds,
		roundTimeout:        roundTimeout,
		roundPlayer: roundPlayer{
			tradingStrategyUseCase:      tradingStrategyUseCase,
			strategyScriptAccessUseCase: strategyScriptAccessUseCase,
			watchedSymbolRoundPlayer: watchedSymbolRoundPlayer{
				kCandleUseCase:         kCandleUseCase,
				kCandleContractUseCase: kCandleContractUseCase,
				now:                    now,
				signalReader: signalReader{
					spotIndicatorCalculationUseCase:     spotIndicatorCalculationUseCase,
					contractIndicatorCalculationUseCase: contractIndicatorCalculationUseCase,
					now:                                 now,
					orderFlowPreparationAllowance:       orderFlowPreparationAllowance,
				},
				positionSuggester: positionSuggester{
					contractTradingSymbolReader:             contractTradingSymbolReader,
					contractMaintenanceMarginTierRepository: contractMaintenanceMarginTierRepository,
					contractFundingRateSettlementRepository: contractFundingRateSettlementRepository,
					journalLinkOfferer:                      journalLinkOfferer,
				},
			},
		},
	}
}

// RunDueRounds runs one round per due bot concurrently and reports how many ran; the read
// caps the batch, and one bot failing never stops the others.
func (strategyBotRunApplication *StrategyBotRunApplication) RunDueRounds(
	executionContext context.Context,
) (int, error) {
	// Claimed rather than just read, so no other replica runs these bots until this one is done with them.
	dueBots, claimError := strategyBotRunApplication.bookingUseCase.ClaimDueStrategyBots(
		executionContext, strategyBotRunApplication.maxConcurrentRounds,
		strategyBotRunApplication.replicaName, strategyBotRunApplication.roundClaimDuration())
	if claimError != nil {
		return 0, claimError
	}

	// A full batch means some due bots wait for the next scan, which is otherwise invisible.
	if len(dueBots) == strategyBotRunApplication.maxConcurrentRounds {
		log.Printf(
			"strategy bot scan filled its batch of %d; some due bots wait for the next scan",
			strategyBotRunApplication.maxConcurrentRounds)
	}

	waitGroup := sync.WaitGroup{}
	roundsRun := 0
	roundsRunMutex := sync.Mutex{}

	for index := range dueBots {
		botDto := dueBots[index]

		waitGroup.Add(1)

		go func() {
			defer waitGroup.Done()

			roundContext, endRound := context.WithTimeout(
				executionContext, NewStrategyBotRoundDomain(botDto).Deadline(strategyBotRunApplication.roundTimeout))
			defer endRound()

			strategyBotRunApplication.runOneRound(executionContext, roundContext, botDto)

			roundsRunMutex.Lock()
			defer roundsRunMutex.Unlock()
			roundsRun++
		}()
	}

	waitGroup.Wait()

	return roundsRun, nil
}

// RunRoundNow runs this person's bot through exactly the same path as a scheduled round,
// including when the bot is stopped, so it can be used to test what the bot would do.
func (strategyBotRunApplication *StrategyBotRunApplication) RunRoundNow(
	executionContext context.Context, viewerID uint, id uint,
) (StrategyBotDto, error) {
	// Read as this person so somebody else's bot answers "not found".
	botDto, findError := strategyBotRunApplication.accessUseCase.GetStrategyBot(
		executionContext, viewerID, id)
	if findError != nil {
		return StrategyBotDto{}, findError
	}

	// Shares the scan's claim so a hand-pressed and a scheduled round are never in flight together, on any replica.
	if claimError := strategyBotRunApplication.bookingUseCase.ClaimStrategyBot(
		executionContext, id, strategyBotRunApplication.replicaName,
		strategyBotRunApplication.roundClaimDuration()); claimError != nil {
		return StrategyBotDto{}, claimError
	}

	roundContext, endRound := context.WithTimeout(
		executionContext, NewStrategyBotRoundDomain(botDto).Deadline(strategyBotRunApplication.roundTimeout))
	defer endRound()

	strategyBotRunApplication.runOneRound(executionContext, roundContext, botDto)

	return strategyBotRunApplication.accessUseCase.GetStrategyBot(
		executionContext, viewerID, id)
}

// runOneRound works out the round's outcome and then always books it in, because a round
// that records nothing leaves its bot due forever.
func (strategyBotRunApplication *StrategyBotRunApplication) runOneRound(
	scanContext context.Context, roundContext context.Context, botDto StrategyBotDto,
) {
	outcomeDto := strategyBotRunApplication.roundPlayer.play(roundContext, botDto)

	// Its own deadline, not the round's and not the caller's: a slow round or a hand-pressed request
	// the caller gave up on must not cancel the one write that books the round and frees its claim.
	recordContext, endRecord := context.WithTimeout(
		context.WithoutCancel(scanContext), strategyBotRecordTimeout)
	defer endRecord()

	// The round's message and any halt notice are queued in the same write, so nothing is said here.
	_, recordError := strategyBotRunApplication.bookingUseCase.RecordRound(
		recordContext, botDto.ID, botDto.NextRunAt, strategyBotRunApplication.replicaName, outcomeDto)
	if recordError == nil {
		return
	}
	log.Printf("strategy bot %d: could not record its round: %v", botDto.ID, recordError)

	// The release rolled back with the booking; freed on its own so the bot is not kept from every replica until the claim runs out.
	if releaseError := strategyBotRunApplication.bookingUseCase.ReleaseStrategyBotClaim(
		recordContext, botDto.ID, strategyBotRunApplication.replicaName); releaseError != nil {
		log.Printf("strategy bot %d: could not free its claim: %v", botDto.ID, releaseError)
	}
}

// roundClaimDuration outlasts the longest a round may take plus booking it in, so a live round's claim never lapses.
func (strategyBotRunApplication *StrategyBotRunApplication) roundClaimDuration() time.Duration {
	return strategyBotRunApplication.roundTimeout + strategyBotRecordTimeout
}
