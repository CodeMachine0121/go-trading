package livefollow

import (
	"encoding/json"

	"github.com/gin-gonic/gin"
)

var (
	sseDataPrefix = []byte("data: ")
	sseEventEnd   = []byte("\n\n")
	// ssePingFrame is an SSE comment, which EventSource and every data-line reader skip.
	ssePingFrame = []byte(": ping\n\n")
)

// kCandleFollowEventStream writes one viewer's updates as server-sent events, each flushed at once. It is written by
// hand because gin's streaming helper relies on the deprecated CloseNotify. An error means the viewer is gone.
type kCandleFollowEventStream struct {
	writer gin.ResponseWriter
}

// newKCandleFollowEventStream settles the headers, which go out with the first write.
func newKCandleFollowEventStream(writer gin.ResponseWriter) kCandleFollowEventStream {
	writer.Header().Set("Content-Type", "text/event-stream")
	writer.Header().Set("Cache-Control", "no-cache")
	writer.Header().Set("Connection", "keep-alive")
	// Stops buffering proxies from holding updates until the connection ends.
	writer.Header().Set("X-Accel-Buffering", "no")

	return kCandleFollowEventStream{writer: writer}
}

// ping writes a comment, so a proxy that times idle connections keeps this one.
func (eventStream kCandleFollowEventStream) ping() error {
	return eventStream.write(ssePingFrame)
}

// send writes one update as one event.
func (eventStream kCandleFollowEventStream) send(update KCandleFollowUpdateDto) error {
	// The publisher encoded the update once for every viewer; only updates built elsewhere still need encoding here.
	body := update.EncodedJson
	if len(body) == 0 {
		encoded, encodeError := json.Marshal(update)
		if encodeError != nil {
			return encodeError
		}
		body = encoded
	}

	return eventStream.write(sseDataPrefix, body, sseEventEnd)
}

func (eventStream kCandleFollowEventStream) write(pieces ...[]byte) error {
	for _, piece := range pieces {
		if _, writeError := eventStream.writer.Write(piece); writeError != nil {
			return writeError
		}
	}
	eventStream.writer.Flush()

	return nil
}
