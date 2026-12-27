package assistant

import (
	"context"

	"github.com/CodeMachine0121/go-trading/internal/strategyscript"
	"github.com/CodeMachine0121/go-trading/internal/tradingstrategy"
)

// TradingStrategyCreateAssistantQuery lets the assistant assemble scripts and buy/sell trees into
// a saved trading strategy; deleting is not offered, and domain refusals go back for it to fix.
type TradingStrategyCreateAssistantQuery struct {
	tradingStrategyUseCase   *tradingstrategy.TradingStrategyUseCase
	assistantRevisionUseCase *AssistantRevisionUseCase
}

func NewTradingStrategyCreateAssistantQuery(
	tradingStrategyUseCase *tradingstrategy.TradingStrategyUseCase,
	assistantRevisionUseCase *AssistantRevisionUseCase,
) *TradingStrategyCreateAssistantQuery {
	return &TradingStrategyCreateAssistantQuery{
		tradingStrategyUseCase:   tradingStrategyUseCase,
		assistantRevisionUseCase: assistantRevisionUseCase,
	}
}

func (tradingStrategyCreateAssistantQuery *TradingStrategyCreateAssistantQuery) Name() string {
	return "create_trading_strategy"
}

func (tradingStrategyCreateAssistantQuery *TradingStrategyCreateAssistantQuery) Description() string {
	return "把幾支策略腳本組成一份交易策略並存下來：名稱、幾個信號來源，加上買入條件與賣出條件兩棵條件樹。" +
		"名稱不得與使用者自己既有的交易策略重複。" +
		"每個信號來源的彙總刻度必須相同，否則存得下去但回測與上線都會被拒絕。" +
		"存起來不代表它賺錢——想知道賺不賺錢請接著用 run_trading_strategy_backtest 拿歷史重演它。"
}

func (tradingStrategyCreateAssistantQuery *TradingStrategyCreateAssistantQuery) ArgumentSchema() string {
	return `{"type":"object","properties":{` + tradingStrategyWriteArgumentSchema +
		`},"required":["name","signalSources","buyCondition","sellCondition"],"additionalProperties":false}`
}

func (tradingStrategyCreateAssistantQuery *TradingStrategyCreateAssistantQuery) Run(
	executionContext context.Context, origin AssistantQueryOriginVo, arguments string,
) (string, error) {
	writeArguments, argumentsError := decodedArguments[tradingStrategyWriteAssistantArguments](arguments)
	if argumentsError != nil {
		return "", argumentsError
	}

	tradingStrategyDto, createError := tradingStrategyCreateAssistantQuery.tradingStrategyUseCase.
		CreateTradingStrategy(executionContext, origin.ViewerID, writeArguments.ToWriteDto(0))
	if createError != nil {
		return "", createError
	}

	tradingStrategyCreateAssistantQuery.assistantRevisionUseCase.RecordCreation(
		executionContext, origin, AssistantRevisionSubjectTradingStrategy, tradingStrategyDto.ID)

	return renderedOutcome("trading strategy", tradingStrategyDto)
}

// TradingStrategyUpdateAssistantQuery lets the assistant rewrite a trading strategy, which replaces every field
// (so it must read first); a strategy the person already had is only proposed, for the person to confirm.
type TradingStrategyUpdateAssistantQuery struct {
	assistantRevisionUseCase *AssistantRevisionUseCase
}

func NewTradingStrategyUpdateAssistantQuery(
	assistantRevisionUseCase *AssistantRevisionUseCase,
) *TradingStrategyUpdateAssistantQuery {
	return &TradingStrategyUpdateAssistantQuery{assistantRevisionUseCase: assistantRevisionUseCase}
}

func (tradingStrategyUpdateAssistantQuery *TradingStrategyUpdateAssistantQuery) Name() string {
	return "update_trading_strategy"
}

func (tradingStrategyUpdateAssistantQuery *TradingStrategyUpdateAssistantQuery) Description() string {
	return "改寫一份既有的交易策略：名稱、信號來源、買入與賣出條件全部整包覆蓋。" +
		"改之前一定要先用 get_trading_strategy 讀它，只送要改的那一部分會把其餘的洗掉。" +
		"**這段對話裡你自己剛建立、而且沒有任何機器人用到的**交易策略會直接改好；" +
		"其餘的（使用者本來就有的、別段對話建立的、有機器人在用的）只會變成一筆「等使用者確認的修改」，" +
		"在使用者按下確認之前一個字都不會變——回傳會明講 pending，這時候要告訴使用者請他確認，" +
		"不要說已經改好，也不要拿它還沒改的版本去重演並當成改過的結果。" +
		"確認時如果有機器人正在跑這份交易策略，確認會被擋下，使用者得先停掉它們。"
}

func (tradingStrategyUpdateAssistantQuery *TradingStrategyUpdateAssistantQuery) ArgumentSchema() string {
	return `{"type":"object","properties":` +
		`{"tradingStrategyId":{"type":"integer","description":"要改哪一份交易策略"},` +
		tradingStrategyWriteArgumentSchema +
		`},"required":["tradingStrategyId","name","signalSources","buyCondition","sellCondition"],` +
		`"additionalProperties":false}`
}

