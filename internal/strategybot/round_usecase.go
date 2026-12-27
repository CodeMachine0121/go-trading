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

// StrategyBotRoundUseCase is the only thing that runs due rounds.
type StrategyBotRoundUseCase struct {
	accessUseCase  *StrategyBotAccessUseCase
	bookingUseCase *StrategyBotRoundBookingUseCase
	roundPlayer    roundPlayer
	// replicaName is who this replica's round claims say is running the bot.
	replicaName         string
	maxConcurrentRounds int
	roundTimeout        time.Duration
}

func NewStrategyBotRoundUseCase(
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
) *StrategyBotRoundUseCase {
	return &StrategyBotRoundUseCase{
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
func (roundUseCase *StrategyBotRoundUseCase) RunDueRounds(
	executionContext context.Context,
) (int, error) {
	// Claimed rather than just read, so no other replica runs these bots until this one is done with them.
	dueBots, claimError := roundUseCase.bookingUseCase.ClaimDueStrategyBots(
		executionContext, roundUseCase.maxConcurrentRounds,
		roundUseCase.replicaName, roundUseCase.roundClaimDuration())
	if claimError != nil {
		return 0, claimError
	}

	// A full batch means some due bots wait for the next scan, which is otherwise invisible.
	if len(dueBots) == roundUseCase.maxConcurrentRounds {
		log.Printf(
			"strategy bot scan filled its batch of %d; some due bots wait for the next scan",
			roundUseCase.maxConcurrentRounds)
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
				executionContext, NewStrategyBotRoundDomain(botDto).Deadline(roundUseCase.roundTimeout))
			defer endRound()

			roundUseCase.runOneRound(executionContext, roundContext, botDto)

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
func (roundUseCase *StrategyBotRoundUseCase) RunRoundNow(
	executionContext context.Context, viewerID uint, id uint,
) (StrategyBotDto, error) {
	// Read as this person so somebody else's bot answers "not found".
	botDto, findError := roundUseCase.accessUseCase.GetStrategyBot(
		executionContext, viewerID, id)
	if findError != nil {
		return StrategyBotDto{}, findError
	}

	// Shares the scan's claim so a hand-pressed and a scheduled round are never in flight together, on any replica.
	if claimError := roundUseCase.bookingUseCase.ClaimStrategyBot(
		executionContext, id, roundUseCase.replicaName,
		roundUseCase.roundClaimDuration()); claimError != nil {
		return StrategyBotDto{}, claimError
	}

	roundContext, endRound := context.WithTimeout(
		executionContext, NewStrategyBotRoundDomain(botDto).Deadline(roundUseCase.roundTimeout))
	defer endRound()

	roundUseCase.runOneRound(executionContext, roundContext, botDto)

	return roundUseCase.accessUseCase.GetStrategyBot(
		executionContext, viewerID, id)
}

// runOneRound works out the round's outcome and then always books it in, because a round
// that records nothing leaves its bot due forever.
func (roundUseCase *StrategyBotRoundUseCase) runOneRound(
	scanContext context.Context, roundContext context.Context, botDto StrategyBotDto,
) {
	outcomeDto := roundUseCase.roundPlayer.play(roundContext, botDto)

	// Its own deadline, not the round's and not the caller's: a slow round or a hand-pressed request
	// the caller gave up on must not cancel the one write that books the round and frees its claim.
	recordContext, endRecord := context.WithTimeout(
		context.WithoutCancel(scanContext), strategyBotRecordTimeout)
	defer endRecord()

	// The round's message and any halt notice are queued in the same write, so nothing is said here.
	_, recordError := roundUseCase.bookingUseCase.RecordRound(
		recordContext, botDto.ID, botDto.NextRunAt, roundUseCase.replicaName, outcomeDto)
	if recordError == nil {
		return
	}
	log.Printf("strategy bot %d: could not record its round: %v", botDto.ID, recordError)

	// The release rolled back with the booking; freed on its own so the bot is not kept from every replica until the claim runs out.
	if releaseError := roundUseCase.bookingUseCase.ReleaseStrategyBotClaim(
		recordContext, botDto.ID, roundUseCase.replicaName); releaseError != nil {
		log.Printf("strategy bot %d: could not free its claim: %v", botDto.ID, releaseError)
	}
}

// roundClaimDuration outlasts the longest a round may take plus booking it in, so a live round's claim never lapses.
func (roundUseCase *StrategyBotRoundUseCase) roundClaimDuration() time.Duration {
	return roundUseCase.roundTimeout + strategyBotRecordTimeout
}
