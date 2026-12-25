package entities

import (
	"time"

	"github.com/shopspring/decimal"

	"github.com/CodeMachine0121/go-trading/internal/domain/models/dto"
	"github.com/CodeMachine0121/go-trading/internal/utilities/nullabledecimal"
)

// ContractAutoOrder is what one contract round asked to be done with real money, queued in the same transaction as the round and carried out step by step by whichever replica takes it.
// Each finished step is written back before the next begins, so a replica taking over resumes rather than starts again.
type ContractAutoOrder struct {
	ID uint `gorm:"column:id;primaryKey"`
	// StrategyBotID, Symbol and RoundDueAt identify one watched symbol's round, so a round booked twice still queues one order per symbol.
	StrategyBotID uint      `gorm:"column:strategy_bot_id;not null;uniqueIndex:idx_contract_auto_orders_bot_symbol_round,priority:1"`
	Symbol        string    `gorm:"column:symbol;size:64;not null;uniqueIndex:idx_contract_auto_orders_bot_symbol_round,priority:2"`
	RoundDueAt    time.Time `gorm:"column:round_due_at;type:timestamptz;not null;uniqueIndex:idx_contract_auto_orders_bot_symbol_round,priority:3"`
	// RunNumber names the round in the bot's history, so the result can be shown beside it.
	RunNumber   int  `gorm:"column:run_number;not null"`
	OwnerUserID uint `gorm:"column:owner_user_id;not null"`
	// TargetPosition is long, short or flat.
	TargetPosition string `gorm:"column:target_position;size:8;not null"`
	// OpenQuantity is absent when the round had nothing the venue would accept; NoOpenReason then says why.
	OpenQuantity         decimal.NullDecimal `gorm:"column:open_quantity;type:numeric(38,18)"`
	NoOpenReason         string              `gorm:"column:no_open_reason;type:text;not null;default:''"`
	Leverage             decimal.Decimal     `gorm:"column:leverage;type:numeric(38,18);not null;default:0"`
	StopLossPercentage   decimal.Decimal     `gorm:"column:stop_loss_percentage;type:numeric(38,18);not null;default:0"`
	TakeProfitPercentage decimal.Decimal     `gorm:"column:take_profit_percentage;type:numeric(38,18);not null;default:0"`
	// ReferencePrice is the round's reference price; the entry order's limit is worked out from it and EntrySlippageTolerancePercentage, as the bot was set when the round was booked in.
	ReferencePrice                   decimal.NullDecimal `gorm:"column:reference_price;type:numeric(38,18)"`
	EntrySlippageTolerancePercentage decimal.Decimal     `gorm:"column:entry_slippage_tolerance_percentage;type:numeric(38,18);not null;default:0"`
	// EntryFillDeadline is one trigger interval after the round ran; an entry order still working then is cancelled.
	EntryFillDeadline *time.Time `gorm:"column:entry_fill_deadline;type:timestamptz"`

	Status        string    `gorm:"column:status;size:16;not null;index:idx_contract_auto_orders_unsettled"`
	AttemptCount  int       `gorm:"column:attempt_count;not null;default:0"`
	NextAttemptAt time.Time `gorm:"column:next_attempt_at;type:timestamptz;not null"`
	// ClaimedBy and ClaimedUntil say which replica is carrying it out; a claim past its time means that replica died and anyone may resume it.
	ClaimedBy    string     `gorm:"column:claimed_by;size:255;not null;default:''"`
	ClaimedUntil *time.Time `gorm:"column:claimed_until;type:timestamptz"`
	// ExpiresAt is when an order not yet sent stops being worth sending.
	ExpiresAt time.Time `gorm:"column:expires_at;type:timestamptz;not null"`

	// Close* record the step that closed the bot's own position; ClosePositionVanished is a close that found nothing left at the venue.
	CloseDone             bool                `gorm:"column:close_done;not null;default:false"`
	ClosedDirection       string              `gorm:"column:closed_direction;size:8;not null;default:''"`
	ClosedQuantity        decimal.NullDecimal `gorm:"column:closed_quantity;type:numeric(38,18)"`
	CloseAveragePrice     decimal.NullDecimal `gorm:"column:close_average_price;type:numeric(38,18)"`
	ClosePositionVanished bool                `gorm:"column:close_position_vanished;not null;default:false"`
	// Entry* record the limit order that opens the new position while it works; EntryPlacedAt is set once the venue has it.
	EntryPlacedAt         *time.Time          `gorm:"column:entry_placed_at;type:timestamptz"`
	EntryLimitPrice       decimal.NullDecimal `gorm:"column:entry_limit_price;type:numeric(38,18)"`
	EntryExchangeOrderID  string              `gorm:"column:entry_exchange_order_id;size:32;not null;default:''"`
	EntryExecutedQuantity decimal.NullDecimal `gorm:"column:entry_executed_quantity;type:numeric(38,18)"`
	EntryStatus           string              `gorm:"column:entry_status;size:16;not null;default:''"`
	// Open* record the step that opened the new position.
	OpenDone         bool                `gorm:"column:open_done;not null;default:false"`
	OpenedQuantity   decimal.NullDecimal `gorm:"column:opened_quantity;type:numeric(38,18)"`
	OpenAveragePrice decimal.NullDecimal `gorm:"column:open_average_price;type:numeric(38,18)"`
	OpenedAt         *time.Time          `gorm:"column:opened_at;type:timestamptz"`
	// StopLossPrice and TakeProfitPrice are worked out from the fill once the open is done.
	StopLossPrice    decimal.NullDecimal `gorm:"column:stop_loss_price;type:numeric(38,18)"`
	TakeProfitPrice  decimal.NullDecimal `gorm:"column:take_profit_price;type:numeric(38,18)"`
	StopLossPlaced   bool                `gorm:"column:stop_loss_placed;not null;default:false"`
	TakeProfitPlaced bool                `gorm:"column:take_profit_placed;not null;default:false"`
	ProtectionDone   bool                `gorm:"column:protection_done;not null;default:false"`

	// Outcome and Reason are set when the order is settled; ProtectionMissing is a position left without the guard it should have.
	Outcome           string     `gorm:"column:outcome;size:16;not null;default:''"`
	Reason            string     `gorm:"column:reason;type:text;not null;default:''"`
	ProtectionMissing bool       `gorm:"column:protection_missing;not null;default:false"`
	CreatedAt         time.Time  `gorm:"column:created_at;type:timestamptz;not null"`
	SettledAt         *time.Time `gorm:"column:settled_at;type:timestamptz"`
}

