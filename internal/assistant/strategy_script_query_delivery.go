package assistant

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/CodeMachine0121/go-trading/internal/strategyscript"
	"github.com/CodeMachine0121/go-trading/internal/utilities/wiretypename"
)

// StrategyScriptListAssistantQuery lists saved strategy scripts without their algorithms, since
// sending every script on each listing would be the assistant's most expensive habit.
type StrategyScriptListAssistantQuery struct {
	strategyScriptApplication *strategyscript.StrategyScriptApplication
}

func NewStrategyScriptListAssistantQuery(strategyScriptApplication *strategyscript.StrategyScriptApplication) *StrategyScriptListAssistantQuery {
	return &StrategyScriptListAssistantQuery{strategyScriptApplication: strategyScriptApplication}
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
	// Mine keeps the assistant from offering to rewrite a script the asker does not own.
	Mine bool `json:"mine"`
}

// Run lists the asker's own strategy scripts and those adopted from the marketplace as one list;
// holding none is an answer, not a refusal.
func (strategyScriptListAssistantQuery *StrategyScriptListAssistantQuery) Run(
	executionContext context.Context, origin AssistantQueryOriginVo, _ string,
) (string, error) {
	availableStrategyScriptsDto, listError := strategyScriptListAssistantQuery.strategyScriptApplication.ListAvailableStrategyScripts(
		executionContext, origin.ViewerID)
	if listError != nil {
		return "", listError
	}

	digests := make([]strategyScriptDigest, 0,
		len(availableStrategyScriptsDto.Mine)+len(availableStrategyScriptsDto.Adopted))
	for _, strategyScriptDto := range availableStrategyScriptsDto.Mine {
		parameterNames := make([]string, 0, len(strategyScriptDto.Parameters))
		for _, parameterDto := range strategyScriptDto.Parameters {
			parameterNames = append(parameterNames, parameterDto.Name)
		}

		digests = append(digests, strategyScriptDigest{
			ID:             strategyScriptDto.ID,
			Name:           strategyScriptDto.Name,
			ResultType:     strategyScriptDto.ResultType,
			Usage:          strategyScriptDto.Usage,
			ParameterNames: parameterNames,
			Mine:           true,
		})
	}

	for _, publishedStrategyScriptDto := range availableStrategyScriptsDto.Adopted {
		parameterNames := make([]string, 0, len(publishedStrategyScriptDto.Parameters))
		for _, parameterDto := range publishedStrategyScriptDto.Parameters {
			parameterNames = append(parameterNames, parameterDto.Name)
		}

		digests = append(digests, strategyScriptDigest{
			ID:             publishedStrategyScriptDto.ID,
			Name:           publishedStrategyScriptDto.Name,
			ResultType:     publishedStrategyScriptDto.ResultType,
			Usage:          publishedStrategyScriptDto.Usage,
			ParameterNames: parameterNames,
			Mine:           false,
		})
	}

	payload, marshalError := json.Marshal(struct {
		StrategyScripts []strategyScriptDigest `json:"strategyScripts"`
	}{StrategyScripts: digests})
	if marshalError != nil {
		return "", fmt.Errorf("render strategy scripts: %w", marshalError)
	}

	return string(payload), nil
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
	getArguments := strategyScriptGetAssistantArguments{}
	if unmarshalError := json.Unmarshal([]byte(arguments), &getArguments); unmarshalError != nil {
		return "", fmt.Errorf("%w: 參數不是合法的 JSON: %w", ErrAssistantQueryArgument,
			wiretypename.Keep(unmarshalError, wiretypename.AssistantQueries))
	}

	strategyScriptDto, findError := strategyScriptGetAssistantQuery.strategyScriptAccessUseCase.GetStrategyScript(
		executionContext, origin.ViewerID, getArguments.StrategyScriptID)
	if findError != nil {
		return "", findError
	}

	return renderedStrategyScript(strategyScriptDto)
}

