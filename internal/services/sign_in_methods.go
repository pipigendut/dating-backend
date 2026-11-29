package services

import (
	"context"
	"errors"
	"fmt"
	"log"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/pipigendut/dating-backend/internal/entities"
	"github.com/pipigendut/dating-backend/internal/providers/identity"
	"github.com/pipigendut/dating-backend/pkg/auth"
	"gorm.io/gorm"
)

// One email is one account. An account signs in with a password, with Google
// or Apple, or any of them; each Google or Apple account it signs in with is
// linked from Settings, never automatically, so an account only ever gains a
// way in that its owner added.

// SignInMethodPassword is the password, next to the provider names.
const SignInMethodPassword = "password"

var (
	ErrWrongCredentials = errors.New("email or password incorrect")
	// ErrEmailRegistered: signing up with an email an account already has.
	ErrEmailRegistered = errors.New("this email is already registered")
	// ErrProviderNotLinked: signing in with Google or Apple whose email has an
	// account that has not linked that provider.
	ErrProviderNotLinked = errors.New("this email is registered with another sign-in method: sign in with it, then connect this account in Settings")
	// ErrPasswordNotSet: signing in with a password to an account that has none.
	ErrPasswordNotSet = errors.New("this account signs in with Google or Apple")
	// ErrProviderEmailUnverified: the provider shared no email, or one it has
	// not verified.
	ErrProviderEmailUnverified = errors.New("this account has no verified email")
	// ErrProviderEmailMismatch: linking a provider account whose email is not
	// the account's.
	ErrProviderEmailMismatch = errors.New("this account's email is different from yours")
	// ErrProviderLinkedElsewhere: the provider account signs in to another user.
	ErrProviderLinkedElsewhere = errors.New("this account is already connected to another user")
	// ErrProviderAlreadyLinked: another account of the provider is linked.
	ErrProviderAlreadyLinked = errors.New("another account of this provider is already connected")
	ErrSignInMethodNotFound  = errors.New("this sign-in method is not connected")
	// ErrLastSignInMethod: removing the only way the user can sign in.
	ErrLastSignInMethod   = errors.New("this is the only way to sign in to your account")
	ErrInvalidSignupToken = errors.New("sign-up expired: sign in again")
)

// SignInMethodsError is a refusal that names the ways the account does sign
// in, so the app can point the user to the right one.
type SignInMethodsError struct {
	Err     error
	Methods []string
}

func (e *SignInMethodsError) Error() string { return e.Err.Error() }
func (e *SignInMethodsError) Unwrap() error { return e.Err }

func (u *AuthService) methodsError(err error, user *entities.User) error {
	methods, listErr := u.signInMethods(user)
	if listErr != nil {
		log.Printf("[AuthService] listing sign-in methods of %s: %v", user.ID, listErr)
	}
	return &SignInMethodsError{Err: err, Methods: methods}
}

// signInMethods lists how user signs in: "password", then linked providers.
func (u *AuthService) signInMethods(user *entities.User) ([]string, error) {
	methods := []string{}
	if user.PasswordHash != nil {
		methods = append(methods, SignInMethodPassword)
	}
	linked, err := u.repo.ListProviders(user.ID)
	if err != nil {
		return methods, err
	}
	for _, l := range linked {
		methods = append(methods, l.Provider)
	}
	return methods, nil
}

// ProviderSignup is a verified identity with no account yet: the app runs
// onboarding and finishes with ProviderRegister and Token.
type ProviderSignup struct {
	Token     string
	ExpiresAt time.Time
	Email     string
	Name      string
	Picture   string
}

// ProviderSignInResult is either a signed-in user or a sign-up to finish.
type ProviderSignInResult struct {
	Token        string
	RefreshToken string
	User         *entities.User
	Signup       *ProviderSignup
}

// SignInNonce issues the nonce a sign-in with provider must carry (Apple).
func (u *AuthService) SignInNonce(ctx context.Context, provider identity.Provider) (*identity.Nonce, error) {
	return u.identities.IssueNonce(ctx, provider)
}

// verifiedIdentity checks idToken and that it carries a verified email.
func (u *AuthService) verifiedIdentity(ctx context.Context, provider identity.Provider, idToken string) (*identity.Identity, error) {
	id, err := u.identities.Verify(ctx, provider, idToken)
	if err != nil {
		return nil, err
	}
	if id.Email == "" || !id.EmailVerified {
		return nil, ErrProviderEmailUnverified
	}
	return id, nil
}

// ProviderSignIn signs in with a Google or Apple ID token. The provider
// account's own link signs in; an email that has an account without that link
// is refused (it is linked from Settings); an unknown email starts a sign-up.
func (u *AuthService) ProviderSignIn(ctx context.Context, provider identity.Provider, idToken string, device DeviceDTO) (*ProviderSignInResult, error) {
	if err := device.validate(); err != nil {
		return nil, err
	}
	id, err := u.verifiedIdentity(ctx, provider, idToken)
	if err != nil {
		return nil, err
	}

	user, err := u.repo.GetByProvider(string(provider), id.Subject)
	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, err
	}
	if err == nil {
		if user.Status == entities.UserStatusBanned {
			return nil, ErrUserBanned
		}
		if full, err := u.repo.GetWithRelations(user.ID); err == nil {
			user = full
		}
		token, refresh, err := u.signIn(user.ID, device)
		if err != nil {
			return nil, err
		}
		return &ProviderSignInResult{Token: token, RefreshToken: refresh, User: user}, nil
	}

	existing, err := u.repo.GetByEmail(id.Email)
	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, err
	}
	if err == nil {
		if existing.Status == entities.UserStatusBanned {
			return nil, ErrUserBanned
		}
		return nil, u.methodsError(ErrProviderNotLinked, existing)
	}

	signup := auth.SignupIdentity{Provider: string(provider), Subject: id.Subject, Email: id.Email, Name: id.Name, Picture: id.Picture}
	token, exp, err := auth.GenerateSignupToken(signup, time.Now())
	if err != nil {
		return nil, err
	}
	return &ProviderSignInResult{Signup: &ProviderSignup{Token: token, ExpiresAt: exp, Email: id.Email, Name: id.Name, Picture: id.Picture}}, nil
}

