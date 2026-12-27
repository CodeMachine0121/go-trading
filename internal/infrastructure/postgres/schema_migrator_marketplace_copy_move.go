package postgres

import (
	"errors"
	"fmt"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/CodeMachine0121/go-trading/internal/strategyscript"
	"github.com/CodeMachine0121/go-trading/internal/tradingstrategy"
)

// retiredStrategyScriptAdoptionRow is a row of the table that recorded adoptions before adopting made a copy; it is
// read once, while moving to copies, and the table is then dropped.
type retiredStrategyScriptAdoptionRow struct {
	UserID           uint
	StrategyScriptID uint `gorm:"column:strategy_id"`
}

func (retiredStrategyScriptAdoptionRow) TableName() string {
	return "StrategyAdoptions"
}

// marketplaceCopyKey is one owner depending on one script someone else wrote.
type marketplaceCopyKey struct {
	ownerID                  uint
	originalStrategyScriptID uint
}

// marketplaceCopyMove turns every old adoption, and every signal source naming someone else's script, into a
// copy the owner holds, so no bot depends on another person's script. It lives for one transaction, remembering the
// copies made and the names taken so far.
type marketplaceCopyMove struct {
	transaction             *gorm.DB
	copiedStrategyScriptIDs map[marketplaceCopyKey]uint
	takenNamesByOwner       map[uint]map[string]bool
}

func newMarketplaceCopyMove(transaction *gorm.DB) *marketplaceCopyMove {
	return &marketplaceCopyMove{
		transaction:             transaction,
		copiedStrategyScriptIDs: map[marketplaceCopyKey]uint{},
		takenNamesByOwner:       map[uint]map[string]bool{},
	}
}

// run does nothing once there is nothing to move.
func (copyMove *marketplaceCopyMove) run() error {
	// The adoptions table is the mark that this database was never moved; once dropped, nothing runs again, so a
	// script withdrawn at the time and republished later is never copied to someone who did not adopt it.
	migrator := copyMove.transaction.Migrator()
	if !migrator.HasTable(&retiredStrategyScriptAdoptionRow{}) {
		return nil
	}

	adoptions := []retiredStrategyScriptAdoptionRow{}
	if read := copyMove.transaction.Find(&adoptions); read.Error != nil {
		return fmt.Errorf("read adoptions: %w", read.Error)
	}

	for _, adoption := range adoptions {
		if _, _, copyError := copyMove.copyFor(marketplaceCopyKey{
			ownerID: adoption.UserID, originalStrategyScriptID: adoption.StrategyScriptID,
		}); copyError != nil {
			return copyError
		}
	}

	scriptOwners, scriptOwnersError := copyMove.ownersOf(&strategyscript.StrategyScript{})
	if scriptOwnersError != nil {
		return scriptOwnersError
	}
	strategyOwners, strategyOwnersError := copyMove.ownersOf(&tradingstrategy.TradingStrategy{})
	if strategyOwnersError != nil {
		return strategyOwnersError
	}

	signalSources := []tradingstrategy.TradingStrategySignalSource{}
	if read := copyMove.transaction.Find(&signalSources); read.Error != nil {
		return fmt.Errorf("read signal sources: %w", read.Error)
	}

	for _, signalSource := range signalSources {
		scriptOwnerID, scriptExists := scriptOwners[signalSource.StrategyScriptID]
		strategyOwnerID := strategyOwners[signalSource.TradingStrategyID]
		if !scriptExists || scriptOwnerID == strategyOwnerID {
			continue
		}

		copiedStrategyScriptID, copied, copyError := copyMove.copyFor(marketplaceCopyKey{
			ownerID: strategyOwnerID, originalStrategyScriptID: signalSource.StrategyScriptID,
		})
		if copyError != nil {
			return copyError
		}
		if !copied {
			continue
		}

		if repointed := copyMove.transaction.Model(&tradingstrategy.TradingStrategySignalSource{}).
			Where(clause.Eq{Column: "id", Value: signalSource.ID}).
			Update("strategy_id", copiedStrategyScriptID); repointed.Error != nil {
			return fmt.Errorf("point signal source at its copy: %w", repointed.Error)
		}
	}

	if dropError := migrator.DropTable(&retiredStrategyScriptAdoptionRow{}); dropError != nil {
		return fmt.Errorf("drop retired adoptions: %w", dropError)
	}

	return nil
}

// copyFor returns the copy this owner holds, making it the first time it is asked for; false means there is nothing to hand out.
func (copyMove *marketplaceCopyMove) copyFor(key marketplaceCopyKey) (uint, bool, error) {
	if copiedStrategyScriptID, alreadyCopied := copyMove.copiedStrategyScriptIDs[key]; alreadyCopied {
		return copiedStrategyScriptID, true, nil
	}

	original := strategyscript.StrategyScript{}
	found := copyMove.transaction.Preload("Parameters").Preload("Publication").
		First(&original, key.originalStrategyScriptID)
	if errors.Is(found.Error, gorm.ErrRecordNotFound) {
		return 0, false, nil
	}
	if found.Error != nil {
		return 0, false, fmt.Errorf("read script to copy: %w", found.Error)
	}
	// A script its author took off the marketplace is not handed out again; its bots already halted.
	if original.Publication == nil {
		return 0, false, nil
	}

	takenNameSet, namesKnown := copyMove.takenNamesByOwner[key.ownerID]
	if !namesKnown {
		takenNames := []string{}
		if plucked := copyMove.transaction.Model(&strategyscript.StrategyScript{}).
			Where(clause.Eq{Column: "owner_id", Value: key.ownerID}).
			Pluck("name", &takenNames); plucked.Error != nil {
			return 0, false, fmt.Errorf("read names to avoid: %w", plucked.Error)
		}
		takenNameSet = make(map[string]bool, len(takenNames))
		for _, takenName := range takenNames {
			takenNameSet[takenName] = true
		}
		copyMove.takenNamesByOwner[key.ownerID] = takenNameSet
	}

	marketplaceCopy := strategyscript.NewStrategyScriptMarketplaceCopyDomain(original, key.ownerID, time.Now()).
		NamedAvoiding(takenNameSet).ToEntity()
	if created := copyMove.transaction.Create(&marketplaceCopy); created.Error != nil {
		return 0, false, fmt.Errorf("create marketplace copy: %w", created.Error)
	}

	copyMove.copiedStrategyScriptIDs[key] = marketplaceCopy.ID
	takenNameSet[marketplaceCopy.Name] = true

	return marketplaceCopy.ID, true, nil
}

// ownerRow is an identifier and its owner, which is all the move needs to know about scripts and strategies.
type ownerRow struct {
	ID      uint
	OwnerID uint
}

// ownersOf maps every row of a table to its owner; used for both scripts and trading strategies.
func (copyMove *marketplaceCopyMove) ownersOf(model any) (map[uint]uint, error) {
	rows := []ownerRow{}
	if read := copyMove.transaction.Model(model).Select("id", "owner_id").Find(&rows); read.Error != nil {
		return nil, fmt.Errorf("read owners: %w", read.Error)
	}

	owners := make(map[uint]uint, len(rows))
	for _, row := range rows {
		owners[row.ID] = row.OwnerID
	}

	return owners, nil
}
