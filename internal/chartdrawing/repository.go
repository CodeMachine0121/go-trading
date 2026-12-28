package chartdrawing

import (
	"context"
)

// IChartDrawingBoardRepository keeps one row per owner, market and symbol; every write is conditional on the revision it was based on.
type IChartDrawingBoardRepository interface {
	// FindByOwnerAndSymbol reports found=false for a board never drawn on.
	FindByOwnerAndSymbol(executionContext context.Context, ownerID uint, market string, symbol string) (ChartDrawingBoard, bool, error)
	// Save writes only if the stored revision is still expectedRevision (zero: no row yet), otherwise it reports a revision conflict and writes nothing.
	Save(executionContext context.Context, board ChartDrawingBoard, expectedRevision int64) (ChartDrawingBoard, error)
}
