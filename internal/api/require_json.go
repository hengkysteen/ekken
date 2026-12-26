package api

import (
	"mime"
	"net/http"

	"github.com/gin-gonic/gin"
)

// RequireJSON applies only to routes that decode a JSON request body.
func RequireJSON(c *gin.Context) {
	mediaType, _, err := mime.ParseMediaType(c.GetHeader("Content-Type"))
	if err != nil || mediaType != "application/json" {
		c.AbortWithStatusJSON(http.StatusUnsupportedMediaType, Response{OK: false, Error: "Content-Type must be application/json"})
	}
}
