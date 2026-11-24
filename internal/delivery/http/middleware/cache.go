package middleware

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/redis/go-redis/v9"
)

type CacheMiddleware struct {
	redis *redis.Client
}

func NewCacheMiddleware(r *redis.Client) *CacheMiddleware {
	return &CacheMiddleware{redis: r}
}

// Cache caches successful JSON responses in Redis. On authenticated routes it
// must be registered after the auth middleware so entries are kept per user.
func (m *CacheMiddleware) Cache(ttl time.Duration) gin.HandlerFunc {
	return func(c *gin.Context) {
		key := cacheKey(c)

		// Try to get from cache
		val, err := m.redis.Get(context.Background(), key).Result()
		if err == nil {
			var cachedResponse interface{}
			// A corrupt cache entry is treated as a miss.
			if err := json.Unmarshal([]byte(val), &cachedResponse); err == nil {
				c.JSON(http.StatusOK, cachedResponse)
				c.Abort()
				return
			}
		}

		// Custom writer to capture response
		w := &responseWriter{body: "", ResponseWriter: c.Writer}
		c.Writer = w

		c.Next()

		// Cache if successful
		if c.Writer.Status() == http.StatusOK {
			m.redis.Set(context.Background(), key, w.body, ttl)
		}
	}
}

// cacheKey scopes an entry to the authenticated user (set by AuthMiddleware) so
// one user's response is never served to another.
func cacheKey(c *gin.Context) string {
	scope := "anon"
	if userID, ok := c.Get("userID"); ok {
		scope = fmt.Sprint(userID)
	}
	return fmt.Sprintf("cache:%s:%s:%s", scope, c.Request.Method, c.Request.URL.String())
}

type responseWriter struct {
	gin.ResponseWriter
	body string
}

func (w *responseWriter) Write(b []byte) (int, error) {
	w.body += string(b)
	return w.ResponseWriter.Write(b)
}
