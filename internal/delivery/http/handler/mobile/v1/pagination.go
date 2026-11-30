package v1

import (
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"
	base "github.com/pipigendut/dating-backend/internal/delivery/http/dto"
)

// page reads ?limit= and ?offset=: limit 1..max (def when absent), offset
// from 0 (0 when absent). Anything else answers 400 and reports false.
func page(c *gin.Context, def, max int) (limit, offset int, ok bool) {
	limit, offset = def, 0
	if v := c.Query("limit"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > max {
			base.Error(c, http.StatusBadRequest, "limit must be a number from 1 to "+strconv.Itoa(max), nil)
			return 0, 0, false
		}
		limit = n
	}
	if v := c.Query("offset"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 0 {
			base.Error(c, http.StatusBadRequest, "offset must be a number from 0", nil)
			return 0, 0, false
		}
		offset = n
	}
	return limit, offset, true
}
