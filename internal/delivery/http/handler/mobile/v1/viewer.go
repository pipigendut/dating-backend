package v1

import (
	"log"
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	base "github.com/pipigendut/dating-backend/internal/delivery/http/dto"
	"github.com/pipigendut/dating-backend/internal/delivery/http/mapper"
	"github.com/pipigendut/dating-backend/internal/entities"
)

// userGetter loads a user's row; the signed-in user's saved location is where
// distances to other users are measured from.
type userGetter interface {
	GetByID(id uuid.UUID) (*entities.User, error)
}

// viewerOf is the signed-in user as the viewer of other users. On failure it
// has answered 500 and returns false.
func viewerOf(c *gin.Context, users userGetter) (mapper.Viewer, bool) {
	userID := c.MustGet("userID").(uuid.UUID)
	u, err := users.GetByID(userID)
	if err != nil {
		log.Printf("[Handler] loading viewer %s: %v", userID, err)
		base.Error(c, http.StatusInternalServerError, "Internal server error", nil)
		return mapper.Viewer{}, false
	}
	return mapper.ViewerOf(u), true
}
