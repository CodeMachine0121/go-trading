package strategyscript

import (
	"errors"
	"fmt"
	"strings"

	"github.com/CodeMachine0121/go-trading/internal/market"
)

// RunSubjectDomain is exactly one of a saved strategy script the caller named or an algorithm they supplied, never both and never neither.
type RunSubjectDomain struct {
	strategyScriptID uint
	ownScript        string
	resultType       string
	parameters       []StrategyScriptParameterWriteDto
}

// NewRunSubjectDomain takes the result type and parameters here because they belong to a supplied algorithm; a named script's own are used instead.
func NewRunSubjectDomain(
	strategyScriptID uint,
	ownScript string,
	resultType string,
	parameters []StrategyScriptParameterWriteDto,
) (RunSubjectDomain, error) {
	namesAStrategyScript := strategyScriptID != 0
	carriesAnAlgorithm := ownScript != ""

	if namesAStrategyScript && carriesAnAlgorithm {
		return RunSubjectDomain{}, fmt.Errorf(
			"%w: 指名一支策略腳本與自帶一段算式只能挑一種——兩個都給，說不出實際跑的是哪一個",
			ErrRunSubjectAmbiguous)
	}

	if !namesAStrategyScript && !carriesAnAlgorithm {
		return RunSubjectDomain{}, fmt.Errorf(
			"%w: 要嘛指名一支策略腳本，要嘛帶一段算式，沒有第三種跑法",
			ErrRunSubjectAmbiguous)
	}

	return RunSubjectDomain{
		strategyScriptID: strategyScriptID,
		ownScript:        ownScript,
		resultType:       resultType,
		parameters:       parameters,
	}, nil
}

// NamedStrategyScriptID returns false when the caller supplied its own algorithm instead.
func (runSubjectDomain RunSubjectDomain) NamedStrategyScriptID() (uint, bool) {
	return runSubjectDomain.strategyScriptID, runSubjectDomain.strategyScriptID != 0
}

// ToRunnableDto shapes the supplied algorithm like a resolved strategy script; it is only asked for after NamedStrategyScriptID returned false.
func (runSubjectDomain RunSubjectDomain) ToRunnableDto() RunnableStrategyScriptDto {
	return RunnableStrategyScriptDto{
		Script:     runSubjectDomain.ownScript,
		ResultType: runSubjectDomain.resultType,
		Parameters: runSubjectDomain.parameters,
		// A caller's own algorithm is their own words.
		AuthoredByViewer: true,
	}
}

// StrategyScriptAccessDomain is the single access rule for a strategy script: read/run if owned or published, change/delete/publish/withdraw only if owned, and every refusal is ErrStrategyScriptNotFound so "not yours" is indistinguishable from "not there".
type StrategyScriptAccessDomain struct {
	strategyScript StrategyScript
	viewerID       uint
	isPublished    bool
}

func NewStrategyScriptAccessDomain(
	strategyScript StrategyScript, viewerID uint, isPublished bool,
) StrategyScriptAccessDomain {
	return StrategyScriptAccessDomain{strategyScript: strategyScript, viewerID: viewerID, isPublished: isPublished}
}

// IsOwnedByViewer never matches viewer zero, so a script with a zero owner can't belong to every unauthenticated request.
func (strategyScriptAccessDomain StrategyScriptAccessDomain) IsOwnedByViewer() bool {
	return strategyScriptAccessDomain.viewerID != 0 &&
		strategyScriptAccessDomain.strategyScript.OwnerID == strategyScriptAccessDomain.viewerID
}

// IsAdoptedFromMarketplace tells a copy made on adoption from the owner's own work.
func (strategyScriptAccessDomain StrategyScriptAccessDomain) IsAdoptedFromMarketplace() bool {
	return strategyScriptAccessDomain.strategyScript.IsAdoptedFromMarketplace
}

// RequireRewritable guards rewriting and publishing: only the owner's own work, never a marketplace copy, whose
// algorithm stays its author's.
func (strategyScriptAccessDomain StrategyScriptAccessDomain) RequireRewritable(refusal error) error {
	if ownershipError := strategyScriptAccessDomain.RequireOwnership(); ownershipError != nil {
		return ownershipError
	}
	if strategyScriptAccessDomain.IsAdoptedFromMarketplace() {
		return refusal
	}

	return nil
}

// RewrittenAs settles what a rewrite makes of the script, refusing in the order that reveals nothing to a stranger:
// ownership, then content.
func (strategyScriptAccessDomain StrategyScriptAccessDomain) RewrittenAs(
	writeDto StrategyScriptWriteDto,
) (StrategyScriptDomain, error) {
	if rewritableError := strategyScriptAccessDomain.RequireRewritable(
		StrategyScriptFromMarketplaceNotRewritable()); rewritableError != nil {
		return StrategyScriptDomain{}, rewritableError
	}

	// Usage is switched on its own; a rewrite keeps the stored one.
	if strings.TrimSpace(writeDto.Usage) != "" {
		return StrategyScriptDomain{}, StrategyScriptUsageNotRewritable()
	}
	writeDto.Usage = strategyScriptAccessDomain.strategyScript.Usage

	// The market data kind is judged against the stored one: omitting it keeps it, changing it is refused.
	existingMarketDataKind, existingKindError := market.NewMarketDataKindDomain(
		strategyScriptAccessDomain.strategyScript.MarketDataKind)
	if existingKindError != nil {
		return StrategyScriptDomain{}, existingKindError
	}
	marketDataKind, retainingError := NewStrategyScriptMarketDataKindDomain(existingMarketDataKind).
		Retaining(writeDto.MarketDataKind)
	if retainingError != nil {
		return StrategyScriptDomain{}, retainingError
	}
	writeDto.MarketDataKind = string(marketDataKind.Value())

	return NewStrategyScriptDomain(writeDto)
}

