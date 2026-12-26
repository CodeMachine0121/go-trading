package assistant

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/shopspring/decimal"

	"github.com/CodeMachine0121/go-trading/internal/backtest"
	"github.com/CodeMachine0121/go-trading/internal/position"
	"github.com/CodeMachine0121/go-trading/internal/strategyscript"
	"github.com/CodeMachine0121/go-trading/internal/tradingstrategy"
	"github.com/CodeMachine0121/go-trading/internal/utilities/submitteddecimal"
	"github.com/CodeMachine0121/go-trading/internal/utilities/wiretypename"
)

// TradingStrategyListAssistantQuery lets the assistant find the person's existing trading
// strategies, e.g. to resume "the one we built yesterday".
type TradingStrategyListAssistantQuery struct {
	tradingStrategyApplication *tradingstrategy.TradingStrategyApplication
}

func NewTradingStrategyListAssistantQuery(
	tradingStrategyApplication *tradingstrategy.TradingStrategyApplication,
) *TradingStrategyListAssistantQuery {
	return &TradingStrategyListAssistantQuery{tradingStrategyApplication: tradingStrategyApplication}
}

func (tradingStrategyListAssistantQuery *TradingStrategyListAssistantQuery) Name() string {
	return "list_trading_strategies"
}

func (tradingStrategyListAssistantQuery *TradingStrategyListAssistantQuery) Description() string {
	return "列出使用者自己的每一份交易策略：識別碼、名稱、來源代號與各來源的彙總刻度。" +
		"不含條件樹與參數值——要看完整內容請用 get_trading_strategy 指名一份。" +
		"刻度帶在這裡，是為了讓你一眼看出哪一份的來源刻度不一致、因而重演不了。"
}

func (tradingStrategyListAssistantQuery *TradingStrategyListAssistantQuery) ArgumentSchema() string {
	return `{"type":"object","properties":{},"additionalProperties":false}`
}

// tradingStrategyDigest lists a trading strategy without its trees.
type tradingStrategyDigest struct {
	ID           uint     `json:"id"`
	Name         string   `json:"name"`
	SourceLabels []string `json:"sourceLabels"`
	// AggregationIntervals lists each source's interval in order; more than one distinct value means
	// the strategy cannot be replayed.
	AggregationIntervals []string `json:"aggregationIntervals"`
}

// Run lists every trading strategy the asker owns; holding none is an answer, not a refusal.
func (tradingStrategyListAssistantQuery *TradingStrategyListAssistantQuery) Run(
	executionContext context.Context, origin AssistantQueryOriginVo, _ string,
) (string, error) {
	tradingStrategyDtos, listError := tradingStrategyListAssistantQuery.tradingStrategyApplication.
		ListTradingStrategies(executionContext, origin.ViewerID)
	if listError != nil {
		return "", listError
	}

	digests := make([]tradingStrategyDigest, 0, len(tradingStrategyDtos))
	for _, tradingStrategyDto := range tradingStrategyDtos {
		sourceLabels := make([]string, 0, len(tradingStrategyDto.SignalSources))
		aggregationIntervals := make([]string, 0, len(tradingStrategyDto.SignalSources))
		for _, signalSource := range tradingStrategyDto.SignalSources {
			sourceLabels = append(sourceLabels, signalSource.Label)
			aggregationIntervals = append(aggregationIntervals, signalSource.AggregationInterval)
		}

		digests = append(digests, tradingStrategyDigest{
			ID:                   tradingStrategyDto.ID,
			Name:                 tradingStrategyDto.Name,
			SourceLabels:         sourceLabels,
			AggregationIntervals: aggregationIntervals,
		})
	}

	payload, marshalError := json.Marshal(struct {
		TradingStrategies []tradingStrategyDigest `json:"tradingStrategies"`
	}{TradingStrategies: digests})
	if marshalError != nil {
		return "", fmt.Errorf("render trading strategies: %w", marshalError)
	}

	return string(payload), nil
}

type tradingStrategyGetAssistantArguments struct {
	TradingStrategyID uint `json:"tradingStrategyId"`
}

