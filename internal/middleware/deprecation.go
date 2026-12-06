package middleware

import (
	"fmt"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
)

// Deprecated marks a route that is on its way out: Deprecation (RFC 9745)
// carries the date it was deprecated, Sunset (RFC 8594) the date it may be
// removed, and Link names the replacement when there is one. The route keeps
// answering as before.
func Deprecated(since, sunset time.Time, successor string) gin.HandlerFunc {
	deprecation := fmt.Sprintf("@%d", since.Unix())
	sunsetValue := sunset.UTC().Format(http.TimeFormat)
	return func(c *gin.Context) {
		c.Header("Deprecation", deprecation)
		c.Header("Sunset", sunsetValue)
		if successor != "" {
			c.Header("Link", fmt.Sprintf("<%s>; rel=\"successor-version\"", successor))
		}
		c.Next()
	}
}
