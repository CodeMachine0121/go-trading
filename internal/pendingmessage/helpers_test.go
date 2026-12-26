package pendingmessage_test

import "context"

// insideTransaction marks the context the mocked transaction hands its work, so a write made outside the transaction shows.
type insideTransaction struct{}

func isInsideTransaction(executionContext context.Context) bool {
	marked, isMarked := executionContext.Value(insideTransaction{}).(bool)

	return isMarked && marked
}
