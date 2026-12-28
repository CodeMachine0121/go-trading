package assistant

import (
	"fmt"
	"time"

	"github.com/CodeMachine0121/go-trading/internal/kcandle"
)

// AssistantCandleLimitDomain caps how many K candles an assistant query may return (far stricter than a person's limit, to bound cost) and flags truncation so the assistant does not mistake a partial stretch for the whole.
type AssistantCandleLimitDomain struct {
	count     int
	truncated bool
}

// NewAssistantCandleLimitDomain treats zero as "use the limit"; there is deliberately no way to ask for everything.
func NewAssistantCandleLimitDomain(limit int, requestedCount int) (AssistantCandleLimitDomain, error) {
	if requestedCount < 0 {
		return AssistantCandleLimitDomain{}, fmt.Errorf(
			"%w: 根數必須大於零", ErrAssistantQueryArgument)
	}

	if requestedCount == 0 {
		return AssistantCandleLimitDomain{count: limit, truncated: false}, nil
	}

	if requestedCount > limit {
		return AssistantCandleLimitDomain{count: limit, truncated: true}, nil
	}

	return AssistantCandleLimitDomain{count: requestedCount, truncated: false}, nil
}

func (assistantCandleLimitDomain AssistantCandleLimitDomain) Count() int {
	return assistantCandleLimitDomain.count
}

// IsTruncated means the assistant must be told it was shown less than it asked for.
func (assistantCandleLimitDomain AssistantCandleLimitDomain) IsTruncated() bool {
	return assistantCandleLimitDomain.truncated
}

// AssistantCandleStretchDomain is the stretch of market the assistant asked to see, and how much of it it is shown.
type AssistantCandleStretchDomain struct {
	candleLimit AssistantCandleLimitDomain
	startTime   time.Time
	endTime     time.Time
}

// NewAssistantCandleStretchDomain takes both moments as the assistant wrote them.
func NewAssistantCandleStretchDomain(
	candleLimit AssistantCandleLimitDomain, startTime string, endTime string,
) (AssistantCandleStretchDomain, error) {
	startsAt, startTimeError := assistantMomentOf(startTime, "startTime")
	if startTimeError != nil {
		return AssistantCandleStretchDomain{}, startTimeError
	}

	endsAt, endTimeError := assistantMomentOf(endTime, "endTime")
	if endTimeError != nil {
		return AssistantCandleStretchDomain{}, endTimeError
	}

	return AssistantCandleStretchDomain{candleLimit: candleLimit, startTime: startsAt, endTime: endsAt}, nil
}

func (stretch AssistantCandleStretchDomain) StartTime() time.Time {
	return stretch.startTime
}

func (stretch AssistantCandleStretchDomain) EndTime() time.Time {
	return stretch.endTime
}

// Shown keeps the newest candles up to the limit, because the assistant is asked about where the market is now. The note
// says when the stretch was empty or cut, so the assistant never reads a slice as the whole; otherwise it is empty.
func (stretch AssistantCandleStretchDomain) Shown(kCandleDtos []kcandle.KCandleDto) ([]kcandle.KCandleDto, string) {
	if len(kCandleDtos) == 0 {
		return kCandleDtos, "這段時間內沒有任何 K 線資料。"
	}

	shownCount := stretch.candleLimit.Count()
	if len(kCandleDtos) <= shownCount {
		return kCandleDtos, ""
	}

	return kCandleDtos[len(kCandleDtos)-shownCount:], fmt.Sprintf(
		"注意：這段時間共有 %d 根，已截斷，只給你最新的 %d 根。"+
			"下結論時不要把它當成整段的全貌；需要更早的部分請改用更長的彙總刻度或縮小時間區間。",
		len(kCandleDtos), shownCount)
}

// assistantMomentOf parses an RFC3339 moment the assistant named, refusing it as an argument
// error so the assistant can correct it.
func assistantMomentOf(namedMoment string, argumentName string) (time.Time, error) {
	moment, parseError := time.Parse(time.RFC3339, namedMoment)
	if parseError != nil {
		return time.Time{}, fmt.Errorf(
			"%w: %s 必須是 RFC3339 時間（例如 2026-09-04T00:00:00Z），收到的是「%s」",
			ErrAssistantQueryArgument, argumentName, namedMoment)
	}

	return moment.UTC(), nil
}
