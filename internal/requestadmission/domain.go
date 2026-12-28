package requestadmission

import (
	"errors"
	"fmt"
	"math"
	"net/netip"
	"strconv"
	"time"
)

var ErrRequestRateExceeded = errors.New("請求太頻繁")

var ErrLiveStreamCapacityReached = errors.New("同時開著的即時跟盤已達上限，請先關掉一些再開")

// RequestRateExceededError carries how long until the next request would be admitted.
type RequestRateExceededError struct {
	RetryAfter time.Duration
}

// RetryAfterSeconds rounds up so a caller that waits exactly this long is admitted.
func (r RequestRateExceededError) RetryAfterSeconds() int {
	return max(1, int(math.Ceil(r.RetryAfter.Seconds())))
}

func (r RequestRateExceededError) Error() string {
	return fmt.Sprintf("%s，請 %d 秒後再試",
		ErrRequestRateExceeded.Error(), r.RetryAfterSeconds())
}

func (r RequestRateExceededError) Is(target error) bool {
	return target == ErrRequestRateExceeded
}

// ipv6NeighbourhoodBits is the block one household is usually given; counting finer would hand out a fresh allowance per address.
const ipv6NeighbourhoodBits = 64

// RequesterDomain decides whom a request counts against: the identified user, otherwise the source address.
type RequesterDomain struct {
	userID     uint
	addressKey string
}

// NewRequesterDomain takes zero as "not identified"; an unreadable address is still counted, just verbatim.
func NewRequesterDomain(userID uint, clientAddress string) RequesterDomain {
	address, parseError := netip.ParseAddr(clientAddress)
	if parseError != nil {
		return RequesterDomain{userID: userID, addressKey: "address:" + clientAddress}
	}

	address = address.Unmap().WithZone("")
	if address.Is6() {
		neighbourhood, _ := address.Prefix(ipv6NeighbourhoodBits)

		return RequesterDomain{userID: userID, addressKey: "address:" + neighbourhood.String()}
	}

	return RequesterDomain{userID: userID, addressKey: "address:" + address.String()}
}

func (r RequesterDomain) Key() string {
	if r.userID > 0 {
		return strconv.FormatUint(uint64(r.userID), 10)
	}

	return r.addressKey
}