// ToOwnedRunnableDto is the gate for anything a bot can depend on: only the viewer's own scripts, copies included;
// someone else's published script is refused with a way forward, anything else reads as missing.
func (strategyScriptAccessDomain StrategyScriptAccessDomain) ToOwnedRunnableDto() (RunnableStrategyScriptDto, error) {
	if strategyScriptAccessDomain.IsOwnedByViewer() {
		return strategyScriptAccessDomain.ToRunnableDto()
	}
	if strategyScriptAccessDomain.isPublished {
		return RunnableStrategyScriptDto{}, StrategyScriptNotYours(strategyScriptAccessDomain.strategyScript.ID)
	}

	return RunnableStrategyScriptDto{}, StrategyScriptNotFound(strategyScriptAccessDomain.strategyScript.ID)
}

// IsRunnable allows owned or published scripts, so a marketplace script can be tried before it is adopted.
func (strategyScriptAccessDomain StrategyScriptAccessDomain) IsRunnable() bool {
	return strategyScriptAccessDomain.IsOwnedByViewer() || strategyScriptAccessDomain.isPublished
}

// ToOwnerDto returns the full script, including source, to its owner only.
func (strategyScriptAccessDomain StrategyScriptAccessDomain) ToOwnerDto() (StrategyScriptDto, error) {
	if !strategyScriptAccessDomain.IsOwnedByViewer() {
		return StrategyScriptDto{}, StrategyScriptNotFound(strategyScriptAccessDomain.strategyScript.ID)
	}

	return strategyScriptAccessDomain.strategyScript.ToDto(), nil
}

// RequireOwnership guards the mutating paths: rewrite, delete, publish, withdraw.
func (strategyScriptAccessDomain StrategyScriptAccessDomain) RequireOwnership() error {
	if !strategyScriptAccessDomain.IsOwnedByViewer() {
		return StrategyScriptNotFound(strategyScriptAccessDomain.strategyScript.ID)
	}

	return nil
}

// ToRunnableDto is the only way script source leaves storage for a run, and it goes to a use case, never a response.
func (strategyScriptAccessDomain StrategyScriptAccessDomain) ToRunnableDto() (RunnableStrategyScriptDto, error) {
	if !strategyScriptAccessDomain.IsRunnable() {
		return RunnableStrategyScriptDto{}, StrategyScriptNotFound(strategyScriptAccessDomain.strategyScript.ID)
	}

	parameterWriteDtos := make([]StrategyScriptParameterWriteDto, 0, len(strategyScriptAccessDomain.strategyScript.Parameters))
	for _, parameter := range strategyScriptAccessDomain.strategyScript.Parameters {
		parameterWriteDtos = append(parameterWriteDtos, StrategyScriptParameterWriteDto{
			Name:         parameter.Name,
			Kind:         parameter.Kind,
			DefaultValue: parameter.DefaultValue,
		})
	}

	return RunnableStrategyScriptDto{
		Script:           strategyScriptAccessDomain.strategyScript.Script,
		ResultType:       strategyScriptAccessDomain.strategyScript.ResultType,
		MarketDataKind:   strategyScriptAccessDomain.strategyScript.MarketDataKind,
		Usage:            strategyScriptAccessDomain.strategyScript.Usage,
		Parameters:       parameterWriteDtos,
		AuthoredByViewer: strategyScriptAccessDomain.IsOwnedByViewer() && !strategyScriptAccessDomain.IsAdoptedFromMarketplace(),
	}, nil
}

// StrategyScriptAuthorshipDomain says whose words a run's failure can carry: a run counts as the viewer's only
// when every script in it is, since a failed replay cannot say which of its sources failed.
type StrategyScriptAuthorshipDomain struct {
	ownedByViewer bool
}

func NewStrategyScriptAuthorshipDomain(
	runnableStrategyScripts []RunnableStrategyScriptDto,
) StrategyScriptAuthorshipDomain {
	ownedByViewer := true
	for _, runnableStrategyScript := range runnableStrategyScripts {
		ownedByViewer = ownedByViewer && runnableStrategyScript.AuthoredByViewer
	}

	return StrategyScriptAuthorshipDomain{ownedByViewer: ownedByViewer}
}

// AttributeFailure marks every failure that came out of the script compartment, a timeout included, because
// the compartment hands back one message and cannot vouch that none of it was written by the script.
// Refusals the system makes before the script runs are left alone.
func (strategyScriptAuthorshipDomain StrategyScriptAuthorshipDomain) AttributeFailure(runError error) error {
	if runError == nil || strategyScriptAuthorshipDomain.ownedByViewer {
		return runError
	}

	if !errors.Is(runError, ErrIndicatorScriptFailed) && !errors.Is(runError, ErrIndicatorParameterNotDeclared) {
		return runError
	}

	return &foreignStrategyScriptFailureError{cause: runError}
}