// TradingStrategyGetAssistantQuery hands over a trading strategy in full so a rewrite can send the
// rest back unchanged; someone else's reads exactly like a missing one, so IDs reveal no owners.
type TradingStrategyGetAssistantQuery struct {
	tradingStrategyApplication *tradingstrategy.TradingStrategyApplication
}

func NewTradingStrategyGetAssistantQuery(
	tradingStrategyApplication *tradingstrategy.TradingStrategyApplication,
) *TradingStrategyGetAssistantQuery {
	return &TradingStrategyGetAssistantQuery{tradingStrategyApplication: tradingStrategyApplication}
}

func (tradingStrategyGetAssistantQuery *TradingStrategyGetAssistantQuery) Name() string {
	return "get_trading_strategy"
}

func (tradingStrategyGetAssistantQuery *TradingStrategyGetAssistantQuery) Description() string {
	return "以識別碼讀一份交易策略的完整內容：每個信號來源（代號、指名哪支腳本、彙總刻度、參數值）" +
		"與買入、賣出兩棵條件樹。要改一份交易策略之前一定要先讀，因為 update_trading_strategy 是整包覆蓋。"
}

func (tradingStrategyGetAssistantQuery *TradingStrategyGetAssistantQuery) ArgumentSchema() string {
	return `{"type":"object","properties":{` +
		`"tradingStrategyId":{"type":"integer","description":"交易策略識別碼"}` +
		`},"required":["tradingStrategyId"],"additionalProperties":false}`
}

func (tradingStrategyGetAssistantQuery *TradingStrategyGetAssistantQuery) Run(
	executionContext context.Context, origin AssistantQueryOriginVo, arguments string,
) (string, error) {
	getArguments := tradingStrategyGetAssistantArguments{}
	if unmarshalError := json.Unmarshal([]byte(arguments), &getArguments); unmarshalError != nil {
		return "", fmt.Errorf("%w: 參數不是合法的 JSON: %w", ErrAssistantQueryArgument,
			wiretypename.Keep(unmarshalError, wiretypename.AssistantQueries))
	}

	tradingStrategyDto, findError := tradingStrategyGetAssistantQuery.tradingStrategyApplication.
		GetTradingStrategy(executionContext, origin.ViewerID, getArguments.TradingStrategyID)
	if findError != nil {
		return "", findError
	}

	return renderedTradingStrategy(tradingStrategyDto)
}

// TradingStrategyCreateAssistantQuery lets the assistant assemble scripts and buy/sell trees into
// a saved trading strategy; deleting is not offered, and domain refusals go back for it to fix.
type TradingStrategyCreateAssistantQuery struct {
	tradingStrategyApplication   *tradingstrategy.TradingStrategyApplication
	assistantRevisionApplication *AssistantRevisionApplication
}

