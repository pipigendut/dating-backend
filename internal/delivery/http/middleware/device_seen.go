package middleware

import (
	"context"
	"errors"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/pipigendut/dating-backend/internal/delivery/http/clientinfo"
	"github.com/pipigendut/dating-backend/internal/logging"
	"github.com/pipigendut/dating-backend/internal/repository"
	"github.com/redis/go-redis/v9"
)

var devicesLogger = logging.Component("auth")

// deviceSeenEvery is how often a device's activity is written: last seen is
// shown in minutes, so writing it on every request would only load the DB.
const deviceSeenEvery = 5 * time.Minute

// SeenGate decides whether a device's activity is due to be written again.
type SeenGate interface {
	Due(ctx context.Context, key string, every time.Duration) bool
}

// RedisSeenGate lets one write through per key and period, across instances.
type RedisSeenGate struct{ Client *redis.Client }

func (g RedisSeenGate) Due(ctx context.Context, key string, every time.Duration) bool {
	err := g.Client.SetArgs(ctx, "device:seen:"+key, 1, redis.SetArgs{Mode: "NX", TTL: every}).Err()
	// Set: due. Nil: already written this period. Without Redis, write rather
	// than lose activity.
	return !errors.Is(err, redis.Nil)
}

// DeviceSeen records, for a signed-in request, that its device was active:
// when, from where, on which app version. It runs after authentication (it
// needs the user) and never fails the request.
func DeviceSeen(devices repository.DeviceRepository, gate SeenGate) gin.HandlerFunc {
	return func(c *gin.Context) {
		userID, ok := c.Get("userID")
		if !ok {
			return
		}
		client := clientinfo.From(c)
		if client.DeviceID == "" {
			return
		}
		uid := userID.(uuid.UUID)

		ctx, cancel := context.WithTimeout(c.Request.Context(), time.Second)
		defer cancel()
		if !gate.Due(ctx, uid.String()+":"+client.DeviceID, deviceSeenEvery) {
			return
		}
		err := devices.Seen(ctx, uid, client.DeviceID, repository.DeviceSeen{
			At: time.Now(), IP: client.IP, Platform: client.Platform, AppVersion: client.AppVersion, UserAgent: client.UserAgent,
		})
		if err != nil {
			devicesLogger.ErrorContext(ctx, "device seen not recorded", "device_id", client.DeviceID, "error", err)
		}
	}
}
