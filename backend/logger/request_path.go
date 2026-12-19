package logger

import (
	"strings"

	"github.com/gin-gonic/gin"
)

// IcsFeedRoute is the route of the public calendar feed. The token in its path is
// the feed's only credential.
const IcsFeedRoute = "/ics/:file"

// RequestPath is the path of the request as logs may show it: the route instead of
// the path where the path holds a secret. It goes by the path, not by the matched
// route, so that a request no route answers (a HEAD, say) is covered too.
func RequestPath(c *gin.Context) string {
	if strings.HasPrefix(c.Request.URL.Path, strings.TrimSuffix(IcsFeedRoute, ":file")) {
		return IcsFeedRoute
	}
	return c.Request.URL.Path
}