// renderedStrategyScript is the one shape reading, saving and rewriting all hand back.
func renderedStrategyScript(strategyScriptDto strategyscript.StrategyScriptDto) (string, error) {
	payload, marshalError := json.Marshal(strategyScriptDto)
	if marshalError != nil {
		return "", fmt.Errorf("render strategy script: %w", marshalError)
	}

	return string(payload), nil
}

// StrategyScriptCreateAssistantQuery lets the assistant save a new algorithm; deleting is
// deliberately not offered, since a mistaken delete loses work that cannot be recovered.
type StrategyScriptCreateAssistantQuery struct {
	strategyScriptApplication    *strategyscript.StrategyScriptApplication
	assistantRevisionApplication *AssistantRevisionApplication
}

func NewStrategyScriptCreateAssistantQuery(
	strategyScriptApplication *strategyscript.StrategyScriptApplication,
	assistantRevisionApplication *AssistantRevisionApplication,
) *StrategyScriptCreateAssistantQuery {
	return &StrategyScriptCreateAssistantQuery{
		strategyScriptApplication:    strategyScriptApplication,
		assistantRevisionApplication: assistantRevisionApplication,
	}
}

func (strategyScriptCreateAssistantQuery *StrategyScriptCreateAssistantQuery) Name() string {
	return "create_strategy_script"
}

func (strategyScriptCreateAssistantQuery *StrategyScriptCreateAssistantQuery) Description() string {
	return "存下一支新的策略腳本（名稱＋指標算式＋指標值種類＋參數）。" +
		"名稱不得與既有策略腳本重複。存起來不代表跑起來——算式對不對要等真的拿去算才知道。"
}

func (strategyScriptCreateAssistantQuery *StrategyScriptCreateAssistantQuery) ArgumentSchema() string {
	return `{"type":"object","properties":{` + strategyScriptWriteArgumentSchema +
		`},"required":["name","script"],"additionalProperties":false}`
}

func (strategyScriptCreateAssistantQuery *StrategyScriptCreateAssistantQuery) Run(
	executionContext context.Context, origin AssistantQueryOriginVo, arguments string,
) (string, error) {
	writeArguments := strategyScriptWriteAssistantArguments{}
	if unmarshalError := json.Unmarshal([]byte(arguments), &writeArguments); unmarshalError != nil {
		return "", fmt.Errorf("%w: 參數不是合法的 JSON: %w", ErrAssistantQueryArgument,
			wiretypename.Keep(unmarshalError, wiretypename.AssistantQueries))
	}

	strategyScriptDto, createError := strategyScriptCreateAssistantQuery.strategyScriptApplication.CreateStrategyScript(
		executionContext, writeArguments.ToWriteDto(0, origin.ViewerID))
	if createError != nil {
		return "", createError
	}

	strategyScriptCreateAssistantQuery.assistantRevisionApplication.RecordCreation(
		executionContext, origin, AssistantRevisionSubjectStrategyScript, strategyScriptDto.ID)

	return renderedStrategyScript(strategyScriptDto)
}

// StrategyScriptUpdateAssistantQuery lets the assistant rewrite a saved algorithm; a rewrite replaces every field,
// so the assistant is told to read the script first, and a script the person already had is only proposed.
type StrategyScriptUpdateAssistantQuery struct {
	assistantRevisionApplication *AssistantRevisionApplication
}

func NewStrategyScriptUpdateAssistantQuery(
	assistantRevisionApplication *AssistantRevisionApplication,
) *StrategyScriptUpdateAssistantQuery {
	return &StrategyScriptUpdateAssistantQuery{assistantRevisionApplication: assistantRevisionApplication}
}

func (strategyScriptUpdateAssistantQuery *StrategyScriptUpdateAssistantQuery) Name() string {
	return "update_strategy_script"
}

