package assistant

import (
	"context"

	"github.com/CodeMachine0121/go-trading/internal/strategyscript"
)

// StrategyScriptListAssistantQuery lists saved strategy scripts without their algorithms, since
// sending every script on each listing would be the assistant's most expensive habit.
type StrategyScriptListAssistantQuery struct {
	strategyScriptUseCase *strategyscript.StrategyScriptUseCase
}

func NewStrategyScriptListAssistantQuery(strategyScriptUseCase *strategyscript.StrategyScriptUseCase) *StrategyScriptListAssistantQuery {
	return &StrategyScriptListAssistantQuery{strategyScriptUseCase: strategyScriptUseCase}
}

func (strategyScriptListAssistantQuery *StrategyScriptListAssistantQuery) Name() string {
	return "list_strategy_scripts"
}

func (strategyScriptListAssistantQuery *StrategyScriptListAssistantQuery) Description() string {
	return "列出已存的每一支策略腳本：識別碼、名稱、指標值種類與參數。" +
		"不含算式本文——要看算式請用 get_strategy_script 指名一支。"
}

func (strategyScriptListAssistantQuery *StrategyScriptListAssistantQuery) ArgumentSchema() string {
	return `{"type":"object","properties":{},"additionalProperties":false}`
}

type strategyScriptDigest struct {
	ID         uint   `json:"id"`
	Name       string `json:"name"`
	ResultType string `json:"resultType"`
	// Usage is chart or calculation; only calculation scripts can be signal sources.
	Usage          string   `json:"usage"`
	ParameterNames []string `json:"parameterNames"`
	// IsOwnedByAsker keeps the assistant from offering to rewrite a script the asker does not own.
	IsOwnedByAsker bool `json:"mine"`
}

// Run lists the asker's own strategy scripts and those adopted from the marketplace as one list;
// holding none is an answer, not a refusal.
func (strategyScriptListAssistantQuery *StrategyScriptListAssistantQuery) Run(
	executionContext context.Context, origin AssistantQueryOriginVo, _ string,
) (string, error) {
	availableStrategyScriptsDto, listError := strategyScriptListAssistantQuery.strategyScriptUseCase.ListAvailableStrategyScripts(
		executionContext, origin.ViewerID)
	if listError != nil {
		return "", listError
	}

	digests := make([]strategyScriptDigest, 0,
		len(availableStrategyScriptsDto.Mine)+len(availableStrategyScriptsDto.Adopted))
	for _, strategyScriptDto := range availableStrategyScriptsDto.Mine {
		digests = append(digests, strategyScriptDigest{
			ID:             strategyScriptDto.ID,
			Name:           strategyScriptDto.Name,
			ResultType:     strategyScriptDto.ResultType,
			Usage:          strategyScriptDto.Usage,
			ParameterNames: parameterNamesOf(strategyScriptDto.Parameters),
			IsOwnedByAsker: true,
		})
	}

	for _, publishedStrategyScriptDto := range availableStrategyScriptsDto.Adopted {
		digests = append(digests, strategyScriptDigest{
			ID:             publishedStrategyScriptDto.ID,
			Name:           publishedStrategyScriptDto.Name,
			ResultType:     publishedStrategyScriptDto.ResultType,
			Usage:          publishedStrategyScriptDto.Usage,
			ParameterNames: parameterNamesOf(publishedStrategyScriptDto.Parameters),
			IsOwnedByAsker: false,
		})
	}

	return renderedOutcome("strategy scripts", struct {
		StrategyScripts []strategyScriptDigest `json:"strategyScripts"`
	}{StrategyScripts: digests})
}

func parameterNamesOf(parameterDtos []strategyscript.StrategyScriptParameterDto) []string {
	parameterNames := make([]string, 0, len(parameterDtos))
	for _, parameterDto := range parameterDtos {
		parameterNames = append(parameterNames, parameterDto.Name)
	}

	return parameterNames
}

type strategyScriptGetAssistantArguments struct {
	StrategyScriptID uint `json:"strategyScriptId"`
}

// StrategyScriptGetAssistantQuery hands the assistant a saved strategy script in full, because a
// rewrite replaces everything and the assistant must send the unchanged parts back.
type StrategyScriptGetAssistantQuery struct {
	strategyScriptAccessUseCase *strategyscript.StrategyScriptAccessUseCase
}

func NewStrategyScriptGetAssistantQuery(
	strategyScriptAccessUseCase *strategyscript.StrategyScriptAccessUseCase,
) *StrategyScriptGetAssistantQuery {
	return &StrategyScriptGetAssistantQuery{strategyScriptAccessUseCase: strategyScriptAccessUseCase}
}

func (strategyScriptGetAssistantQuery *StrategyScriptGetAssistantQuery) Name() string {
	return "get_strategy_script"
}

func (strategyScriptGetAssistantQuery *StrategyScriptGetAssistantQuery) Description() string {
	return "以識別碼讀一支策略腳本的完整內容，含指標算式與每個參數（名稱、種類、預設值）。" +
		"要修改一支策略腳本——含新增／修改／移除它的參數——前一定要先讀，因為 update_strategy_script 是整包覆蓋。"
}

func (strategyScriptGetAssistantQuery *StrategyScriptGetAssistantQuery) ArgumentSchema() string {
	return `{"type":"object","properties":{` +
		`"strategyScriptId":{"type":"integer","description":"策略腳本識別碼"}` +
		`},"required":["strategyScriptId"],"additionalProperties":false}`
}

func (strategyScriptGetAssistantQuery *StrategyScriptGetAssistantQuery) Run(
	executionContext context.Context, origin AssistantQueryOriginVo, arguments string,
) (string, error) {
	getArguments, argumentsError := decodedArguments[strategyScriptGetAssistantArguments](arguments)
	if argumentsError != nil {
		return "", argumentsError
	}

	strategyScriptDto, findError := strategyScriptGetAssistantQuery.strategyScriptAccessUseCase.GetStrategyScript(
		executionContext, origin.ViewerID, getArguments.StrategyScriptID)
	if findError != nil {
		return "", findError
	}

	return renderedOutcome("strategy script", strategyScriptDto)
}
