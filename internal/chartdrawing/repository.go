package chartdrawing

import (
	"context"
)

//go:generate go tool mockgen -source=repository.go -destination=repository_mock.go -package=chartdrawing -self_package=github.com/CodeMachine0121/go-trading/internal/chartdrawing -mock_names=IChartDrawingBoardRepository=MockChartDrawingBoardRepository

// IChartDrawingBoardRepository keeps one row per owner, market and symbol; every write is conditional on the revision it was based on.
type IChartDrawingBoardRepository interface {
	// FindOne reports found=false for a board never drawn on.
	FindOne(executionContext context.Context, ownerID uint, market string, symbol string) (ChartDrawingBoard, bool, error)
	// Save writes only if the stored revision is still expectedRevision (zero: no row yet), otherwise it reports a revision conflict and writes nothing.
	Save(executionContext context.Context, board ChartDrawingBoard, expectedRevision int64) (ChartDrawingBoard, error)
}
