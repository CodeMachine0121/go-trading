package livefollow

import (
	"context"
)

type KCandleContractFollowApplication struct {
	kCandleContractFollowService *KCandleContractFollowService
}

func NewKCandleContractFollowApplication(
	kCandleContractFollowService *KCandleContractFollowService,
) *KCandleContractFollowApplication {
	return &KCandleContractFollowApplication{kCandleContractFollowService: kCandleContractFollowService}
}

// WatchKCandleContracts streams one contract's updates until ctx is cancelled.
func (kCandleContractFollowApplication *KCandleContractFollowApplication) WatchKCandleContracts(
	executionContext context.Context, symbol string,
) (<-chan KCandleFollowUpdateDto, error) {
	return kCandleContractFollowApplication.kCandleContractFollowService.WatchKCandleContracts(
		executionContext, symbol)
}

func (kCandleContractFollowApplication *KCandleContractFollowApplication) Stop() {
	kCandleContractFollowApplication.kCandleContractFollowService.Stop()
}
