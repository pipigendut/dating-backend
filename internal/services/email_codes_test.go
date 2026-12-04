package services

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/pipigendut/dating-backend/internal/entities"
	"github.com/pipigendut/dating-backend/internal/repository"
	"gorm.io/gorm"
)

type memEmailCodeRepo struct {
	rows []*entities.EmailCode
}

func (r *memEmailCodeRepo) Create(_ context.Context, code *entities.EmailCode, pruneBefore time.Time) error {
	kept := r.rows[:0]
	for _, row := range r.rows {
		if row.Email == code.Email && row.Purpose == code.Purpose && row.CreatedAt.Before(pruneBefore) {
			continue
		}
		kept = append(kept, row)
	}
	r.rows = append(kept, code)
	return nil
}

func (r *memEmailCodeRepo) Latest(_ context.Context, email string, purpose entities.EmailCodePurpose) (*entities.EmailCode, error) {
	var latest *entities.EmailCode
	for _, row := range r.rows {
		if row.Email == email && row.Purpose == purpose {
			if latest == nil || row.CreatedAt.After(latest.CreatedAt) {
				latest = row
			}
		}
	}
	return latest, nil
}

func (r *memEmailCodeRepo) CountSince(_ context.Context, email string, purpose entities.EmailCodePurpose, since time.Time) (int64, error) {
	var n int64
	for _, row := range r.rows {
		if row.Email == email && row.Purpose == purpose && !row.CreatedAt.Before(since) {
			n++
		}
	}
	return n, nil
}

func (r *memEmailCodeRepo) CountAttempt(_ context.Context, id uuid.UUID, max int) (bool, error) {
	for _, row := range r.rows {
		if row.ID == id && row.Attempts < max {
			row.Attempts++
			return true, nil
		}
	}
	return false, nil
}

func (r *memEmailCodeRepo) Consume(_ context.Context, id uuid.UUID) (bool, error) {
	for _, row := range r.rows {
		if row.ID == id && row.ConsumedAt == nil {
			now := time.Now()
			row.ConsumedAt = &now
			return true, nil
		}
	}
	return false, nil
}

type stubUserEmailRepo struct {
	repository.UserRepository
	users     map[string]*entities.User
	providers map[uuid.UUID][]entities.AuthProvider
}

func (r *stubUserEmailRepo) GetByEmail(email string) (*entities.User, error) {
	u, ok := r.users[email]
	if !ok {
		return nil, gorm.ErrRecordNotFound
	}
	return u, nil
}

func (r *stubUserEmailRepo) ListProviders(userID uuid.UUID) ([]entities.AuthProvider, error) {
	return r.providers[userID], nil
}

type countingMailer struct {
	sent int
}

func (m *countingMailer) Send(_ context.Context, _, _, _, _ string, _ any) error {
	m.sent++
	return nil
}

func TestRequestEmailCodeDailyLimitSeparateByPurpose(t *testing.T) {
	ctx := context.Background()
	email := "user@example.com"
	pwHash := "hashed"

	users := &stubUserEmailRepo{users: map[string]*entities.User{}}
	repo := &memEmailCodeRepo{}
	mailer := &countingMailer{}
	cfg := newTestConfig(map[string]string{
		ConfigMaxEmailSignUpCodesPerDay: "2",
		ConfigMaxEmailResetCodesPerDay:  "1",
	})
	svc := NewAuthService(users, nil, nil, nil, nil).WithEmailCodes(repo, mailer, cfg)

	rewind := func(d time.Duration) {
		for _, row := range repo.rows {
			row.CreatedAt = row.CreatedAt.Add(-d)
		}
	}

	// Sign-up: 2 allowed, 3rd refused without sending email.
	if _, err := svc.RequestEmailCode(ctx, email, entities.EmailCodeSignUp); err != nil {
		t.Fatalf("sign_up #1: %v", err)
	}
	rewind(2 * time.Minute)
	if _, err := svc.RequestEmailCode(ctx, email, entities.EmailCodeSignUp); err != nil {
		t.Fatalf("sign_up #2: %v", err)
	}
	rewind(2 * time.Minute)
	if _, err := svc.RequestEmailCode(ctx, email, entities.EmailCodeSignUp); !errors.Is(err, ErrEmailCodeDailyLimit) {
		t.Fatalf("sign_up #3: err = %v, want ErrEmailCodeDailyLimit", err)
	}
	if mailer.sent != 2 {
		t.Fatalf("mailer.sent = %d, want 2", mailer.sent)
	}

	// Password reset has its own counter even for the same email.
	u := &entities.User{Email: &email, PasswordHash: &pwHash, Status: entities.UserStatusActive}
	u.ID = uuid.New()
	users.users[email] = u
	if _, err := svc.RequestEmailCode(ctx, email, entities.EmailCodePasswordReset); err != nil {
		t.Fatalf("password_reset #1: %v", err)
	}
	if mailer.sent != 3 {
		t.Fatalf("mailer.sent = %d, want 3", mailer.sent)
	}
	rewind(2 * time.Minute)
	if _, err := svc.RequestEmailCode(ctx, email, entities.EmailCodePasswordReset); !errors.Is(err, ErrEmailCodeDailyLimit) {
		t.Fatalf("password_reset #2: err = %v, want ErrEmailCodeDailyLimit", err)
	}
	if mailer.sent != 3 {
		t.Fatalf("mailer.sent = %d, want 3 (should not send over limit)", mailer.sent)
	}

	// After 24h, old rows are outside the window and pruned on the next create.
	rewind(25 * time.Hour)
	if _, err := svc.RequestEmailCode(ctx, email, entities.EmailCodePasswordReset); err != nil {
		t.Fatalf("password_reset after 24h: %v", err)
	}
	if mailer.sent != 4 {
		t.Fatalf("mailer.sent = %d, want 4", mailer.sent)
	}
	var resetRows int
	for _, row := range repo.rows {
		if row.Purpose == entities.EmailCodePasswordReset {
			resetRows++
		}
	}
	if resetRows != 1 {
		t.Fatalf("stale password_reset rows were not pruned: got %d, want 1", resetRows)
	}
}

func TestPasswordResetRefusedForProviderOnlyAccount(t *testing.T) {
	ctx := context.Background()
	email := "google-user@example.com"
	u := &entities.User{Email: &email, PasswordHash: nil, Status: entities.UserStatusActive}
	u.ID = uuid.New()

	users := &stubUserEmailRepo{
		users: map[string]*entities.User{email: u},
		providers: map[uuid.UUID][]entities.AuthProvider{
			u.ID: {{UserID: u.ID, Provider: "google"}},
		},
	}
	repo := &memEmailCodeRepo{}
	mailer := &countingMailer{}
	svc := NewAuthService(users, nil, nil, nil, nil).WithEmailCodes(repo, mailer, newTestConfig(nil))

	_, err := svc.RequestEmailCode(ctx, email, entities.EmailCodePasswordReset)
	var me *SignInMethodsError
	if !errors.As(err, &me) || !errors.Is(err, ErrPasswordNotSet) {
		t.Fatalf("err = %v, want SignInMethodsError(ErrPasswordNotSet)", err)
	}
	if len(me.Methods) != 1 || me.Methods[0] != "google" {
		t.Fatalf("methods = %v, want [google]", me.Methods)
	}
	if mailer.sent != 0 {
		t.Fatalf("mailer.sent = %d, want 0", mailer.sent)
	}
}
