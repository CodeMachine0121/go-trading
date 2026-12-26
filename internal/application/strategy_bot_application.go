package application

import (
	"context"
	"log"

	"github.com/CodeMachine0121/go-trading/internal/binancetradingkey"
	"github.com/CodeMachine0121/go-trading/internal/domain/service"
	"github.com/CodeMachine0121/go-trading/internal/pendingmessage"
	"github.com/CodeMachine0121/go-trading/internal/strategybot"
	"github.com/CodeMachine0121/go-trading/internal/telegramdelivery"
	"github.com/CodeMachine0121/go-trading/internal/tradingstrategy"
)

// StrategyBotApplication joins the bot, trading strategy, delivery, trading key and pending message services for the bot's own use cases.
type StrategyBotApplication struct {
	strategyBotService       *service.StrategyBotService
	tradingStrategyService   *tradingstrategy.TradingStrategyService
	telegramDeliveryService  *telegramdelivery.TelegramDeliveryService
	binanceTradingKeyService *binancetradingkey.BinanceTradingKeyService
	pendingMessageService    *pendingmessage.PendingMessageService
}

func NewStrategyBotApplication(
	strategyBotService *service.StrategyBotService,
	tradingStrategyService *tradingstrategy.TradingStrategyService,
	telegramDeliveryService *telegramdelivery.TelegramDeliveryService,
	binanceTradingKeyService *binancetradingkey.BinanceTradingKeyService,
	pendingMessageService *pendingmessage.PendingMessageService,
) *StrategyBotApplication {
	return &StrategyBotApplication{
		strategyBotService:       strategyBotService,
		tradingStrategyService:   tradingStrategyService,
		telegramDeliveryService:  telegramDeliveryService,
		binanceTradingKeyService: binanceTradingKeyService,
		pendingMessageService:    pendingMessageService,
	}
}

func (strategyBotApplication *StrategyBotApplication) CreateStrategyBot(
	executionContext context.Context, viewerID uint, writeDto strategybot.StrategyBotWriteDto,
) (strategybot.StrategyBotDto, error) {
	writeDto.OwnerID = viewerID

	followedTradingStrategy, readError := strategyBotApplication.readFollowedTradingStrategy(
		executionContext, viewerID, writeDto.TradingStrategyID)
	if readError != nil {
		return strategybot.StrategyBotDto{}, readError
	}

	return strategyBotApplication.strategyBotService.CreateStrategyBot(
		executionContext, writeDto, followedTradingStrategy)
}

func (strategyBotApplication *StrategyBotApplication) UpdateStrategyBot(
	executionContext context.Context, viewerID uint, writeDto strategybot.StrategyBotWriteDto,
) (strategybot.StrategyBotDto, error) {
	followedTradingStrategy, readError := strategyBotApplication.readFollowedTradingStrategy(
		executionContext, viewerID, writeDto.TradingStrategyID)
	if readError != nil {
		return strategybot.StrategyBotDto{}, readError
	}

	return strategyBotApplication.strategyBotService.UpdateStrategyBot(
		executionContext, viewerID, writeDto, followedTradingStrategy)
}

func (strategyBotApplication *StrategyBotApplication) ListStrategyBots(
	executionContext context.Context, viewerID uint, marketDataKind string,
) ([]strategybot.StrategyBotDto, error) {
	return strategyBotApplication.strategyBotService.ListStrategyBots(
		executionContext, viewerID, marketDataKind)
}

func (strategyBotApplication *StrategyBotApplication) GetStrategyBot(
	executionContext context.Context, viewerID uint, id uint,
) (strategybot.StrategyBotDto, error) {
	return strategyBotApplication.strategyBotService.GetStrategyBot(executionContext, viewerID, id)
}

func (strategyBotApplication *StrategyBotApplication) DeleteStrategyBot(
	executionContext context.Context, viewerID uint, id uint,
) error {
	return strategyBotApplication.strategyBotService.DeleteStrategyBot(
		executionContext, viewerID, id)
}

