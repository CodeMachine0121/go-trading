package requestadmission

import (
	"net/http"

	"github.com/gin-gonic/gin"
)

// LiveStreamLimitMiddleware holds a live stream place for as long as the stream's handler runs.
type LiveStreamLimitMiddleware struct {
	requestAdmissionUseCase *RequestAdmissionUseCase
}

func NewLiveStreamLimitMiddleware(
	requestAdmissionUseCase *RequestAdmissionUseCase,
) *LiveStreamLimitMiddleware {
	return &LiveStreamLimitMiddleware{requestAdmissionUseCase: requestAdmissionUseCase}
}

func (liveStreamLimitMiddleware *LiveStreamLimitMiddleware) Handle(ginContext *gin.Context) {
	liveStreamSlot, openError := liveStreamLimitMiddleware.requestAdmissionUseCase.OpenLiveStream(
		requesterOf(ginContext))
	if openError != nil {
		ginContext.AbortWithStatusJSON(http.StatusTooManyRequests, gin.H{"message": openError.Error()})
		return
	}
	defer liveStreamLimitMiddleware.requestAdmissionUseCase.CloseLiveStream(liveStreamSlot)

	ginContext.Next()
}
