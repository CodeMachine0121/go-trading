package position

import (
	"fmt"
	"strings"
)

// declarableContractTradingModes is in the order offered back when a declaration is not recognised.
var declarableContractTradingModes = []ContractTradingModeVo{
	ContractTradingModeLongShort,
	ContractTradingModeLongOnly,
	ContractTradingModeShortOnly,
}

// ContractTradingModeDomain decides what a signal asks a contract account to hold; spot is refused rather than read as long only.
type ContractTradingModeDomain struct {
	value ContractTradingModeVo
}

// NewContractTradingModeDomain defaults a blank declaration to long-short and matches case-insensitively.
func NewContractTradingModeDomain(declared string) (ContractTradingModeDomain, error) {
	normalizedDeclaration := strings.TrimSpace(declared)
	if normalizedDeclaration == "" {
		return ContractTradingModeDomain{value: ContractTradingModeLongShort}, nil
	}

	for _, declarableMode := range declarableContractTradingModes {
		if strings.EqualFold(string(declarableMode), normalizedDeclaration) {
			return ContractTradingModeDomain{value: declarableMode}, nil
		}
	}

	declarableSpellings := make([]string, 0, len(declarableContractTradingModes))
	for _, declarableMode := range declarableContractTradingModes {
		declarableSpellings = append(declarableSpellings, string(declarableMode))
	}

	return ContractTradingModeDomain{}, fmt.Errorf(
		"合約的交易模式只能是 %s 其中之一（多空反手、只做多、只做空）",
		strings.Join(declarableSpellings, "、"))
}

// NewContractTradingModeDomainFacing is the one translation from the directions something faces to a trading mode: long alone is long only, short alone is short only, both, or neither said, is long-short.
func NewContractTradingModeDomainFacing(facesLong bool, facesShort bool) ContractTradingModeDomain {
	switch {
	case facesLong && !facesShort:
		return ContractTradingModeDomain{value: ContractTradingModeLongOnly}
	case facesShort && !facesLong:
		return ContractTradingModeDomain{value: ContractTradingModeShortOnly}
	default:
		return ContractTradingModeDomain{value: ContractTradingModeLongShort}
	}
}

func (contractTradingModeDomain ContractTradingModeDomain) Value() ContractTradingModeVo {
	return contractTradingModeDomain.value
}

// TargetFor maps a signal to a target position, going flat when the mode cannot face the signal's direction.
func (contractTradingModeDomain ContractTradingModeDomain) TargetFor(
	signal SignalDomain,
) TargetPositionVo {
	switch signal.Value() {
	case SignalBuy:
		if contractTradingModeDomain.value == ContractTradingModeShortOnly {
			return TargetPositionFlat
		}

		return TargetPositionLong
	case SignalSell:
		if contractTradingModeDomain.value == ContractTradingModeLongOnly {
			return TargetPositionFlat
		}

		return TargetPositionShort
	}

	return TargetPositionUnchanged
}
