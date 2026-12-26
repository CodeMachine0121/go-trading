package models

import (
	"github.com/CodeMachine0121/go-trading/internal/tradejournal"
	"github.com/CodeMachine0121/go-trading/internal/utilities/submitteddecimal"
)

// TradeJournalSettingRequest rates are percentages; null clears a rate.
type TradeJournalSettingRequest struct {
	MakerFeeRate submitteddecimal.OptionalSubmittedDecimalVo `json:"makerFeeRate"`
	TakerFeeRate submitteddecimal.OptionalSubmittedDecimalVo `json:"takerFeeRate"`
}

func (settingRequest TradeJournalSettingRequest) ToWriteDto() tradejournal.TradeJournalSettingWriteDto {
	return tradejournal.TradeJournalSettingWriteDto{
		MakerFeeRate: settingRequest.MakerFeeRate.ToNullDecimal(),
		TakerFeeRate: settingRequest.TakerFeeRate.ToNullDecimal(),
	}
}

type TradeTagRequest struct {
	Kind string `json:"kind"`
	Name string `json:"name"`
}

func (tagRequest TradeTagRequest) ToWriteDto() tradejournal.TradeTagWriteDto {
	return tradejournal.TradeTagWriteDto{Kind: tagRequest.Kind, Name: tagRequest.Name}
}

type TradeTagRenameRequest struct {
	Name string `json:"name"`
}
