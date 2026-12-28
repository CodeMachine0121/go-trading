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

func (l *LiveStreamLimitMiddleware) Handle(ginContext *gin.Context) {
	liveStreamSlot, err := l.requestAdmissionUseCase.OpenLiveStream(
		requesterOf(ginContext))
	if err != nil {
		ginContext.AbortWithStatusJSON(http.StatusTooManyRequests, gin.H{"message": err.Error()})
		return
	}
	defer l.requestAdmissionUseCase.CloseLiveStream(liveStreamSlot)

	ginContext.Next()
}
