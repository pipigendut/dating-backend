package repository

import "fmt"

// RunningSubscription is the SQL condition "the user has a subscription
// running now", for a query where userID is the user's id column (e.g.
// "u.id"). Premium is never stored on the user: it is this, so it ends by
// itself when the subscription does.
func RunningSubscription(userID string) string {
	return fmt.Sprintf(`EXISTS (SELECT 1 FROM user_subscriptions rs
		WHERE rs.user_id = %s AND rs.is_active AND rs.deleted_at IS NULL AND rs.expired_at > NOW())`, userID)
}

// RunningSubscriptionPreload is the same condition for preloading a user's
// subscriptions: only the running one.
const RunningSubscriptionPreload = "is_active AND deleted_at IS NULL AND expired_at > NOW()"
