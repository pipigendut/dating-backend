package middleware

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

func keyFor(userID *uuid.UUID) string {
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest(http.MethodGet, "/api/v1/profile?x=1", nil)
	if userID != nil {
		c.Set("userID", *userID)
	}
	return cacheKey(c)
}

func TestCacheKeyIsScopedPerUser(t *testing.T) {
	gin.SetMode(gin.TestMode)
	alice, bob := uuid.New(), uuid.New()

	if keyFor(&alice) == keyFor(&bob) {
		t.Fatal("two users share a cache key for the same URL")
	}
	if keyFor(&alice) == keyFor(nil) {
		t.Fatal("an authenticated user shares a cache key with anonymous requests")
	}
	first, second := keyFor(&alice), keyFor(&alice)
	if first != second {
		t.Fatal("cache key is not stable for the same user and URL")
	}
}
