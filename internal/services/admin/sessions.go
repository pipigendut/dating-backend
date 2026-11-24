package adminsvc

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
)

// Session is one signed-in browser of an admin.
type Session struct {
	ID           uuid.UUID // stable for the life of the sign-in
	SignedInAt   time.Time
	LastActiveAt time.Time // the last token refresh
	ExpiresAt    time.Time
	IP           string
	UserAgent    string
	Current      bool // the session making the request
}

// ListSessions returns the open sessions of an admin. Listing your own
// sessions needs no permission; anyone else's is gated by the route.
func (s *AccountService) ListSessions(ctx context.Context, actor Actor, adminID uuid.UUID) ([]Session, error) {
	if _, err := s.GetAdmin(ctx, adminID); err != nil {
		return nil, err
	}
	rows, err := s.admins.ListActiveSessions(ctx, adminID, time.Now())
	if err != nil {
		return nil, err
	}
	var current uuid.UUID
	if actor.Principal != nil && actor.Principal.Admin.ID == adminID {
		current = actor.Principal.SessionID
	}
	out := make([]Session, 0, len(rows))
	for _, r := range rows {
		out = append(out, Session{
			ID:           r.FamilyID,
			SignedInAt:   r.SignedInAt,
			LastActiveAt: r.CreatedAt,
			ExpiresAt:    r.ExpiresAt,
			IP:           r.IP,
			UserAgent:    r.UserAgent,
			Current:      current != uuid.Nil && r.FamilyID == current,
		})
	}
	return out, nil
}

// RevokeSession signs one session out. Its refresh token and its access tokens
// stop working on the next request.
func (s *AccountService) RevokeSession(ctx context.Context, actor Actor, adminID, sessionID uuid.UUID) error {
	if err := s.canManageSessions(ctx, actor, adminID); err != nil {
		return err
	}
	ended, err := s.admins.EndSession(ctx, adminID, sessionID, time.Now())
	if err != nil {
		return err
	}
	if !ended {
		return fmt.Errorf("%w: session", ErrNotFound)
	}
	s.auditor.Record(ctx, actor, ActionSessionRevoke, "admin", adminID.String(), map[string]any{"session_id": sessionID})
	return nil
}

// RevokeOtherSessions signs an admin out everywhere. When admins do this to
// themselves the session making the request stays open.
func (s *AccountService) RevokeOtherSessions(ctx context.Context, actor Actor, adminID uuid.UUID) (int64, error) {
	if err := s.canManageSessions(ctx, actor, adminID); err != nil {
		return 0, err
	}
	keep := uuid.Nil
	if actor.Principal.Admin.ID == adminID {
		keep = actor.Principal.SessionID
	}
	n, err := s.admins.EndAllSessions(ctx, adminID, keep, time.Now())
	if err != nil {
		return 0, err
	}
	if n > 0 {
		s.auditor.Record(ctx, actor, ActionSessionRevokeAll, "admin", adminID.String(), map[string]any{"sessions": n})
	}
	return n, nil
}

// canManageSessions applies the same rule as other account changes: only a
// super admin may act on a super admin. Your own sessions are always yours.
func (s *AccountService) canManageSessions(ctx context.Context, actor Actor, adminID uuid.UUID) error {
	if actor.Principal == nil {
		return ErrUnauthenticated
	}
	if actor.Principal.Admin.ID == adminID {
		return nil
	}
	target, err := s.GetAdmin(ctx, adminID)
	if err != nil {
		return err
	}
	if target.Role != nil && target.Role.IsSuper && !actor.isSuper() {
		return fmt.Errorf("%w: only a super admin can sign out a super admin", ErrForbidden)
	}
	return nil
}
