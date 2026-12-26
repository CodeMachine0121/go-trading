package strategyscript

import (
	"errors"
	"fmt"
	"strings"

	"github.com/CodeMachine0121/go-trading/internal/market"
)

// ErrStrategyScriptValidation wraps a message naming the broken rule.
var ErrStrategyScriptValidation = errors.New("strategy script validation failed")

// ErrStrategyScriptNameConflict is deliberately not a validation failure: the content is fine but the name is taken.
var ErrStrategyScriptNameConflict = errors.New("strategy script name already in use")

var ErrStrategyScriptNotFound = errors.New("strategy script not found")

// ErrStrategyScriptFromMarketplace refuses changing a copy adopted from the marketplace, whose algorithm is its author's.
var ErrStrategyScriptFromMarketplace = errors.New("strategy script was adopted from the marketplace")

func StrategyScriptFromMarketplaceNotRewritable() error {
	return fmt.Errorf("%w: 從市集加入的策略腳本不能改寫", ErrStrategyScriptFromMarketplace)
}

func StrategyScriptFromMarketplaceNotRepublishable() error {
	return fmt.Errorf("%w: 從市集加入的策略腳本不能再發佈", ErrStrategyScriptFromMarketplace)
}

// ErrStrategyScriptNotYours refuses building rules on someone else's script, so no author can change what another
// person's bot runs.
var ErrStrategyScriptNotYours = errors.New("strategy script is not yours")

func StrategyScriptNotYours(id uint) error {
	return fmt.Errorf("%w: 識別碼為 %d 的策略腳本不是你的，請先把它加入你的策略腳本", ErrStrategyScriptNotYours, id)
}

// ErrStrategyScriptBotRunning refuses a rewrite while the owner's running bots use the script, since a round must not straddle two versions of it.
var ErrStrategyScriptBotRunning = errors.New("strategy script is used by a running bot")

func StrategyScriptBotRunning(runningBotNames []string) error {
	return fmt.Errorf(
		"%w: 這幾台機器人正在用它跑：%s，請先停止它們",
		ErrStrategyScriptBotRunning, strings.Join(runningBotNames, "、"))
}

// StrategyScriptNotFound is the shared wording for both the store and the service so the refusal reads identically.
func StrategyScriptNotFound(id uint) error {
	return fmt.Errorf("%w: 找不到識別碼為 %d 的策略腳本", ErrStrategyScriptNotFound, id)
}

// ErrStrategyScriptNotPublished is internal only: callers convert it to not-found so a private script's existence isn't revealed.
var ErrStrategyScriptNotPublished = errors.New("strategy script not published")

// ErrRunSubjectAmbiguous marks a run that both named a strategy script and supplied an algorithm, or neither.
var ErrRunSubjectAmbiguous = errors.New("run subject ambiguous")

// ErrStrategyScriptMarketDataKindMismatch marks a well-formed script written for the other market data kind.
var ErrStrategyScriptMarketDataKindMismatch = errors.New("strategy script market data kind mismatch")

// ErrIndicatorScriptFailed marks a well-formed request whose script could not compile, failed at runtime, or used something forbidden.
var ErrIndicatorScriptFailed = errors.New("indicator script failed")

// ErrIndicatorParameterNotDeclared is separate from a script failure so a renamed-but-not-updated knob is reported as a name mismatch, not a broken algorithm.
var ErrIndicatorParameterNotDeclared = errors.New("indicator parameter not declared")

// ErrForeignStrategyScriptFailed marks a script failure whose wording came out of someone else's script, so
// only a person, never the assistant, may read it.
var ErrForeignStrategyScriptFailed = errors.New("foreign strategy script failed")

// foreignStrategyScriptFailureError reads exactly like its cause, so people see the same message as before.
type foreignStrategyScriptFailureError struct {
	cause error
}

func (foreignFailure *foreignStrategyScriptFailureError) Error() string {
	return foreignFailure.cause.Error()
}

func (foreignFailure *foreignStrategyScriptFailureError) Unwrap() []error {
	return []error{foreignFailure.cause, ErrForeignStrategyScriptFailed}
}

// ErrStrategyScriptUsageNotCalculation refuses a chart script where something has to be computed from it.
var ErrStrategyScriptUsageNotCalculation = errors.New("strategy script is for the chart")

// ErrStrategyScriptUsageNotRewritable refuses a usage carried by a rewrite; switching usage is its own action because marketplace copies cannot be rewritten.
var ErrStrategyScriptUsageNotRewritable = errors.New("strategy script usage is switched, not rewritten")

func StrategyScriptUsageNotRewritable() error {
	return fmt.Errorf("%w: 改寫策略腳本時不能一併改用途，請改用切換用途", ErrStrategyScriptUsageNotRewritable)
}

