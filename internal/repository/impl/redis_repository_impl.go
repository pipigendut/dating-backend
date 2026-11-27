package impl

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/google/uuid"
	"github.com/pipigendut/dating-backend/internal/repository"
	"github.com/redis/go-redis/v9"
)

const (
	KeyUserBoost   = "user_boost:%s"
	KeyUserOnline  = "user:online:%s"
	KeyTyping      = "typing:%s:%s"
	KeyUnreadCount = "unread:%s:%s"
)

type redisRepository struct {
	client *redis.Client
}

func NewRedisRepository(client *redis.Client) repository.RedisRepository {
	return &redisRepository{client: client}
}

// Presence: a sorted set per user, connection id → expiry (unix ms).

func (r *redisRepository) PresenceConnect(ctx context.Context, userID uuid.UUID, connID string, ttl time.Duration) (bool, error) {
	key := fmt.Sprintf(KeyUserOnline, userID.String())
	now := time.Now()
	pipe := r.client.TxPipeline()
	pipe.ZRemRangeByScore(ctx, key, "-inf", strconv.FormatInt(now.UnixMilli(), 10))
	live := pipe.ZCard(ctx, key)
	pipe.ZAdd(ctx, key, redis.Z{Score: float64(now.Add(ttl).UnixMilli()), Member: connID})
	pipe.Expire(ctx, key, ttl)
	if _, err := pipe.Exec(ctx); err != nil {
		return false, err
	}
	return live.Val() == 0, nil
}

func (r *redisRepository) PresenceRefresh(ctx context.Context, userID uuid.UUID, connID string, ttl time.Duration) error {
	key := fmt.Sprintf(KeyUserOnline, userID.String())
	pipe := r.client.TxPipeline()
	pipe.ZAdd(ctx, key, redis.Z{Score: float64(time.Now().Add(ttl).UnixMilli()), Member: connID})
	pipe.Expire(ctx, key, ttl)
	_, err := pipe.Exec(ctx)
	return err
}

func (r *redisRepository) PresenceDisconnect(ctx context.Context, userID uuid.UUID, connID string) (bool, error) {
	key := fmt.Sprintf(KeyUserOnline, userID.String())
	pipe := r.client.TxPipeline()
	pipe.ZRem(ctx, key, connID)
	pipe.ZRemRangeByScore(ctx, key, "-inf", strconv.FormatInt(time.Now().UnixMilli(), 10))
	live := pipe.ZCard(ctx, key)
	if _, err := pipe.Exec(ctx); err != nil {
		return false, err
	}
	return live.Val() == 0, nil
}

func (r *redisRepository) OnlineUsers(ctx context.Context, userIDs []uuid.UUID) (map[uuid.UUID]bool, error) {
	out := make(map[uuid.UUID]bool, len(userIDs))
	if len(userIDs) == 0 {
		return out, nil
	}
	now := strconv.FormatInt(time.Now().UnixMilli(), 10)
	pipe := r.client.Pipeline()
	counts := make([]*redis.IntCmd, len(userIDs))
	for i, id := range userIDs {
		counts[i] = pipe.ZCount(ctx, fmt.Sprintf(KeyUserOnline, id.String()), "("+now, "+inf")
	}
	if _, err := pipe.Exec(ctx); err != nil && !errors.Is(err, redis.Nil) {
		return nil, err
	}
	for i, id := range userIDs {
		out[id] = counts[i].Val() > 0
	}
	return out, nil
}

// Typing Indicator
func (r *redisRepository) SetTyping(ctx context.Context, conversationID, userID uuid.UUID, isTyping bool) error {
	key := fmt.Sprintf(KeyTyping, conversationID.String(), userID.String())
	if isTyping {
		return r.client.Set(ctx, key, "1", 10*time.Second).Err()
	}
	return r.client.Del(ctx, key).Err()
}

func (r *redisRepository) IsTyping(ctx context.Context, conversationID, userID uuid.UUID) (bool, error) {
	key := fmt.Sprintf(KeyTyping, conversationID.String(), userID.String())
	exists, err := r.client.Exists(ctx, key).Result()
	return exists > 0, err
}

// Unread Count
func (r *redisRepository) IncrementUnreadCount(ctx context.Context, userID, conversationID uuid.UUID) (int, error) {
	key := fmt.Sprintf(KeyUnreadCount, userID.String(), conversationID.String())
	val, err := r.client.Incr(ctx, key).Result()
	return int(val), err
}

func (r *redisRepository) ResetUnreadCount(ctx context.Context, userID, conversationID uuid.UUID) error {
	key := fmt.Sprintf(KeyUnreadCount, userID.String(), conversationID.String())
	return r.client.Del(ctx, key).Err()
}

func (r *redisRepository) GetUnreadCount(ctx context.Context, userID, conversationID uuid.UUID) (int, error) {
	key := fmt.Sprintf(KeyUnreadCount, userID.String(), conversationID.String())
	val, err := r.client.Get(ctx, key).Result()
	if err == redis.Nil {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	return strconv.Atoi(val)
}

// Pub/Sub
func (r *redisRepository) PublishEvent(ctx context.Context, channel string, payload interface{}) error {
	data, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	return r.client.Publish(ctx, channel, data).Err()
}

// Boost
func (r *redisRepository) SetUserBoost(ctx context.Context, userID uuid.UUID, expiresAt time.Time) error {
	key := fmt.Sprintf(KeyUserBoost, userID.String())
	duration := time.Until(expiresAt)
	if duration <= 0 {
		return nil
	}
	// Store RFC3339 string for easy parsing
	return r.client.Set(ctx, key, expiresAt.Format(time.RFC3339), duration).Err()
}

func (r *redisRepository) GetBoostExpiration(ctx context.Context, userID uuid.UUID) (*time.Time, error) {
	key := fmt.Sprintf(KeyUserBoost, userID.String())
	val, err := r.client.Get(ctx, key).Result()
	if err == redis.Nil {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}

	expiresAt, err := time.Parse(time.RFC3339, val)
	if err != nil {
		return nil, err
	}
	return &expiresAt, nil
}

func (r *redisRepository) DeleteUserBoost(ctx context.Context, userID uuid.UUID) error {
	key := fmt.Sprintf(KeyUserBoost, userID.String())
	return r.client.Del(ctx, key).Err()
}

// Generic Helpers (if needed by other layers)
func (r *redisRepository) Set(ctx context.Context, key string, value interface{}, expiration time.Duration) error {
	return r.client.Set(ctx, key, value, expiration).Err()
}

func (r *redisRepository) Get(ctx context.Context, key string) (string, error) {
	return r.client.Get(ctx, key).Result()
}

func (r *redisRepository) Del(ctx context.Context, key string) error {
	return r.client.Del(ctx, key).Err()
}

func (r *redisRepository) SetNX(ctx context.Context, key string, value interface{}, expiration time.Duration) (bool, error) {
	err := r.client.SetArgs(ctx, key, value, redis.SetArgs{Mode: "NX", TTL: expiration}).Err()
	if errors.Is(err, redis.Nil) {
		// Key already exists, so nothing was set.
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return true, nil
}
