package tradejournal

import (
	"errors"
	"fmt"
)

// ErrContractTradeValidation is the single sentinel for every trade rule violation; the wrapped message names the rule.
var ErrContractTradeValidation = errors.New("contract trade validation failed")

// ErrContractTradeNotFound also covers trades owned by someone else so identifiers can't be probed for existence.
var ErrContractTradeNotFound = errors.New("contract trade not found")

// ContractTradeNotFound words ErrContractTradeNotFound; somebody else's trade is answered with it too.
func ContractTradeNotFound(id uint) error {
	return fmt.Errorf("%w: 找不到這筆交易（識別碼 %d）", ErrContractTradeNotFound, id)
}

// ErrContractTradeOpenPositionExists keeps one open trade per symbol and direction, as the venue does.
var ErrContractTradeOpenPositionExists = errors.New("contract trade open position exists")

// ContractTradeOpenPositionExistsError carries the open trade so a caller can send the person straight to it.
type ContractTradeOpenPositionExistsError struct {
	OpenTradeID uint
	message     string
}

func (c ContractTradeOpenPositionExistsError) Error() string {
	return c.message
}

func (c ContractTradeOpenPositionExistsError) Unwrap() error {
	return ErrContractTradeOpenPositionExists
}

// ContractTradeOpenPositionExists leaves OpenTradeID zero when the database refused a racing second trade before its
// identifier was known.
func ContractTradeOpenPositionExists(symbol string, directionInWords string, openTradeID uint) error {
	if openTradeID == 0 {
		return ContractTradeOpenPositionExistsError{message: fmt.Sprintf("%s: %s %s 已有一筆持倉中的交易，請在那一筆加倉",
			ErrContractTradeOpenPositionExists, symbol, directionInWords)}
	}

	return ContractTradeOpenPositionExistsError{OpenTradeID: openTradeID, message: fmt.Sprintf(
		"%s: %s %s 已有持倉中的 #%d，請在那一筆加倉",
		ErrContractTradeOpenPositionExists, symbol, directionInWords, openTradeID)}
}

// ErrContractTradeLocked refuses changes to a closed trade's plan and positions so it keeps showing what the person
// meant then.
var ErrContractTradeLocked = errors.New("contract trade locked")

// ErrJournalLinkNotFound covers rounds the bot has forgotten and rounds of somebody else's bot alike.
var ErrJournalLinkNotFound = errors.New("journal link not found")

// ErrSpotTradeValidation is the single sentinel for every spot trade rule violation; the wrapped message names the
// rule.
var ErrSpotTradeValidation = errors.New("spot trade validation failed")

// ErrSpotTradeNotFound also covers trades owned by someone else so identifiers can't be probed for existence.
var ErrSpotTradeNotFound = errors.New("spot trade not found")

// SpotTradeNotFound words ErrSpotTradeNotFound; somebody else's trade is answered with it too.
func SpotTradeNotFound(id uint) error {
	return fmt.Errorf("%w: 找不到這筆交易（識別碼 %d）", ErrSpotTradeNotFound, id)
}

// ErrSpotTradeOpenHoldingExists keeps one holding per symbol, so buying more is added to it.
var ErrSpotTradeOpenHoldingExists = errors.New("spot trade open holding exists")

// SpotTradeOpenHoldingExistsError carries the open trade so a caller can send the person straight to it.
type SpotTradeOpenHoldingExistsError struct {
	OpenTradeID uint
	message     string
}

func (s SpotTradeOpenHoldingExistsError) Error() string {
	return s.message
}

func (s SpotTradeOpenHoldingExistsError) Unwrap() error {
	return ErrSpotTradeOpenHoldingExists
}

// SpotTradeOpenHoldingExists leaves OpenTradeID zero when the database refused a racing second trade before its
// identifier was known.
func SpotTradeOpenHoldingExists(symbol string, openTradeID uint) error {
	if openTradeID == 0 {
		return SpotTradeOpenHoldingExistsError{message: fmt.Sprintf("%s: %s 已有一筆持有中的交易，請在那一筆加買進",
			ErrSpotTradeOpenHoldingExists, symbol)}
	}

	return SpotTradeOpenHoldingExistsError{OpenTradeID: openTradeID, message: fmt.Sprintf(
		"%s: %s 已有持有中的 #%d，請在那一筆加買進", ErrSpotTradeOpenHoldingExists, symbol, openTradeID)}
}

// ErrSpotTradeLocked refuses changes to a closed trade's plan and fills so it keeps showing what the person meant then.
var ErrSpotTradeLocked = errors.New("spot trade locked")

var ErrTradeTagValidation = errors.New("trade tag validation failed")

// ErrTradeTagNotFound also covers tags owned by someone else.
var ErrTradeTagNotFound = errors.New("trade tag not found")

// TradeTagNotFound words ErrTradeTagNotFound; somebody else's tag is answered with it too.
func TradeTagNotFound(id uint) error {
	return fmt.Errorf("%w: 找不到識別碼為 %d 的標籤", ErrTradeTagNotFound, id)
}

// ErrTradeTagNameConflict is scoped to one owner and one kind of tag.
var ErrTradeTagNameConflict = errors.New("trade tag name already in use")

// ErrTradeTagInUse keeps a tag that statistics still count from disappearing under them.
var ErrTradeTagInUse = errors.New("trade tag in use")

var ErrTradeJournalSettingValidation = errors.New("trade journal setting validation failed")