// ErrStrategyScriptUsageInUse refuses switching a script to the chart while trading strategies or screening profiles compute with it.
var ErrStrategyScriptUsageInUse = errors.New("strategy script usage is in use")

func StrategyScriptUsageInUse(tradingStrategyNames []string, screeningProfileNames []string) error {
	users := make([]string, 0, len(tradingStrategyNames)+len(screeningProfileNames))
	for _, tradingStrategyName := range tradingStrategyNames {
		users = append(users, fmt.Sprintf("交易策略「%s」", tradingStrategyName))
	}
	for _, screeningProfileName := range screeningProfileNames {
		users = append(users, fmt.Sprintf("篩選設定「%s」", screeningProfileName))
	}

	return fmt.Errorf("%w: %s 正在用這支策略腳本計算，不能切成圖表用",
		ErrStrategyScriptUsageInUse, strings.Join(users, "、"))
}

// declarableIndicatorResultTypes is in the order offered back on an unrecognised declaration; adding a kind only requires answering the predicates below.
var declarableIndicatorResultTypes = []IndicatorResultTypeVo{
	IndicatorResultTypeFloat,
	IndicatorResultTypeFloatList,
	IndicatorResultTypeBool,
	IndicatorResultTypeBoolList,
	IndicatorResultTypeSignal,
}

// IndicatorResultTypeDomain describes every kind via IsList, HoldsNumbers and IsSignal, so nothing downstream branches per kind; its zero value is unusable.
type IndicatorResultTypeDomain struct {
	value IndicatorResultTypeVo
}

// NewIndicatorResultTypeDomain defaults a blank declaration to float for backward compatibility and matches case-insensitively; the refusal carries no sentinel because the caller decides its category.
func NewIndicatorResultTypeDomain(declared string) (IndicatorResultTypeDomain, error) {
	normalizedDeclaration := strings.TrimSpace(declared)
	if normalizedDeclaration == "" {
		return IndicatorResultTypeDomain{value: IndicatorResultTypeFloat}, nil
	}

	for _, declarableResultType := range declarableIndicatorResultTypes {
		if strings.EqualFold(string(declarableResultType), normalizedDeclaration) {
			return IndicatorResultTypeDomain{value: declarableResultType}, nil
		}
	}

	declarableSpellings := make([]string, 0, len(declarableIndicatorResultTypes))
	for _, declarableResultType := range declarableIndicatorResultTypes {
		declarableSpellings = append(declarableSpellings, string(declarableResultType))
	}

	return IndicatorResultTypeDomain{}, fmt.Errorf(
		"指標值種類只能是 %s 其中之一", strings.Join(declarableSpellings, "、"))
}

// NewSignalIndicatorResultTypeDomain is the kind whose whole result is one trading signal.
func NewSignalIndicatorResultTypeDomain() IndicatorResultTypeDomain {
	return IndicatorResultTypeDomain{value: IndicatorResultTypeSignal}
}

func (indicatorResultTypeDomain IndicatorResultTypeDomain) Value() IndicatorResultTypeVo {
	return indicatorResultTypeDomain.value
}

// IsList reports whether each indicator carries a series rather than a single value.
func (indicatorResultTypeDomain IndicatorResultTypeDomain) IsList() bool {
	return indicatorResultTypeDomain.value == IndicatorResultTypeFloatList ||
		indicatorResultTypeDomain.value == IndicatorResultTypeBoolList
}

// HoldsNumbers reports whether values are numbers rather than booleans.
func (indicatorResultTypeDomain IndicatorResultTypeDomain) HoldsNumbers() bool {
	return indicatorResultTypeDomain.value == IndicatorResultTypeFloat ||
		indicatorResultTypeDomain.value == IndicatorResultTypeFloatList
}

// IsSignal reports whether the whole result is one unnamed trading signal.
func (indicatorResultTypeDomain IndicatorResultTypeDomain) IsSignal() bool {
	return indicatorResultTypeDomain.value == IndicatorResultTypeSignal
}

// ScriptResultShape describes the expected Go result type, for mismatch error messages.
func (indicatorResultTypeDomain IndicatorResultTypeDomain) ScriptResultShape() string {
	if indicatorResultTypeDomain.IsSignal() {
		return "indicator.Signal"
	}

	elementShape := "bool"
	if indicatorResultTypeDomain.HoldsNumbers() {
		elementShape = "float64"
	}

	if indicatorResultTypeDomain.IsList() {
		elementShape = "[]" + elementShape
	}

	return "map[string]" + elementShape
}

// strategyScriptNameMaxLength is counted in runes after trimming.
const strategyScriptNameMaxLength = 128

// strategyScriptDescriptionMaxLength is generous because the description is all a marketplace reader sees (the script is never shared).
const strategyScriptDescriptionMaxLength = 512

