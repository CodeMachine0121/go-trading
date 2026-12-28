package symbolscreening

// SymbolScreeningRunRequest takes the symbols as pasted, separated by commas.
type SymbolScreeningRunRequest struct {
	ProfileID uint   `json:"profileId"`
	Symbols   string `json:"symbols"`
}

func (s SymbolScreeningRunRequest) ToSubmissionDto() SymbolScreeningRunSubmissionDto {
	return SymbolScreeningRunSubmissionDto{ProfileID: s.ProfileID, SymbolList: s.Symbols}
}