func (strategyBotApplication *StrategyBotApplication) StartStrategyBot(
	executionContext context.Context, viewerID uint, id uint,
) (strategybot.StrategyBotDto, error) {
	deliverySetting, deliveryError := strategyBotApplication.telegramDeliveryService.GetDeliverySetting(
		executionContext, viewerID)
	if deliveryError != nil {
		return strategybot.StrategyBotDto{}, deliveryError
	}

	startedBot, justStarted, startError := strategyBotApplication.strategyBotService.StartStrategyBot(
		executionContext, viewerID, id, deliverySetting.Configured)
	if startError != nil {
		return strategybot.StrategyBotDto{}, startError
	}

	if justStarted {
		strategyBotApplication.announce(
			executionContext, startedBot,
			strategyBotApplication.strategyBotService.WriteStartedMessage(startedBot))
	}

	return startedBot, nil
}

func (strategyBotApplication *StrategyBotApplication) StopStrategyBot(
	executionContext context.Context, viewerID uint, id uint,
) (strategybot.StrategyBotDto, error) {
	stoppedBot, justStopped, stopError := strategyBotApplication.strategyBotService.StopStrategyBot(
		executionContext, viewerID, id)
	if stopError != nil {
		return strategybot.StrategyBotDto{}, stopError
	}

	if justStopped {
		strategyBotApplication.announce(
			executionContext, stoppedBot,
			strategyBotApplication.strategyBotService.WriteStoppedMessage(stoppedBot))
	}

	return stoppedBot, nil
}

func (strategyBotApplication *StrategyBotApplication) EnableAutoOrder(
	executionContext context.Context, viewerID uint, id uint,
) (strategybot.StrategyBotDto, error) {
	binanceTradingKeyStatus, statusError := strategyBotApplication.binanceTradingKeyService.
		GetTradingKeyStatus(executionContext, viewerID)
	if statusError != nil {
		return strategybot.StrategyBotDto{}, statusError
	}

	return strategyBotApplication.strategyBotService.EnableAutoOrder(
		executionContext, viewerID, id, binanceTradingKeyStatus)
}

func (strategyBotApplication *StrategyBotApplication) DisableAutoOrder(
	executionContext context.Context, viewerID uint, id uint,
) (strategybot.StrategyBotDto, error) {
	return strategyBotApplication.strategyBotService.DisableAutoOrder(executionContext, viewerID, id)
}

func (strategyBotApplication *StrategyBotApplication) ListRunRecords(
	executionContext context.Context, viewerID uint, id uint, symbol string,
) ([]strategybot.StrategyBotRunRecordDto, error) {
	return strategyBotApplication.strategyBotService.ListRunRecords(
		executionContext, viewerID, id, symbol)
}

// announce queues a bot notification and only logs a failure, since the action it reports has already happened.
func (strategyBotApplication *StrategyBotApplication) announce(
	executionContext context.Context, botDto strategybot.StrategyBotDto, message string,
) {
	if enqueueError := strategyBotApplication.pendingMessageService.EnqueueLifecycleMessage(
		executionContext, botDto.ID, botDto.OwnerID, message); enqueueError != nil {
		log.Printf("strategy bot %d: could not queue its notification: %v", botDto.ID, enqueueError)
	}
}

// readFollowedTradingStrategy fails for someone else's strategy with the same error as a missing one, so the field can't probe other users' strategies; naming nothing passes here.
func (strategyBotApplication *StrategyBotApplication) readFollowedTradingStrategy(
	executionContext context.Context, viewerID uint, tradingStrategyID uint,
) (tradingstrategy.TradingStrategyDto, error) {
	if tradingStrategyID == 0 {
		return tradingstrategy.TradingStrategyDto{}, nil
	}

	return strategyBotApplication.tradingStrategyService.GetTradingStrategy(
		executionContext, viewerID, tradingStrategyID)
}