// StrategyScriptDomain is a validated strategy script: an algorithm with no feeding plan (interval, count and range are the runner's), and the script body is only checked for presence so half-finished work can still be saved.
type StrategyScriptDomain struct {
	id          uint
	ownerID     uint
	name        string
	description string
	script      string
	resultType  IndicatorResultTypeDomain
	// marketDataKind arrives already reconciled on rewrite (see StrategyScriptMarketDataKindDomain.Retaining).
	marketDataKind market.MarketDataKindDomain
	usage          StrategyScriptUsageDomain
	parameters     StrategyScriptParametersDomain
}

func NewStrategyScriptDomain(writeDto StrategyScriptWriteDto) (StrategyScriptDomain, error) {
	if writeDto.OwnerID == 0 {
		return StrategyScriptDomain{}, fmt.Errorf("%w: 策略腳本必須屬於一位使用者", ErrStrategyScriptValidation)
	}

	name := strings.TrimSpace(writeDto.Name)
	if name == "" {
		return StrategyScriptDomain{}, fmt.Errorf("%w: 必須給策略腳本取一個名稱", ErrStrategyScriptValidation)
	}

	if strings.ContainsRune(name, '\x00') {
		return StrategyScriptDomain{}, fmt.Errorf(
			"%w: 策略腳本名稱不得包含空字元（NUL）", ErrStrategyScriptValidation)
	}

	if len([]rune(name)) > strategyScriptNameMaxLength {
		return StrategyScriptDomain{}, fmt.Errorf(
			"%w: 策略腳本名稱長度上限為 %d 個字", ErrStrategyScriptValidation, strategyScriptNameMaxLength)
	}

	// Blank-only descriptions become empty so the marketplace shows no paragraph rather than an empty one.
	description := strings.TrimSpace(writeDto.Description)
	if len([]rune(description)) > strategyScriptDescriptionMaxLength {
		return StrategyScriptDomain{}, fmt.Errorf(
			"%w: 策略腳本說明長度上限為 %d 個字", ErrStrategyScriptValidation, strategyScriptDescriptionMaxLength)
	}

	if strings.ContainsRune(description, '\x00') {
		return StrategyScriptDomain{}, fmt.Errorf(
			"%w: 策略腳本說明不得包含空字元（NUL）", ErrStrategyScriptValidation)
	}

	if strings.TrimSpace(writeDto.Script) == "" {
		return StrategyScriptDomain{}, fmt.Errorf("%w: 策略腳本必須帶一段指標算式", ErrStrategyScriptValidation)
	}

	if strings.ContainsRune(writeDto.Script, '\x00') {
		return StrategyScriptDomain{}, fmt.Errorf(
			"%w: 策略腳本算式不得包含空字元（NUL）", ErrStrategyScriptValidation)
	}

	resultType, resultTypeError := NewIndicatorResultTypeDomain(writeDto.ResultType)
	if resultTypeError != nil {
		return StrategyScriptDomain{}, fmt.Errorf("%w: %w", ErrStrategyScriptValidation, resultTypeError)
	}

	marketDataKind, marketDataKindError := market.NewMarketDataKindDomain(writeDto.MarketDataKind)
	if marketDataKindError != nil {
		return StrategyScriptDomain{}, fmt.Errorf("%w: %w", ErrStrategyScriptValidation, marketDataKindError)
	}

	usage, usageError := NewStrategyScriptUsageDomain(writeDto.Usage)
	if usageError != nil {
		return StrategyScriptDomain{}, usageError
	}

	parameters, parametersError := NewStrategyScriptParametersDomain(writeDto.Parameters)
	if parametersError != nil {
		return StrategyScriptDomain{}, fmt.Errorf("%w: %w", ErrStrategyScriptValidation, parametersError)
	}

	if kindError := parameters.RequireMarketDataKind(marketDataKind); kindError != nil {
		return StrategyScriptDomain{}, fmt.Errorf("%w: %w", ErrStrategyScriptValidation, kindError)
	}

	return StrategyScriptDomain{
		id:             writeDto.ID,
		ownerID:        writeDto.OwnerID,
		name:           name,
		description:    description,
		script:         writeDto.Script,
		resultType:     resultType,
		marketDataKind: marketDataKind,
		usage:          usage,
		parameters:     parameters,
	}, nil
}

// ResultType is handed out as the parsed kind so the declaration is interpreted only once.
func (strategyScriptDomain StrategyScriptDomain) ResultType() IndicatorResultTypeDomain {
	return strategyScriptDomain.resultType
}

// ToEntity leaves timestamps to the store.
func (strategyScriptDomain StrategyScriptDomain) ToEntity() StrategyScript {
	return StrategyScript{
		ID:             strategyScriptDomain.id,
		OwnerID:        strategyScriptDomain.ownerID,
		Name:           strategyScriptDomain.name,
		Description:    strategyScriptDomain.description,
		Script:         strategyScriptDomain.script,
		ResultType:     string(strategyScriptDomain.resultType.Value()),
		MarketDataKind: string(strategyScriptDomain.marketDataKind.Value()),
		Usage:          string(strategyScriptDomain.usage.Value()),
		Parameters:     strategyScriptDomain.parameters.ToEntities(),
	}
}