func (strategyScriptUpdateAssistantQuery *StrategyScriptUpdateAssistantQuery) Description() string {
	return "改寫一支既有策略腳本，包含它的參數——新增、改名、改種類、改預設值、移除某個參數都在這裡做。" +
		"這是整包覆蓋：沒送的欄位與沒列進 parameters 的參數都會被清掉，" +
		"所以請先用 get_strategy_script 讀回來，改你要改的，其餘（含每個要保留的參數）原樣送回。改回自己原本的名稱不算重複。" +
		"**這段對話裡你自己剛建立、而且沒有任何機器人用到的**策略腳本會直接改好；" +
		"其餘的（使用者本來就有的、別段對話建立的、有機器人在用的）只會變成一筆「等使用者確認的修改」，" +
		"在使用者按下確認之前一個字都不會變——回傳會明講 pending，這時候要告訴使用者請他確認，不要說已經改好。" +
		"確認時如果有執行中的機器人在用這支腳本，確認會被擋下，使用者得先停掉它們。"
}

func (strategyScriptUpdateAssistantQuery *StrategyScriptUpdateAssistantQuery) ArgumentSchema() string {
	return `{"type":"object","properties":{` +
		`"strategyScriptId":{"type":"integer","description":"要改寫的策略腳本識別碼"},` +
		strategyScriptWriteArgumentSchema +
		`},"required":["strategyScriptId","name","script"],"additionalProperties":false}`
}

func (strategyScriptUpdateAssistantQuery *StrategyScriptUpdateAssistantQuery) Run(
	executionContext context.Context, origin AssistantQueryOriginVo, arguments string,
) (string, error) {
	return strategyScriptUpdateAssistantQuery.assistantRevisionApplication.Revise(
		executionContext, origin, AssistantRevisionSubjectStrategyScript, arguments)
}

// StrategyScriptRevisionApplier reads a rewrite in the shape update_strategy_script takes and carries it out
// through the same rewrite a person makes.
type StrategyScriptRevisionApplier struct {
	strategyScriptApplication *strategyscript.StrategyScriptApplication
}

func NewStrategyScriptRevisionApplier(
	strategyScriptApplication *strategyscript.StrategyScriptApplication,
) *StrategyScriptRevisionApplier {
	return &StrategyScriptRevisionApplier{strategyScriptApplication: strategyScriptApplication}
}

func (strategyScriptRevisionApplier *StrategyScriptRevisionApplier) SubjectKind() AssistantRevisionSubjectKindVo {
	return AssistantRevisionSubjectStrategyScript
}

func (strategyScriptRevisionApplier *StrategyScriptRevisionApplier) Inspect(
	executionContext context.Context, viewerID uint, content string,
) (strategyscript.RewriteTargetDto, error) {
	writeDto, readError := strategyScriptRevisionApplier.writeDtoOf(viewerID, content)
	if readError != nil {
		return strategyscript.RewriteTargetDto{}, readError
	}

	return strategyScriptRevisionApplier.strategyScriptApplication.InspectStrategyScriptRewrite(
		executionContext, writeDto)
}

func (strategyScriptRevisionApplier *StrategyScriptRevisionApplier) Apply(
	executionContext context.Context, viewerID uint, content string,
) (string, error) {
	writeDto, readError := strategyScriptRevisionApplier.writeDtoOf(viewerID, content)
	if readError != nil {
		return "", readError
	}

	strategyScriptDto, updateError := strategyScriptRevisionApplier.strategyScriptApplication.UpdateStrategyScript(
		executionContext, writeDto)
	if updateError != nil {
		return "", updateError
	}

	return renderedStrategyScript(strategyScriptDto)
}

