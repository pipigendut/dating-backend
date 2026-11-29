package impl

import (
	"context"
	"time"

	"github.com/pipigendut/dating-backend/internal/providers/identity"
	"github.com/redis/go-redis/v9"
)

const keySignInNonce = "signin_nonce:"

// nonceRepository keeps sign-in nonces in Redis, each under its own key that
// expires with it.
type nonceRepository struct {
	client *redis.Client
}

func NewNonceRepository(client *redis.Client) identity.NonceStore {
	return &nonceRepository{client: client}
}

func (r *nonceRepository) Save(ctx context.Context, nonce string, ttl time.Duration) error {
	return r.client.Set(ctx, keySignInNonce+nonce, 1, ttl).Err()
}

// Consume deletes the key: DEL is atomic and counts only a key that was there.
func (r *nonceRepository) Consume(ctx context.Context, nonce string) (bool, error) {
	n, err := r.client.Del(ctx, keySignInNonce+nonce).Result()
	return n == 1, err
}