// declarableStrategyScriptUsages is in the order offered back when a declaration is not recognised.
var declarableStrategyScriptUsages = []StrategyScriptUsageVo{
	StrategyScriptUsageChart,
	StrategyScriptUsageCalculation,
}

// StrategyScriptUsageDomain is where a strategy script may be used; every consumer that computes asks RequireCalculation, so the rule lives here alone.
type StrategyScriptUsageDomain struct {
	value StrategyScriptUsageVo
}

// NewStrategyScriptUsageDomain defaults a blank declaration to calculation, the usage every script had before the choice existed, and matches case-insensitively.
func NewStrategyScriptUsageDomain(declared string) (StrategyScriptUsageDomain, error) {
	normalizedDeclaration := strings.TrimSpace(declared)
	if normalizedDeclaration == "" {
		return StrategyScriptUsageDomain{value: StrategyScriptUsageCalculation}, nil
	}

	for _, declarableUsage := range declarableStrategyScriptUsages {
		if strings.EqualFold(string(declarableUsage), normalizedDeclaration) {
			return StrategyScriptUsageDomain{value: declarableUsage}, nil
		}
	}

	declarableSpellings := make([]string, 0, len(declarableStrategyScriptUsages))
	for _, declarableUsage := range declarableStrategyScriptUsages {
		declarableSpellings = append(declarableSpellings, string(declarableUsage))
	}

	return StrategyScriptUsageDomain{}, fmt.Errorf(
		"%w: 策略腳本的用途只能是 %s 其中之一（圖表用、計算用）",
		ErrStrategyScriptValidation, strings.Join(declarableSpellings, "、"))
}

func (strategyScriptUsageDomain StrategyScriptUsageDomain) Value() StrategyScriptUsageVo {
	return strategyScriptUsageDomain.value
}

func (strategyScriptUsageDomain StrategyScriptUsageDomain) IsChart() bool {
	return strategyScriptUsageDomain.value == StrategyScriptUsageChart
}

// RequireCalculation refuses a chart script for a consumer that computes; consumerPhrase finishes "不能…", e.g. "當信號來源".
func (strategyScriptUsageDomain StrategyScriptUsageDomain) RequireCalculation(consumerPhrase string) error {
	if strategyScriptUsageDomain.IsChart() {
		return fmt.Errorf("%w: 這支策略腳本是圖表用，不能%s——要用請先把它切換成計算用",
			ErrStrategyScriptUsageNotCalculation, consumerPhrase)
	}

	return nil
}

// StrategyScriptMarketDataKindDomain is the kind of market data a stored strategy script reads, refusing in the script's own words.
type StrategyScriptMarketDataKindDomain struct {
	marketDataKind market.MarketDataKindDomain
}

func NewStrategyScriptMarketDataKindDomain(marketDataKind market.MarketDataKindDomain) StrategyScriptMarketDataKindDomain {
	return StrategyScriptMarketDataKindDomain{marketDataKind: marketDataKind}
}

// Retaining keeps the kind when a rewrite omits or restates it and refuses a switch.
func (kindDomain StrategyScriptMarketDataKindDomain) Retaining(requested string) (market.MarketDataKindDomain, error) {
	retained, refusal := kindDomain.marketDataKind.Retaining(requested, "這支策略腳本", "一支")
	if refusal != nil {
		return market.MarketDataKindDomain{}, fmt.Errorf("%w: %w", ErrStrategyScriptValidation, refusal)
	}

	return retained, nil
}

// RequireRunnableAs refuses a mismatched kind up front, rather than letting the script fail as if it were written wrong.
func (kindDomain StrategyScriptMarketDataKindDomain) RequireRunnableAs(expected market.MarketDataKindVo) error {
	if kindDomain.marketDataKind.Value() == expected {
		return nil
	}

	return fmt.Errorf("%w: 這支策略腳本吃的是%s，不能拿來做這一種指標計算",
		ErrStrategyScriptMarketDataKindMismatch, kindDomain.marketDataKind.Label())
}

// RequireReplayableAs is RequireRunnableAs worded for a replay.
func (kindDomain StrategyScriptMarketDataKindDomain) RequireReplayableAs(expected market.MarketDataKindVo) error {
	if kindDomain.marketDataKind.Value() == expected {
		return nil
	}

	return fmt.Errorf("%w: 這支策略腳本吃的是%s，不能拿來做這一種重演",
		ErrStrategyScriptMarketDataKindMismatch, kindDomain.marketDataKind.Label())
}