func (contractAutoOrder ContractAutoOrder) TableName() string {
	return "ContractAutoOrders"
}

// ToResultDto shows an unsettled order as pending whatever it has done so far, since its result is not yet final.
func (contractAutoOrder ContractAutoOrder) ToResultDto(action string) dto.ContractAutoOrderResultDto {
	resultDto := dto.ContractAutoOrderResultDto{
		Status:                "pending",
		Action:                action,
		ReferencePrice:        nullabledecimal.Pointer(contractAutoOrder.ReferencePrice),
		RequestedQuantity:     nullabledecimal.Pointer(contractAutoOrder.OpenQuantity),
		EntryLimitPrice:       nullabledecimal.Pointer(contractAutoOrder.EntryLimitPrice),
		EntryExecutedQuantity: nullabledecimal.Pointer(contractAutoOrder.EntryExecutedQuantity),
		EntryStatus:           contractAutoOrder.EntryStatus,
		ClosedQuantity:        nullabledecimal.Pointer(contractAutoOrder.ClosedQuantity),
		CloseAveragePrice:     nullabledecimal.Pointer(contractAutoOrder.CloseAveragePrice),
		OpenedQuantity:        nullabledecimal.Pointer(contractAutoOrder.OpenedQuantity),
		OpenAveragePrice:      nullabledecimal.Pointer(contractAutoOrder.OpenAveragePrice),
		StopLossPrice:         nullabledecimal.Pointer(contractAutoOrder.StopLossPrice),
		TakeProfitPrice:       nullabledecimal.Pointer(contractAutoOrder.TakeProfitPrice),
		ProtectionMissing:     contractAutoOrder.ProtectionMissing,
		Reason:                contractAutoOrder.Reason,
	}
	if contractAutoOrder.ReferencePrice.Valid {
		resultDto.EntrySlippageTolerancePercentage = &contractAutoOrder.EntrySlippageTolerancePercentage
	}
	if contractAutoOrder.OpenDone {
		resultDto.OpenedDirection = contractAutoOrder.TargetPosition
	}
	if contractAutoOrder.Outcome != "" {
		resultDto.Status = contractAutoOrder.Outcome
	}

	return resultDto
}
