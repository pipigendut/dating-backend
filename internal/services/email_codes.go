package services

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/pipigendut/dating-backend/internal/entities"
	"github.com/pipigendut/dating-backend/internal/repository"
	"github.com/pipigendut/dating-backend/pkg/auth"
	"gorm.io/gorm"
)

// Codes emailed to prove an address. An email sign-up needs one (so nobody
// signs up with someone else's address), and so does setting a new password.

const (
	EmailCodeTTL = 10 * time.Minute
	// EmailCodeResendAfter is the wait between two codes to one address.
	EmailCodeResendAfter = time.Minute
	// EmailCodeMaxAttempts wrong guesses end a code.
	EmailCodeMaxAttempts = 5
)

var (
	// ErrEmailCodeInvalid: wrong, expired, used or never sent. One error for
	// all, so the answer says nothing about which.
	ErrEmailCodeInvalid = errors.New("this code is wrong or expired")
	// ErrEmailCodeAttempts: too many wrong guesses; ask for a new code.
	ErrEmailCodeAttempts = errors.New("too many wrong codes: ask for a new one")
	// ErrEmailNotVerified: an email sign-up without a valid email token.
	ErrEmailNotVerified   = errors.New("verify your email first")
	ErrUnknownCodePurpose = errors.New("unknown code purpose")
)

// EmailCodeCooldownError: a code was sent less than EmailCodeResendAfter ago.
type EmailCodeCooldownError struct{ RetryAfter time.Duration }

func (e *EmailCodeCooldownError) Error() string {
	return fmt.Sprintf("a code was just sent: wait %d seconds", int(e.RetryAfter.Seconds()+0.5))
}

// codeMailer sends the code emails (MailService).
type codeMailer interface {
	Send(ctx context.Context, to, toName, template, category string, data any) error
}

// WithEmailCodes lets the service email codes.
func (u *AuthService) WithEmailCodes(codes repository.EmailCodeRepository, mailer codeMailer) *AuthService {
	u.codes, u.mailer = codes, mailer
	return u
}

// EmailCodeSent says when the code expires and when another may be asked.
type EmailCodeSent struct {
	ExpiresAt time.Time
	ResendAt  time.Time
}

var codeTemplates = map[entities.EmailCodePurpose]string{
	entities.EmailCodeSignUp:        "sign_up_code",
	entities.EmailCodePasswordReset: "password_reset_code",
}

// RequestEmailCode emails a code for purpose. A sign-up code is refused for
// an address that has an account (with its sign-in methods, as everywhere).
// A reset code is only sent to an account with a password, but the answer is
// the same either way, so it does not tell who has an account.
func (u *AuthService) RequestEmailCode(ctx context.Context, email string, purpose entities.EmailCodePurpose) (*EmailCodeSent, error) {
	template, ok := codeTemplates[purpose]
	if !ok {
		return nil, ErrUnknownCodePurpose
	}
	email = normalizeEmail(email)
	now := time.Now()
	sent := &EmailCodeSent{ExpiresAt: now.Add(EmailCodeTTL), ResendAt: now.Add(EmailCodeResendAfter)}

	user, err := u.repo.GetByEmail(email)
	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, err
	}
	if err != nil {
		user = nil
	}
	switch purpose {
	case entities.EmailCodeSignUp:
		if user != nil {
			return nil, u.methodsError(ErrEmailRegistered, user)
		}
	case entities.EmailCodePasswordReset:
		if user == nil || user.PasswordHash == nil || user.Status == entities.UserStatusBanned {
			return sent, nil
		}
	}

	latest, err := u.codes.Latest(ctx, email, purpose)
	if err != nil {
		return nil, err
	}
	if latest != nil && now.Sub(latest.CreatedAt) < EmailCodeResendAfter {
		return nil, &EmailCodeCooldownError{RetryAfter: EmailCodeResendAfter - now.Sub(latest.CreatedAt)}
	}

	code, err := auth.NewEmailCode()
	if err != nil {
		return nil, err
	}
	record := &entities.EmailCode{
		ID:        uuid.New(),
		CreatedAt: now,
		Email:     email,
		Purpose:   purpose,
		CodeHash:  auth.HashEmailCode(email, string(purpose), code),
		ExpiresAt: sent.ExpiresAt,
	}
	if err := u.codes.Replace(ctx, record); err != nil {
		return nil, err
	}
	data := map[string]any{"Code": code, "Minutes": int(EmailCodeTTL.Minutes())}
	if err := u.mailer.Send(ctx, email, "", template, string(purpose), data); err != nil {
		return nil, fmt.Errorf("sending the code: %w", err)
	}
	return sent, nil
}

// useEmailCode checks code against the latest one of email and purpose and
// uses it up when it matches.
func (u *AuthService) useEmailCode(ctx context.Context, email string, purpose entities.EmailCodePurpose, code string) error {
	latest, err := u.codes.Latest(ctx, email, purpose)
	if err != nil {
		return err
	}
	if latest == nil || latest.ConsumedAt != nil || time.Now().After(latest.ExpiresAt) {
		return ErrEmailCodeInvalid
	}
	if latest.Attempts >= EmailCodeMaxAttempts {
		return ErrEmailCodeAttempts
	}
	if !auth.EmailCodeMatches(email, string(purpose), code, latest.CodeHash) {
		counted, err := u.codes.CountAttempt(ctx, latest.ID, EmailCodeMaxAttempts)
		if err != nil {
			return err
		}
		if !counted || latest.Attempts+1 >= EmailCodeMaxAttempts {
			return ErrEmailCodeAttempts
		}
		return ErrEmailCodeInvalid
	}
	// Two requests with the right code: only one gets it.
	consumed, err := u.codes.Consume(ctx, latest.ID)
	if err != nil {
		return err
	}
	if !consumed {
		return ErrEmailCodeInvalid
	}
	return nil
}

// VerifySignUpEmail trades a sign-up code for an email token, which the
// sign-up presents after onboarding.
func (u *AuthService) VerifySignUpEmail(ctx context.Context, email, code string) (string, time.Time, error) {
	email = normalizeEmail(email)
	if err := u.useEmailCode(ctx, email, entities.EmailCodeSignUp, code); err != nil {
		return "", time.Time{}, err
	}
	return auth.GenerateEmailToken(email, string(entities.EmailCodeSignUp), time.Now())
}

// ResetPassword sets a new password with a reset code and signs the user out
// of every device: whoever had the old password is out too.
func (u *AuthService) ResetPassword(ctx context.Context, email, code, password string) error {
	email = normalizeEmail(email)
	if err := u.useEmailCode(ctx, email, entities.EmailCodePasswordReset, code); err != nil {
		return err
	}
	user, err := u.repo.GetByEmail(email)
	if err != nil {
		return ErrEmailCodeInvalid
	}
	hash, err := auth.HashPassword(password)
	if err != nil {
		return err
	}
	if err := u.repo.SetPassword(user.ID, hash); err != nil {
		return err
	}
	if err := u.LogoutAll(user.ID); err != nil {
		authLogger.ErrorContext(ctx, "sign-out after password reset failed", "user_id", user.ID, "error", err)
	}
	return nil
}
