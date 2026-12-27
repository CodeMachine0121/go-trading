package assistant

import (
	"errors"
	"math"
	"net/http"
	"slices"
	"strconv"

	"github.com/gin-gonic/gin"
)

// refusalStatus is the status that tells a caller what to do about any of the refusals.
type refusalStatus struct {
	status   int
	refusals []error
}

// refusalStatuses are looked through in order; what none of them names is a failure behind this program.
type refusalStatuses []refusalStatus

func (statuses refusalStatuses) respond(ginContext *gin.Context, err error) {
	for _, candidate := range statuses {
		if slices.ContainsFunc(candidate.refusals, func(refusal error) bool { return errors.Is(err, refusal) }) {
			ginContext.JSON(candidate.status, gin.H{"message": err.Error()})
			return
		}
	}

	ginContext.JSON(http.StatusBadGateway, gin.H{"message": err.Error()})
}

// pathIDOf reads the identifier in the path; false means it is unreadable or zero, which names nothing.
func pathIDOf(ginContext *gin.Context) (uint, bool) {
	id, parseError := strconv.ParseUint(ginContext.Param("id"), 10, strconv.IntSize)

	return uint(id), parseError == nil && id != 0 && id <= math.MaxInt64
}