func (tradingStrategyUpdateAssistantQuery *TradingStrategyUpdateAssistantQuery) Run(
	executionContext context.Context, origin AssistantQueryOriginVo, arguments string,
) (string, error) {
	return tradingStrategyUpdateAssistantQuery.assistantRevisionUseCase.Revise(
		executionContext, origin, AssistantRevisionSubjectTradingStrategy, arguments)
}

// TradingStrategyRevisionApplier reads a rewrite in the shape update_trading_strategy takes and carries it out
// through the same rewrite a person makes, running-bot refusal included.
type TradingStrategyRevisionApplier struct {
	tradingStrategyUseCase *tradingstrategy.TradingStrategyUseCase
}

func NewTradingStrategyRevisionApplier(
	tradingStrategyUseCase *tradingstrategy.TradingStrategyUseCase,
) *TradingStrategyRevisionApplier {
	return &TradingStrategyRevisionApplier{tradingStrategyUseCase: tradingStrategyUseCase}
}

func (tradingStrategyRevisionApplier *TradingStrategyRevisionApplier) SubjectKind() AssistantRevisionSubjectKindVo {
	return AssistantRevisionSubjectTradingStrategy
}

func (tradingStrategyRevisionApplier *TradingStrategyRevisionApplier) Inspect(
	executionContext context.Context, viewerID uint, content string,
) (strategyscript.RewriteTargetDto, error) {
	writeDto, readError := tradingStrategyRevisionApplier.writeDtoOf(content)
	if readError != nil {
		return strategyscript.RewriteTargetDto{}, readError
	}

	return tradingStrategyRevisionApplier.tradingStrategyUseCase.InspectTradingStrategyRewrite(
		executionContext, viewerID, writeDto)
}

func (tradingStrategyRevisionApplier *TradingStrategyRevisionApplier) Apply(
	executionContext context.Context, viewerID uint, content string,
) (string, error) {
	writeDto, readError := tradingStrategyRevisionApplier.writeDtoOf(content)
	if readError != nil {
		return "", readError
	}

	tradingStrategyDto, updateError := tradingStrategyRevisionApplier.tradingStrategyUseCase.
		UpdateTradingStrategy(executionContext, viewerID, writeDto)
	if updateError != nil {
		return "", updateError
	}

	return renderedOutcome("trading strategy", tradingStrategyDto)
}

func (tradingStrategyRevisionApplier *TradingStrategyRevisionApplier) writeDtoOf(
	content string,
) (tradingstrategy.TradingStrategyWriteDto, error) {
	writeArguments, argumentsError := strictlyDecodedArguments[tradingStrategyWriteAssistantArguments](content)
	if argumentsError != nil {
		return tradingstrategy.TradingStrategyWriteDto{}, argumentsError
	}

	return writeArguments.ToWriteDto(writeArguments.TradingStrategyID), nil
}

// tradingStrategyConditionAssistantArgument is a condition tree node: a comparison against one
// signal source when Operator is empty, otherwise a group of nested conditions.
type tradingStrategyConditionAssistantArgument struct {
	Operator    string                                      `json:"operator"`
	Conditions  []tradingStrategyConditionAssistantArgument `json:"conditions"`
	SourceLabel string                                      `json:"sourceLabel"`
	Signal      string                                      `json:"signal"`
}

func (tradingStrategyConditionAssistantArgument tradingStrategyConditionAssistantArgument) ToDto() tradingstrategy.TradingStrategyConditionDto {
	conditionDtos := make(
		[]tradingstrategy.TradingStrategyConditionDto, 0, len(tradingStrategyConditionAssistantArgument.Conditions))
	for _, condition := range tradingStrategyConditionAssistantArgument.Conditions {
		conditionDtos = append(conditionDtos, condition.ToDto())
	}

	return tradingstrategy.TradingStrategyConditionDto{
		Operator:    tradingStrategyConditionAssistantArgument.Operator,
		Conditions:  conditionDtos,
		SourceLabel: tradingStrategyConditionAssistantArgument.SourceLabel,
		Signal:      tradingStrategyConditionAssistantArgument.Signal,
	}
}

type tradingStrategyParameterValueAssistantArgument struct {
	Name  string  `json:"name"`
	Value float64 `json:"value"`
}

type tradingStrategySignalSourceAssistantArgument struct {
	Label               string                                           `json:"label"`
	StrategyScriptID    uint                                             `json:"strategyScriptId"`
	AggregationInterval string                                           `json:"aggregationInterval"`
	ParameterValues     []tradingStrategyParameterValueAssistantArgument `json:"parameterValues"`
}

