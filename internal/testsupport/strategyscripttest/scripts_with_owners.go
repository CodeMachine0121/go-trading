// Package strategyscripttest holds what the tests of several features set up the same way about strategy scripts.
package strategyscripttest

import (
	"context"
	"testing"

	"github.com/stretchr/testify/mock"

	"github.com/CodeMachine0121/go-trading/internal/strategyscript"
)

// SomeoneElsesID is published by another person; every other identifier is the viewer's own.
const SomeoneElsesID = uint(100)

// ViewersMarketplaceCopyID is the viewer's own, adopted from the marketplace, so its algorithm is its author's.
const ViewersMarketplaceCopyID = uint(101)

// OwnedByViewerExceptSomeoneElses resolves every identifier to the viewer's own script except the
// published one that belongs to someone else.
func OwnedByViewerExceptSomeoneElses(
	t *testing.T, viewerID uint,
) (*strategyscript.MockStrategyScriptRepository, *strategyscript.MockPublishedStrategyScriptRepository) {
	strategyScriptRepository := strategyscript.NewMockStrategyScriptRepository(t)
	strategyScriptRepository.EXPECT().FindByID(mock.Anything, mock.Anything).
		RunAndReturn(func(_ context.Context, id uint) (strategyscript.StrategyScript, error) {
			ownerID := viewerID
			if id == SomeoneElsesID {
				ownerID = viewerID + 1
			}

			return strategyscript.StrategyScript{
				ID: id, OwnerID: ownerID, Script: "the script",
				IsAdoptedFromMarketplace: id == ViewersMarketplaceCopyID,
			}, nil
		}).Maybe()

	publishedStrategyScriptRepository := strategyscript.NewMockPublishedStrategyScriptRepository(t)
	publishedStrategyScriptRepository.EXPECT().FindByStrategyScript(mock.Anything, mock.Anything).
		RunAndReturn(func(_ context.Context, id uint) (strategyscript.PublishedStrategyScript, error) {
			if id == SomeoneElsesID {
				return strategyscript.PublishedStrategyScript{StrategyScriptID: id}, nil
			}

			return strategyscript.PublishedStrategyScript{}, strategyscript.ErrStrategyScriptNotPublished
		}).Maybe()

	return strategyScriptRepository, publishedStrategyScriptRepository
}