func NewTradingStrategyCreateAssistantQuery(
	tradingStrategyApplication *tradingstrategy.TradingStrategyApplication,
	assistantRevisionApplication *AssistantRevisionApplication,
) *TradingStrategyCreateAssistantQuery {
	return &TradingStrategyCreateAssistantQuery{
		tradingStrategyApplication:   tradingStrategyApplication,
		assistantRevisionApplication: assistantRevisionApplication,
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
	writeArguments := tradingStrategyWriteAssistantArguments{}
	if unmarshalError := json.Unmarshal([]byte(arguments), &writeArguments); unmarshalError != nil {
		return "", fmt.Errorf("%w: 參數不是合法的 JSON: %w", ErrAssistantQueryArgument,
			wiretypename.Keep(unmarshalError, wiretypename.AssistantQueries))
	}

	tradingStrategyDto, createError := tradingStrategyCreateAssistantQuery.tradingStrategyApplication.
		CreateTradingStrategy(executionContext, origin.ViewerID, writeArguments.ToWriteDto(0))
	if createError != nil {
		return "", createError
	}

	tradingStrategyCreateAssistantQuery.assistantRevisionApplication.RecordCreation(
		executionContext, origin, AssistantRevisionSubjectTradingStrategy, tradingStrategyDto.ID)

	return renderedTradingStrategy(tradingStrategyDto)
}

// TradingStrategyUpdateAssistantQuery lets the assistant rewrite a trading strategy, which replaces every field
// (so it must read first); a strategy the person already had is only proposed, for the person to confirm.
type TradingStrategyUpdateAssistantQuery struct {
	assistantRevisionApplication *AssistantRevisionApplication
}

func NewTradingStrategyUpdateAssistantQuery(
	assistantRevisionApplication *AssistantRevisionApplication,
) *TradingStrategyUpdateAssistantQuery {
	return &TradingStrategyUpdateAssistantQuery{assistantRevisionApplication: assistantRevisionApplication}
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
	return tradingStrategyUpdateAssistantQuery.assistantRevisionApplication.Revise(
		executionContext, origin, AssistantRevisionSubjectTradingStrategy, arguments)
}

// tradingStrategyBacktestAssistantArguments carries no interval, algorithm or trading mode
// because the trading strategy defines them; amounts arrive as text so money is never a float.
type tradingStrategyBacktestAssistantArguments struct {
	TradingStrategyID uint      `json:"tradingStrategyId"`
	Symbol            string    `json:"symbol"`
	StartTime         time.Time `json:"startTime"`
	EndTime           time.Time `json:"endTime"`
	InitialCapital    string    `json:"initialCapital"`
	// PositionSizingValue goes with PositionSizingMode; staking everything needs no figure.
	PositionSizingMode  string `json:"positionSizingMode"`
	PositionSizingValue string `json:"positionSizingValue"`
	// StopLossPercentage, TakeProfitPercentage, the two cost percentages and slippage are optional (left out,
	// nothing is simulated or charged) and mirror the person's path so both get the same report card.
	StopLossPercentage   string `json:"stopLossPercentage"`
	TakeProfitPercentage string `json:"takeProfitPercentage"`
	EntryCostPercentage  string `json:"entryCostPercentage"`
	ExitCostPercentage   string `json:"exitCostPercentage"`
	SlippagePercentage   string `json:"slippagePercentage"`
}

// ToRequestDto reads each amount as an exact decimal and refuses one it cannot read, since a zero in its place would
// replay without that stop, cost or slippage and never say so. It also refuses one too big to calculate with. An amount
// left out stays zero.
func (arguments tradingStrategyBacktestAssistantArguments) ToRequestDto() (backtest.TradingStrategyBacktestRequestDto, error) {
	requestDto := backtest.TradingStrategyBacktestRequestDto{
		Symbol:             arguments.Symbol,
		StartTime:          arguments.StartTime,
		EndTime:            arguments.EndTime,
		PositionSizingMode: arguments.PositionSizingMode,
	}

	for _, amount := range []struct {
		argumentName string
		given        string
		target       *decimal.Decimal
	}{
		{"initialCapital", arguments.InitialCapital, &requestDto.InitialCapital},
		{"positionSizingValue", arguments.PositionSizingValue, &requestDto.PositionSizingValue},
		{"stopLossPercentage", arguments.StopLossPercentage, &requestDto.StopLossPercentage},
		{"takeProfitPercentage", arguments.TakeProfitPercentage, &requestDto.TakeProfitPercentage},
		{"entryCostPercentage", arguments.EntryCostPercentage, &requestDto.EntryCostPercentage},
		{"exitCostPercentage", arguments.ExitCostPercentage, &requestDto.ExitCostPercentage},
		{"slippagePercentage", arguments.SlippagePercentage, &requestDto.SlippagePercentage},
	} {
		if amount.given == "" {
			continue
		}

		submittedAmount, readError := submitteddecimal.NewSubmittedDecimalVo(amount.given)
		if errors.Is(readError, submitteddecimal.ErrSubmittedDecimalOutOfRange) {
			return backtest.TradingStrategyBacktestRequestDto{}, fmt.Errorf(
				"%w: %s %w", ErrAssistantQueryArgument, amount.argumentName, readError)
		}
		if readError != nil {
			return backtest.TradingStrategyBacktestRequestDto{}, fmt.Errorf(
				"%w: %s 必須是數字（例如 0.05），收到的是「%s」",
				ErrAssistantQueryArgument, amount.argumentName, amount.given)
		}
		*amount.target = submittedAmount.ToDecimal()
	}

	return requestDto, nil
}

// mostRecentClosedTrades keeps the last closedTradeLimit round trips, since recent behaviour
// decides adjustments, plus a notice when trades were left out (empty when none were).
func mostRecentClosedTrades(closedTrades []position.ClosedTradeDto) ([]position.ClosedTradeDto, string) {
	if len(closedTrades) <= closedTradeLimit {
		return closedTrades, ""
	}

	return closedTrades[len(closedTrades)-closedTradeLimit:], fmt.Sprintf(
		"這次重演共有 %d 筆交易，上面只列出最近的 %d 筆。成績單裡的數字是全部 %d 筆算出來的。",
		len(closedTrades), closedTradeLimit, len(closedTrades))
}

// closedTradeLimit caps round trips per replay because each result is replayed to the assistant
// on every later round, and fifty is enough to judge behaviour while the summary counts them all.
const closedTradeLimit = 50

// tradingStrategyBacktestReport is its own shape so the assistant gets the report card and round
// trips without the equity curve, which the HTTP path still needs for drawing.
type tradingStrategyBacktestReport struct {
	Symbol   string `json:"symbol"`
	Interval string `json:"interval"`
	// StartTime and EndTime are the replayed range, with an end in an unfinished interval pulled back.
	StartTime       time.Time                   `json:"startTime"`
	EndTime         time.Time                   `json:"endTime"`
	UsedCandleCount int                         `json:"usedCandleCount"`
	Summary         backtest.BacktestSummaryDto `json:"summary"`
	// ClosedTradesTruncated says outright when older trades were dropped, since nothing in the list
	// itself would reveal it.
	ClosedTrades          []position.ClosedTradeDto `json:"closedTrades"`
	ClosedTradesTruncated string                    `json:"closedTradesTruncated,omitempty"`
}

// TradingStrategyBacktestAssistantQuery lets the assistant replay the rules it built and iterate
// on them; nothing is stored, since it will run many times while converging.
type TradingStrategyBacktestAssistantQuery struct {
	tradingStrategyBacktestApplication *backtest.TradingStrategyBacktestApplication
}

func NewTradingStrategyBacktestAssistantQuery(
	tradingStrategyBacktestApplication *backtest.TradingStrategyBacktestApplication,
) *TradingStrategyBacktestAssistantQuery {
	return &TradingStrategyBacktestAssistantQuery{
		tradingStrategyBacktestApplication: tradingStrategyBacktestApplication,
	}
}

func (tradingStrategyBacktestAssistantQuery *TradingStrategyBacktestAssistantQuery) Name() string {
	return "run_trading_strategy_backtest"
}

func (tradingStrategyBacktestAssistantQuery *TradingStrategyBacktestAssistantQuery) Description() string {
	return "拿一段已經發生過的歷史，把一份交易策略從頭重演一遍，交回成績單與每一筆進出場。" +
		"沒有彙總刻度可以給——那是這份交易策略的信號來源自己說的，而且每個來源必須一致，不一致會整次拒絕。" +
		"交易明細只給最近 50 筆，超過時會明講；成績單裡的數字一律是全部交易算出來的。" +
		"**這個系統的重演只做現貨**：買入時空手就開倉，已經有倉位就當作沒聽到；" +
		"賣出就平倉把錢收回來、之後空手等下一個買點；空手時聽到賣出什麼都不做。" +
		"沒有交易模式可以給，也沒有槓桿可以開——借錢、做空與強制平倉是合約帳戶的事，" +
		"那是另外一件事，這裡做不到。使用者提到要放空或上槓桿時，直接說這個系統目前只重演現貨，" +
		"不要替他改成別的設定去湊。" +
		"成績單裡的「打架棒數」(conflictedCandleCount) 一定要看：它是買入與賣出同時成立的棒數，" +
		"那幾棒一律不動作。兩百棒裡打架一百八十棒的交易策略，成績單會很漂亮（幾乎沒有交易），" +
		"但那代表它根本沒有在做決定，不是它很穩。" +
		"止損止盈（stopLossPercentage／takeProfitPercentage）不給就不模擬，" +
		"成績單會是照「一路抱到訊號叫你走」算出來的。" +
		"交易成本（entryCostPercentage／exitCostPercentage）不給就當交易免費——那會讓成績單偏樂觀，" +
		"而且交易越頻繁偏得越多：台股一趟進出約 0.47%，一年兩百趟光成本就吃掉六成本金。" +
		"使用者問「扣掉手續費還賺嗎」，或在比較兩支交易頻率差很多的策略時，一定要把費率填進去再跑一次。" +
		"成績單的 totalTransactionCost 是這次總共付掉多少；每一筆交易的 profit 已經是扣掉成本後的淨額，" +
		"勝率也是照淨額算的。" +
		"滑點（slippagePercentage）不給就當每一次都成交在那個價位本身——買不貴、賣不便宜，" +
		"短線策略會偏樂觀；填了，每一次成交都往不利方向偏那麼多（買貴、賣便宜）。" +
		"重演的是過去，不是對未來的保證；結果不留存，每次問都重算一遍。"
}

func (tradingStrategyBacktestAssistantQuery *TradingStrategyBacktestAssistantQuery) ArgumentSchema() string {
	return `{"type":"object","properties":{` +
		`"tradingStrategyId":{"type":"integer","description":"要重演哪一份交易策略"},` +
		`"symbol":{"type":"string","description":"交易標的代號，例如 BTCUSDT"},` +
		`"startTime":{"type":"string","description":"從哪一刻開始，ISO 8601 世界標準時間，例如 2026-09-10T00:00:00Z"},` +
		`"endTime":{"type":"string","description":"到哪一刻為止，ISO 8601 世界標準時間。指向未來時讀作現在"},` +
		`"initialCapital":{"type":"string","description":"手上一開始有多少錢，以字串給精確數字（例如 \"500000\"），必須大於零"},` +
		`"positionSizingMode":{"type":"string","enum":["allIn","percentage","fixedAmount"],` +
		`"description":"每次開倉押多少：allIn 全押（不必給 positionSizingValue）、percentage 押帳戶的百分之幾、fixedAmount 每次押固定金額"},` +
		`"positionSizingValue":{"type":"string","description":"配合 positionSizingMode 的數字，以字串給（percentage 給 0 到 100、fixedAmount 給金額）；allIn 時不必給"},` +
		`"stopLossPercentage":{"type":"string","description":"止損價離進場價幾個百分點，以字串給（例如 \"2\"）。不給就不模擬止損；0 到 100"},` +
		`"takeProfitPercentage":{"type":"string","description":"止盈價離進場價幾個百分點，以字串給。不給就不模擬止盈；0 到 100"},` +
		`"entryCostPercentage":{"type":"string","description":"開倉付的手續費，佔押注金額的百分之幾，以字串給（台股手續費六折約 \"0.0855\"、幣安約 \"0.1\"）。不給就當交易免費；0 到 100"},` +
		`"exitCostPercentage":{"type":"string","description":"平倉付的手續費與稅，佔成交金額的百分之幾，以字串給（台股六折含證交稅約 \"0.3855\"）。不給就跟 entryCostPercentage 一樣；0 到 100"},` +
		`"slippagePercentage":{"type":"string","description":"每次成交往不利方向偏幾個百分點（買貴、賣便宜），以字串給（例如 \"0.05\"）。不給就不計；0 到 100"}` +
		`},"required":["tradingStrategyId","symbol","startTime","endTime","initialCapital","positionSizingMode"],` +
		`"additionalProperties":false}`
}

func (tradingStrategyBacktestAssistantQuery *TradingStrategyBacktestAssistantQuery) Run(
	executionContext context.Context, origin AssistantQueryOriginVo, arguments string,
) (string, error) {
	backtestArguments := tradingStrategyBacktestAssistantArguments{}
	if unmarshalError := json.Unmarshal([]byte(arguments), &backtestArguments); unmarshalError != nil {
		return "", fmt.Errorf("%w: 參數不是合法的 JSON: %w", ErrAssistantQueryArgument,
			wiretypename.Keep(unmarshalError, wiretypename.AssistantQueries))
	}

	requestDto, amountError := backtestArguments.ToRequestDto()
	if amountError != nil {
		return "", amountError
	}

	resultDto, replayError := tradingStrategyBacktestAssistantQuery.tradingStrategyBacktestApplication.
		RunTradingStrategyBacktest(
			executionContext, origin.ViewerID, backtestArguments.TradingStrategyID, requestDto)
	if replayError != nil {
		return "", replayError
	}

	closedTrades, truncationNotice := mostRecentClosedTrades(resultDto.ClosedTrades)

	payload, marshalError := json.Marshal(tradingStrategyBacktestReport{
		Symbol:                resultDto.Symbol,
		Interval:              resultDto.Interval,
		StartTime:             resultDto.StartTime,
		EndTime:               resultDto.EndTime,
		UsedCandleCount:       resultDto.UsedCandleCount,
		Summary:               resultDto.Summary,
		ClosedTrades:          closedTrades,
		ClosedTradesTruncated: truncationNotice,
	})
	if marshalError != nil {
		return "", fmt.Errorf("render backtest report: %w", marshalError)
	}

	return string(payload), nil
}

// TradingStrategyRevisionApplier reads a rewrite in the shape update_trading_strategy takes and carries it out
// through the same rewrite a person makes, running-bot refusal included.
type TradingStrategyRevisionApplier struct {
	tradingStrategyApplication *tradingstrategy.TradingStrategyApplication
}

func NewTradingStrategyRevisionApplier(
	tradingStrategyApplication *tradingstrategy.TradingStrategyApplication,
) *TradingStrategyRevisionApplier {
	return &TradingStrategyRevisionApplier{tradingStrategyApplication: tradingStrategyApplication}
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

	return tradingStrategyRevisionApplier.tradingStrategyApplication.InspectTradingStrategyRewrite(
		executionContext, viewerID, writeDto)
}

func (tradingStrategyRevisionApplier *TradingStrategyRevisionApplier) Apply(
	executionContext context.Context, viewerID uint, content string,
) (string, error) {
	writeDto, readError := tradingStrategyRevisionApplier.writeDtoOf(content)
	if readError != nil {
		return "", readError
	}

	tradingStrategyDto, updateError := tradingStrategyRevisionApplier.tradingStrategyApplication.
		UpdateTradingStrategy(executionContext, viewerID, writeDto)
	if updateError != nil {
		return "", updateError
	}

	return renderedTradingStrategy(tradingStrategyDto)
}

func (tradingStrategyRevisionApplier *TradingStrategyRevisionApplier) writeDtoOf(
	content string,
) (tradingstrategy.TradingStrategyWriteDto, error) {
	// Unknown fields are refused rather than dropped, so what the owner reviews is exactly what gets written.
	decoder := json.NewDecoder(strings.NewReader(content))
	decoder.DisallowUnknownFields()
	writeArguments := tradingStrategyWriteAssistantArguments{}
	if unmarshalError := decoder.Decode(&writeArguments); unmarshalError != nil {
		return tradingstrategy.TradingStrategyWriteDto{}, fmt.Errorf(
			"%w: 參數不是合法的 JSON: %w", ErrAssistantQueryArgument,
			wiretypename.Keep(unmarshalError, wiretypename.AssistantQueries))
	}
	// Anything after the arguments would be shown to the owner yet never written, and would break reading them back.
	if decoder.More() {
		return tradingstrategy.TradingStrategyWriteDto{}, fmt.Errorf(
			"%w: 參數只能是一個 JSON 物件，後面不得再有其他內容", ErrAssistantQueryArgument)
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

// renderedTradingStrategy is the one shape building, rewriting and reading all hand back.
func renderedTradingStrategy(tradingStrategyDto tradingstrategy.TradingStrategyDto) (string, error) {
	payload, marshalError := json.Marshal(tradingStrategyDto)
	if marshalError != nil {
		return "", fmt.Errorf("render trading strategy: %w", marshalError)
	}

	return string(payload), nil
}