// tradingStrategyWriteAssistantArguments serves both build and rewrite, since a rewrite replaces
// every field; a zero identifier means the strategy is new.
type tradingStrategyWriteAssistantArguments struct {
	TradingStrategyID uint                                           `json:"tradingStrategyId"`
	Name              string                                         `json:"name"`
	SignalSources     []tradingStrategySignalSourceAssistantArgument `json:"signalSources"`
	BuyCondition      tradingStrategyConditionAssistantArgument      `json:"buyCondition"`
	SellCondition     tradingStrategyConditionAssistantArgument      `json:"sellCondition"`
}

// ToWriteDto takes the identity from the calling capability and has no owner field at all, so the
// application always sets the owner from whoever the assistant acts for.
func (tradingStrategyWriteAssistantArguments tradingStrategyWriteAssistantArguments) ToWriteDto(id uint) tradingstrategy.TradingStrategyWriteDto {
	signalSourceWriteDtos := make(
		[]tradingstrategy.TradingStrategySignalSourceWriteDto, 0, len(tradingStrategyWriteAssistantArguments.SignalSources))

	for _, signalSource := range tradingStrategyWriteAssistantArguments.SignalSources {
		parameterValues := make(
			[]strategyscript.StrategyScriptParameterValueDto, 0, len(signalSource.ParameterValues))
		for _, parameterValue := range signalSource.ParameterValues {
			parameterValues = append(parameterValues, strategyscript.StrategyScriptParameterValueDto{
				Name:  parameterValue.Name,
				Value: parameterValue.Value,
			})
		}

		signalSourceWriteDtos = append(signalSourceWriteDtos, tradingstrategy.TradingStrategySignalSourceWriteDto{
			Label:               signalSource.Label,
			StrategyScriptID:    signalSource.StrategyScriptID,
			AggregationInterval: signalSource.AggregationInterval,
			ParameterValues:     parameterValues,
		})
	}

	return tradingstrategy.TradingStrategyWriteDto{
		ID:            id,
		Name:          tradingStrategyWriteAssistantArguments.Name,
		SignalSources: signalSourceWriteDtos,
		BuyCondition:  tradingStrategyWriteAssistantArguments.BuyCondition.ToDto(),
		SellCondition: tradingStrategyWriteAssistantArguments.SellCondition.ToDto(),
	}
}

// tradingStrategyConditionArgumentSchema describes nesting in prose because the schema handed over
// keeps only top-level properties; the domain remains the real validator of the tree.
const tradingStrategyConditionArgumentSchema = `{"type":"object","description":` +
	`"一棵條件樹。每個節點二選一：【比較】{\"sourceLabel\":\"A\",\"signal\":\"buy\"}——` +
	`那個來源必須說出這個信號；【群組】{\"operator\":\"and\",\"conditions\":[子節點,子節點]}——` +
	`至少兩個子條件，子節點同樣是這兩種之一，可再往下巢狀。` +
	`signal 三選一：buy／sell／hold；沒有「不等於」，「不是買」寫成「賣 或 持平」。` +
	`深度上限 5、單棵樹節點上限 32、不得為空。",` +
	`"properties":{` +
	`"operator":{"type":"string","enum":["and","or"],"description":"群組節點才有；比較節點不給"},` +
	`"conditions":{"type":"array","items":{"type":"object"},"description":"群組節點的子條件，至少兩個"},` +
	`"sourceLabel":{"type":"string","description":"比較節點才有：要看哪一個來源代號"},` +
	`"signal":{"type":"string","enum":["buy","sell","hold"],"description":"比較節點才有：那個來源要說出的信號"}` +
	`}}`

// tradingStrategyWriteArgumentSchema is shared by both writing capabilities, which differ only in
// whether the identifier is required.
const tradingStrategyWriteArgumentSchema = `` +
	`"name":{"type":"string","description":"交易策略名稱，不得空白、不得與自己既有的交易策略重複，上限 128 字"},` +
	`"signalSources":{"type":"array","description":"這份交易策略聽哪幾支策略腳本說話，上限 10 個。` +
	`每個來源的彙總刻度必須相同，否則回測與上線都會被拒絕",` +
	`"items":{"type":"object","properties":{` +
	`"label":{"type":"string","description":"這個來源在條件裡叫什麼（A、B、C…），不得空白、同一份內不得重複"},` +
	`"strategyScriptId":{"type":"integer","description":"指名哪一支策略腳本；必須是自己的或市集上的"},` +
	`"aggregationInterval":{"type":"string","enum":["1m","5m","15m","1h","4h","1d"],` +
	`"description":"這個來源看多粗的 K 線。同一份交易策略的每個來源必須一樣"},` +
	`"parameterValues":{"type":"array","description":"這個來源把那支腳本的參數設成多少；` +
	`只能給那支腳本宣告過的參數名稱","items":{"type":"object","properties":{` +
	`"name":{"type":"string"},"value":{"type":"number"}},"required":["name","value"],"additionalProperties":false}}` +
	`},"required":["label","strategyScriptId","aggregationInterval"],"additionalProperties":false}},` +
	`"buyCondition":` + tradingStrategyConditionArgumentSchema + `,` +
	`"sellCondition":` + tradingStrategyConditionArgumentSchema