func (strategyScriptRevisionApplier *StrategyScriptRevisionApplier) writeDtoOf(
	viewerID uint, content string,
) (strategyscript.StrategyScriptWriteDto, error) {
	// Unknown fields are refused rather than dropped, so what the owner reviews is exactly what gets written.
	decoder := json.NewDecoder(strings.NewReader(content))
	decoder.DisallowUnknownFields()
	writeArguments := strategyScriptWriteAssistantArguments{}
	if unmarshalError := decoder.Decode(&writeArguments); unmarshalError != nil {
		return strategyscript.StrategyScriptWriteDto{}, fmt.Errorf(
			"%w: 參數不是合法的 JSON: %w", ErrAssistantQueryArgument,
			wiretypename.Keep(unmarshalError, wiretypename.AssistantQueries))
	}
	// Anything after the arguments would be shown to the owner yet never written, and would break reading them back.
	if decoder.More() {
		return strategyscript.StrategyScriptWriteDto{}, fmt.Errorf(
			"%w: 參數只能是一個 JSON 物件，後面不得再有其他內容", ErrAssistantQueryArgument)
	}

	return writeArguments.ToWriteDto(writeArguments.StrategyScriptID, viewerID), nil
}

type strategyScriptParameterAssistantArgument struct {
	Name         string  `json:"name"`
	Kind         string  `json:"kind"`
	DefaultValue float64 `json:"defaultValue"`
}

// strategyScriptWriteAssistantArguments serves both save and rewrite, since a rewrite replaces
// every field; a zero identifier means the script is new.
type strategyScriptWriteAssistantArguments struct {
	StrategyScriptID uint                                       `json:"strategyScriptId"`
	Name             string                                     `json:"name"`
	Description      string                                     `json:"description"`
	Script           string                                     `json:"script"`
	ResultType       string                                     `json:"resultType"`
	Parameters       []strategyScriptParameterAssistantArgument `json:"parameters"`
}

// ToWriteDto takes the identity and owner from the calling capability, never from the assistant,
// which always acts for whoever asked it.
func (strategyScriptWriteAssistantArguments strategyScriptWriteAssistantArguments) ToWriteDto(id uint, ownerID uint) strategyscript.StrategyScriptWriteDto {
	parameterWriteDtos := make([]strategyscript.StrategyScriptParameterWriteDto, 0, len(strategyScriptWriteAssistantArguments.Parameters))
	for _, parameter := range strategyScriptWriteAssistantArguments.Parameters {
		parameterWriteDtos = append(parameterWriteDtos, strategyscript.StrategyScriptParameterWriteDto{
			Name:         parameter.Name,
			Kind:         parameter.Kind,
			DefaultValue: parameter.DefaultValue,
		})
	}

	return strategyscript.StrategyScriptWriteDto{
		ID:          id,
		OwnerID:     ownerID,
		Name:        strategyScriptWriteAssistantArguments.Name,
		Description: strategyScriptWriteAssistantArguments.Description,
		Script:      strategyScriptWriteAssistantArguments.Script,
		ResultType:  strategyScriptWriteAssistantArguments.ResultType,
		Parameters:  parameterWriteDtos,
	}
}

// strategyScriptWriteArgumentSchema is shared by both writing capabilities, which differ only in
// whether the identifier is required.
const strategyScriptWriteArgumentSchema = `` +
	`"description":{"type":"string","description":"這支策略腳本在做什麼，發佈到市集時別人只看得到這一段"},` +
	`"name":{"type":"string","description":"策略腳本名稱，不得空白、不得與既有策略腳本重複，上限 128 字"},` +
	`"script":{"type":"string","description":"指標算式（Go 函式本文），不得空白"},` +
	`"resultType":{"type":"string","enum":["float","floatList","bool","boolList","signal"],` +
	`"description":"指標值種類，未給視為 float。要給交易策略當信號來源的腳本一律用 signal"},` +
	`"parameters":{"type":"array","description":"這支策略腳本自己的參數","items":{"type":"object","properties":{` +
	`"name":{"type":"string"},` +
	`"kind":{"type":"string","enum":["lookbackCount","number","boolean"],"description":"lookbackCount 是要看過去幾根，number 是任意數字，boolean 是是非"},` +
	`"defaultValue":{"type":"number"}` +
	`},"required":["name","kind"],"additionalProperties":false}}`