type ProviderRegisterDTO struct {
	SignupToken string
	Profile     RegistrationProfile
	Device      DeviceDTO
}

// ProviderRegister creates the account a ProviderSignIn sign-up started,
// signed in with that Google or Apple account and no password.
func (u *AuthService) ProviderRegister(ctx context.Context, provider identity.Provider, dto ProviderRegisterDTO) (string, string, *entities.User, error) {
	if err := dto.Device.validate(); err != nil {
		return "", "", nil, err
	}
	signup, err := auth.ValidateSignupToken(dto.SignupToken)
	if err != nil || signup.Provider != string(provider) {
		return "", "", nil, ErrInvalidSignupToken
	}
	// Registered in the meantime (another device, a second tap).
	if owner, err := u.repo.GetByProvider(signup.Provider, signup.Subject); err == nil {
		return "", "", nil, u.methodsError(ErrEmailRegistered, owner)
	} else if !errors.Is(err, gorm.ErrRecordNotFound) {
		return "", "", nil, err
	}
	p := dto.Profile
	if strings.TrimSpace(p.FullName) == "" {
		p.FullName = signup.Name
	}
	link := &entities.AuthProvider{Provider: signup.Provider, ProviderUserID: signup.Subject, Email: signup.Email}
	return u.newAccount(ctx, signup.Email, nil, link, signup.Picture, p, dto.Device)
}

// SignInMethods is what the app's settings show.
type SignInMethods struct {
	Email       string
	HasPassword bool
	Linked      []entities.AuthProvider
	// Available lists the providers this server accepts.
	Available []identity.Provider
}

func (u *AuthService) ListSignInMethods(ctx context.Context, userID uuid.UUID) (*SignInMethods, error) {
	user, err := u.repo.GetByID(userID)
	if err != nil {
		return nil, err
	}
	linked, err := u.repo.ListProviders(userID)
	if err != nil {
		return nil, err
	}
	out := &SignInMethods{HasPassword: user.PasswordHash != nil, Linked: linked, Available: []identity.Provider{}}
	if user.Email != nil {
		out.Email = *user.Email
	}
	for _, p := range identity.Providers {
		if _, ok := u.identities[p]; ok {
			out.Available = append(out.Available, p)
		}
	}
	return out, nil
}

// LinkSignInProvider connects the Google or Apple account of idToken to the
// user. Its email must be the account's, except an Apple Hide My Email
// address, which stands in for it.
func (u *AuthService) LinkSignInProvider(ctx context.Context, userID uuid.UUID, provider identity.Provider, idToken string) (*SignInMethods, error) {
	id, err := u.identities.Verify(ctx, provider, idToken)
	if err != nil {
		return nil, err
	}
	user, err := u.repo.GetByID(userID)
	if err != nil {
		return nil, err
	}
	if !id.PrivateRelay {
		if id.Email == "" || !id.EmailVerified {
			return nil, ErrProviderEmailUnverified
		}
		if user.Email == nil || !strings.EqualFold(id.Email, *user.Email) {
			return nil, ErrProviderEmailMismatch
		}
	}

	owner, err := u.repo.GetByProvider(string(provider), id.Subject)
	switch {
	case err == nil && owner.ID == userID:
		return u.ListSignInMethods(ctx, userID) // already connected
	case err == nil:
		return nil, ErrProviderLinkedElsewhere
	case !errors.Is(err, gorm.ErrRecordNotFound):
		return nil, err
	}

	linked, err := u.repo.ListProviders(userID)
	if err != nil {
		return nil, err
	}
	for _, l := range linked {
		if l.Provider == string(provider) {
			return nil, ErrProviderAlreadyLinked
		}
	}
	if err := u.repo.LinkProvider(userID, string(provider), id.Subject, id.Email); err != nil {
		return nil, fmt.Errorf("linking %s: %w", provider, err)
	}
	return u.ListSignInMethods(ctx, userID)
}

// UnlinkSignInProvider disconnects a provider, unless it is the user's only
// way to sign in.
func (u *AuthService) UnlinkSignInProvider(ctx context.Context, userID uuid.UUID, provider identity.Provider) (*SignInMethods, error) {
	user, err := u.repo.GetByID(userID)
	if err != nil {
		return nil, err
	}
	methods, err := u.signInMethods(user)
	if err != nil {
		return nil, err
	}
	found := false
	for _, m := range methods {
		if m == string(provider) {
			found = true
		}
	}
	if !found {
		return nil, ErrSignInMethodNotFound
	}
	if len(methods) == 1 {
		return nil, ErrLastSignInMethod
	}
	if err := u.repo.UnlinkProvider(userID, string(provider)); err != nil {
		return nil, err
	}
	return u.ListSignInMethods(ctx, userID)
}
