package tradejournal

import (
	"fmt"
	"strings"
	"time"
)

// maximumFillsPerSubmission bounds one submission, so a single request cannot carry an unbounded batch.
const maximumFillsPerSubmission = 100

// TradeRulesDomain is what both journals ask before a trade is changed, refused in the words of the journal it is in.
type TradeRulesDomain struct {
	isOpen  bool
	wording TradeRulesWordingVo
}

func NewTradeRulesDomain(isOpen bool, wording TradeRulesWordingVo) TradeRulesDomain {
	return TradeRulesDomain{isOpen: isOpen, wording: wording}
}

func (rulesDomain TradeRulesDomain) CheckNewFill() error {
	if !rulesDomain.isOpen {
		return fmt.Errorf("%w: 這筆交易已經平倉，%s", rulesDomain.wording.LockedError, rulesDomain.wording.NoMoreFills)
	}

	return nil
}

func (rulesDomain TradeRulesDomain) CheckSubmittedFillCount(fillCount int) error {
	if fillCount == 0 || fillCount > maximumFillsPerSubmission {
		return fmt.Errorf("%w: 一次要加 1 到 %d 筆%s",
			rulesDomain.wording.ValidationError, maximumFillsPerSubmission, rulesDomain.wording.SubmittedFills)
	}

	return nil
}

// CheckRecordedFillChange is asked before a fill already recorded is amended or removed.
func (rulesDomain TradeRulesDomain) CheckRecordedFillChange() error {
	if !rulesDomain.isOpen {
		return fmt.Errorf("%w: 平倉後%s已鎖定，可以加附註或刪除整筆重記",
			rulesDomain.wording.LockedError, rulesDomain.wording.RecordedFills)
	}

	return nil
}

func (rulesDomain TradeRulesDomain) CheckPlan(planDto TradePlanWriteDto) error {
	if !rulesDomain.isOpen {
		return fmt.Errorf("%w: 平倉後計畫已鎖定，可以加附註", rulesDomain.wording.LockedError)
	}

	if planDto.Confidence != nil && (*planDto.Confidence < 1 || *planDto.Confidence > 5) {
		return fmt.Errorf("%w: 信心只能是 1 到 5", rulesDomain.wording.ValidationError)
	}

	return nil
}

func (rulesDomain TradeRulesDomain) CheckReview(reviewDto TradeReviewWriteDto) error {
	if rulesDomain.isOpen {
		return fmt.Errorf("%w: 平倉後才能檢討", rulesDomain.wording.ValidationError)
	}

	if reviewDto.ExecutionScore < 1 || reviewDto.ExecutionScore > 5 {
		return fmt.Errorf("%w: 執行評分只能是 1 到 5", rulesDomain.wording.ValidationError)
	}

	return nil
}

// NoteOf is the remark as it is kept; a blank one is refused.
func (rulesDomain TradeRulesDomain) NoteOf(content string, now time.Time) (TradeNoteDto, error) {
	trimmedContent := strings.TrimSpace(content)
	if trimmedContent == "" {
		return TradeNoteDto{}, fmt.Errorf("%w: 附註不得為空白", rulesDomain.wording.ValidationError)
	}

	return TradeNoteDto{Content: trimmedContent, CreatedAt: now.UTC()}, nil
}
