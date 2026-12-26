package models

import (
	"github.com/CodeMachine0121/go-trading/internal/symbolscreening"
)

// SymbolScreeningRunRequest takes the symbols as pasted, separated by commas.
type SymbolScreeningRunRequest struct {
	ProfileID uint   `json:"profileId"`
	Symbols   string `json:"symbols"`
}

func (request SymbolScreeningRunRequest) ToSubmissionDto() symbolscreening.SymbolScreeningRunSubmissionDto {
	return symbolscreening.SymbolScreeningRunSubmissionDto{ProfileID: request.ProfileID, SymbolList: request.Symbols}
}
