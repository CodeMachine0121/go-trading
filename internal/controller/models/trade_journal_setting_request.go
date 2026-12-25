package models

import (
	"github.com/CodeMachine0121/go-trading/internal/domain/models/dto"
	"github.com/CodeMachine0121/go-trading/internal/utilities/submitteddecimal"
)

// TradeJournalSettingRequest rates are percentages; null clears a rate.
type TradeJournalSettingRequest struct {
	MakerFeeRate submitteddecimal.OptionalSubmittedDecimalVo `json:"makerFeeRate"`
	TakerFeeRate submitteddecimal.OptionalSubmittedDecimalVo `json:"takerFeeRate"`
}

func (settingRequest TradeJournalSettingRequest) ToWriteDto() dto.TradeJournalSettingWriteDto {
	return dto.TradeJournalSettingWriteDto{
		MakerFeeRate: settingRequest.MakerFeeRate.ToNullDecimal(),
		TakerFeeRate: settingRequest.TakerFeeRate.ToNullDecimal(),
	}
}

type TradeTagRequest struct {
	Kind string `json:"kind"`
	Name string `json:"name"`
}

func (tagRequest TradeTagRequest) ToWriteDto() dto.TradeTagWriteDto {
	return dto.TradeTagWriteDto{Kind: tagRequest.Kind, Name: tagRequest.Name}
}

type TradeTagRenameRequest struct {
	Name string `json:"name"`
}
