package middleware

import (
	"net/http"
	"strings"
	"time"

	"meerkat/logger"

	"github.com/gin-gonic/gin"
)

// UploadTimeout is how long a file upload may take. The server's read and write
// timeouts (15 seconds by default) are right for JSON, but a photo of a few
// megabytes from a phone on a slow connection takes longer, and nothing in front
// of Meerkat buffers it any more.
const UploadTimeout = 5 * time.Minute

// UploadDeadlineMiddleware gives a request that uploads a file (a multipart form)
// UploadTimeout to arrive and be answered, when that is more than the server's own
// timeouts. Both deadlines move: the write deadline is set when the request starts,
// so an answer after a slow upload would otherwise fail. The body size limit still
// applies, and the next request on the connection gets the server's timeouts again.
//
// It runs before authentication, because the body is read before the handler: a
// client that is not signed in can hold a connection for UploadTimeout too. That is
// accepted: the time is bounded, and so is the size of the body.
func UploadDeadlineMiddleware(serverTimeout time.Duration) gin.HandlerFunc {
	return func(c *gin.Context) {
		if UploadTimeout > serverTimeout && isUpload(c.Request) {
			deadline := time.Now().Add(UploadTimeout) // the wall clock: this is a network deadline
			rc := http.NewResponseController(c.Writer)
			if err := rc.SetReadDeadline(deadline); err != nil {
				logger.FromContext(c).Warn().Err(err).Msg("Cannot extend the read timeout: a slow upload may be cut off")
			} else if err := rc.SetWriteDeadline(deadline.Add(serverTimeout)); err != nil { // time to answer an upload that used all of its own
				logger.FromContext(c).Warn().Err(err).Msg("Cannot extend the write timeout: a slow upload may be cut off")
			}
		}
		c.Next()
	}
}

func isUpload(r *http.Request) bool {
	switch r.Method {
	case http.MethodPost, http.MethodPut, http.MethodPatch:
		return strings.HasPrefix(strings.ToLower(r.Header.Get("Content-Type")), "multipart/form-data")
	}
	return false
}
