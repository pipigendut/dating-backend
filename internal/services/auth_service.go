package services

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/pipigendut/dating-backend/internal/entities"
	"github.com/pipigendut/dating-backend/internal/providers/identity"
	"github.com/pipigendut/dating-backend/internal/repository"
	"github.com/pipigendut/dating-backend/pkg/auth"
	"gorm.io/gorm"
)

// RefreshTokenExpiry is how long a refresh token lasts: JWT_REFRESH_TOKEN_EXPIRY_DAYS (default 30).
func RefreshTokenExpiry() time.Duration {
	if v := os.Getenv("JWT_REFRESH_TOKEN_EXPIRY_DAYS"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			return time.Duration(n) * 24 * time.Hour
		}
	}
	return 30 * 24 * time.Hour
}

type AuthService struct {
	repo             repository.UserRepository
	sessionRepo      repository.SessionRepository
	devices          repository.DeviceRepository
	entityRepo       repository.EntityRepository
	mediaService     *MediaService
	promotionService PromotionService
	// identities verifies Google and Apple ID tokens.
	identities identity.Verifiers
	// codes and mailer email the codes that prove an address (WithEmailCodes).
	codes  repository.EmailCodeRepository
	mailer codeMailer
}

func NewAuthService(repo repository.UserRepository, sessionRepo repository.SessionRepository, devices repository.DeviceRepository, entityRepo repository.EntityRepository, mediaService *MediaService, promotionService PromotionService, identities identity.Verifiers) *AuthService {
	return &AuthService{
		repo:             repo,
		sessionRepo:      sessionRepo,
		devices:          devices,
		entityRepo:       entityRepo,
		mediaService:     mediaService,
		promotionService: promotionService,
		identities:       identities,
	}
}

// PhotoDTO is one entry of a user's photo list. ID references an existing
// photo; MediaID references media from the upload flow for a new one.
type PhotoDTO struct {
	ID      *string `json:"id,omitempty"`
	MediaID *string `json:"media_id,omitempty"`
	IsMain  bool    `json:"is_main"`
	Destroy *bool   `json:"destroy,omitempty"`
}

// registrationPhotos builds the photo rows of a user being registered. Each
// requested photo must reference ready profile-photo media; when none is given,
// externalURL (a social account picture) becomes the main photo. The media is
// claimed by claimPhotos once the user row exists.
func (u *AuthService) registrationPhotos(ctx context.Context, userID uuid.UUID, photos *[]PhotoDTO, externalURL string) ([]entities.Photo, error) {
	var result []entities.Photo

	if photos != nil && len(*photos) > 0 {
		for i, p := range *photos {
			if p.MediaID == nil || *p.MediaID == "" {
				return nil, errors.New("media_id is required for every photo")
			}
			mediaID, err := uuid.Parse(*p.MediaID)
			if err != nil {
				return nil, errors.New("invalid media_id")
			}
			media, err := u.mediaService.Validate(ctx, mediaID, userID, entities.MediaPurposeProfilePhoto)
			if err != nil {
				return nil, fmt.Errorf("photo rejected: %w", err)
			}
			result = append(result, entities.Photo{
				UserID:    userID,
				MediaID:   media.ID,
				IsMain:    p.IsMain,
				SortOrder: i,
			})
		}
		return result, nil
	}

	if externalURL != "" {
		media, err := u.mediaService.CreateExternal(ctx, nil, entities.MediaPurposeProfilePhoto, externalURL)
		if err != nil {
			// A bad picture URL must not block the login itself.
			log.Printf("[AuthService] Skipping external profile picture: %v", err)
			return nil, nil
		}
		result = append(result, entities.Photo{UserID: userID, MediaID: media.ID, IsMain: true})
	}
	return result, nil
}

// claimPhotos marks the media behind a new user's photos as owned and in use.
func (u *AuthService) claimPhotos(ctx context.Context, userID uuid.UUID, photos []entities.Photo) {
	for _, photo := range photos {
		if _, err := u.mediaService.Attach(ctx, photo.MediaID, userID, entities.MediaPurposeProfilePhoto); err != nil {
			log.Printf("[AuthService] Failed to claim media %s for user %s: %v", photo.MediaID, userID, err)
		}
	}
}

// DeviceDTO is the device a sign-in happens on: what the app sent in the
// request body, plus its platform, user agent and address from the request.
type DeviceDTO struct {
	DeviceID    string
	Platform    entities.Platform
	DeviceName  string
	DeviceModel string
	OSVersion   string
	AppVersion  string
	UserAgent   string
	FCMToken    string
	IP          string
}

// ErrUnknownPlatform: a sign-in did not say whether it comes from iOS,
// Android or the web.
var ErrUnknownPlatform = errors.New("unknown client platform")

// ErrInvalidSession: a refresh token that is unknown, used, expired, or no
// longer belongs to a signed-in device.
var ErrInvalidSession = errors.New("invalid or expired session")

func (d DeviceDTO) validate() error {
	if _, ok := entities.ParsePlatform(string(d.Platform)); !ok {
		return ErrUnknownPlatform
	}
	return nil
}

// RegistrationProfile is what onboarding collects, whichever way the user
// signs up.
type RegistrationProfile struct {
	ID              *string
	FullName        string
	DateOfBirth     string
	Gender          *string
	HeightCM        *int
	Bio             *string
	InterestedIn    *string
	LookingFor      *string
	LocationCity    *string
	LocationCountry *string
	Latitude        *float64
	Longitude       *float64
	Interests       *[]string
	Languages       *[]string
	Photos          *[]PhotoDTO
}

type RegisterEmailDTO struct {
	Email    string
	Password string
	// EmailToken proves the address (VerifySignUpEmail).
	EmailToken string
	Profile    RegistrationProfile
	Device     DeviceDTO
}

type LoginEmailDTO struct {
	Email    string
	Password string
	Device   DeviceDTO
}

// signIn records the device a user signs in (or registers) on and issues
// its first tokens.
func (u *AuthService) signIn(userID uuid.UUID, dto DeviceDTO) (string, string, error) {
	if err := dto.validate(); err != nil {
		return "", "", err
	}
	now := time.Now()
	device := &entities.Device{
		UserID:      userID,
		DeviceID:    dto.DeviceID,
		Platform:    dto.Platform,
		DeviceName:  dto.DeviceName,
		DeviceModel: dto.DeviceModel,
		OSVersion:   dto.OSVersion,
		AppVersion:  dto.AppVersion,
		UserAgent:   dto.UserAgent,
		LastIP:      dto.IP,
		LastLoginAt: now,
		LastSeenAt:  now,
	}
	if dto.FCMToken != "" {
		device.FCMToken = &dto.FCMToken
	}
	if err := u.devices.SignIn(context.Background(), device); err != nil {
		return "", "", fmt.Errorf("recording the device: %w", err)
	}
	return u.issueTokens(userID, device.ID)
}

// issueTokens gives a device a new access token and refresh token.
func (u *AuthService) issueTokens(userID, deviceRowID uuid.UUID) (string, string, error) {
	accessToken, err := auth.GenerateToken(userID)
	if err != nil {
		return "", "", err
	}
	refreshToken, err := auth.GenerateRefreshToken()
	if err != nil {
		return "", "", err
	}
	if err := u.sessionRepo.CreateRefreshToken(&entities.RefreshToken{
		UserID:    userID,
		DeviceID:  deviceRowID,
		TokenHash: auth.HashToken(refreshToken),
		ExpiresAt: time.Now().Add(RefreshTokenExpiry()),
	}); err != nil {
		return "", "", err
	}

	// Every sign-in, registration and token refresh passes here, so it doubles
	// as "the user opened the app" for activity stats and discovery ranking.
	if err := u.repo.MarkActive(userID, time.Now()); err != nil {
		log.Printf("[AuthService] marking user %s active: %v", userID, err)
	}
	return accessToken, refreshToken, nil
}

func parseDateOfBirthStr(s string) (time.Time, error) {
	// Try RFC3339 explicitly
	if t, err := time.Parse(time.RFC3339, s); err == nil {
		return t, nil
	}
	// Try mobile standard format first
	if t, err := time.Parse("2006-01-02T15:04:05.000Z", s); err == nil {
		return t, nil
	}
	// Try YYYY-MM-DD
	if t, err := time.Parse("2006-01-02", s); err == nil {
		return t, nil
	}
	// Try DD/MM/YYYY
	if t, err := time.Parse("02/01/2006", s); err == nil {
		return t, nil
	}
	return time.Time{}, errors.New("invalid date format")
}

func getString(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

func getInt(i *int) int {
	if i == nil {
		return 0
	}
	return *i
}

func parseUUIDPtr(s *string) *uuid.UUID {
	if s == nil || strings.TrimSpace(*s) == "" {
		return nil
	}
	id, err := uuid.Parse(strings.TrimSpace(*s))
	if err != nil {
		return nil
	}
	return &id
}

func parseCommaSeparatedUUIDs(s *string) []uuid.UUID {
	if s == nil || *s == "" {
		return nil
	}
	parts := strings.Split(*s, ",")
	var ids []uuid.UUID
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		if id, err := uuid.Parse(p); err == nil {
			ids = append(ids, id)
		}
	}
	return ids
}

func parseStringArrayToUUIDs(arr *[]string) []uuid.UUID {
	if arr == nil {
		return nil
	}
	var ids []uuid.UUID
	for _, p := range *arr {
		p = strings.TrimSpace(p)
		if id, err := uuid.Parse(p); err == nil {
			ids = append(ids, id)
		}
	}
	return ids
}

func toMasterGenders(ids []uuid.UUID) []entities.MasterGender {
	var res []entities.MasterGender
	for _, id := range ids {
		m := entities.MasterGender{}
		m.ID = id
		res = append(res, m)
	}
	return res
}

func toMasterInterests(ids []uuid.UUID) []entities.MasterInterest {
	var res []entities.MasterInterest
	for _, id := range ids {
		m := entities.MasterInterest{}
		m.ID = id
		res = append(res, m)
	}
	return res
}

func toMasterLanguages(ids []uuid.UUID) []entities.MasterLanguage {
	var res []entities.MasterLanguage
	for _, id := range ids {
		m := entities.MasterLanguage{}
		m.ID = id
		res = append(res, m)
	}
	return res
}

// normalizeEmail is how emails are stored and compared: one account per
// address, whatever the case.
func normalizeEmail(email string) string {
	return strings.ToLower(strings.TrimSpace(email))
}

// CheckEmail reports whether an account uses email, and how it signs in.
func (u *AuthService) CheckEmail(email string) (bool, []string, error) {
	user, err := u.repo.GetByEmail(normalizeEmail(email))
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return false, nil, nil
	}
	if err != nil {
		return false, nil, err
	}
	methods, err := u.signInMethods(user)
	return true, methods, err
}

func (u *AuthService) RegisterEmail(dto RegisterEmailDTO) (string, string, *entities.User, error) {
	// Before anything is created: a sign-in must say what it runs on.
	if err := dto.Device.validate(); err != nil {
		return "", "", nil, err
	}
	email := normalizeEmail(dto.Email)
	if verified, err := auth.ValidateEmailToken(dto.EmailToken, string(entities.EmailCodeSignUp)); err != nil || verified != email {
		return "", "", nil, ErrEmailNotVerified
	}
	hashedPassword, err := auth.HashPassword(dto.Password)
	if err != nil {
		return "", "", nil, err
	}
	return u.newAccount(context.Background(), email, &hashedPassword, nil, "", dto.Profile, dto.Device)
}

// newAccount creates the account for email, or brings back the deleted
// account that had it. An active account with the email is refused with its
// sign-in methods. link is the Google or Apple account it signs up with;
// picture is that account's photo, used when the profile has none.
func (u *AuthService) newAccount(ctx context.Context, email string, passwordHash *string, link *entities.AuthProvider, picture string, p RegistrationProfile, device DeviceDTO) (string, string, *entities.User, error) {
	existing, err := u.repo.GetByEmailUnscoped(email)
	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		return "", "", nil, err
	}
	if err != nil {
		existing = nil
	}
	if existing != nil && (existing.DeletedAt == nil || !existing.DeletedAt.Valid) {
		return "", "", nil, u.methodsError(ErrEmailRegistered, existing)
	}
	restoring := existing != nil

	userID := uuid.New()
	if restoring {
		userID = existing.ID
	} else if p.ID != nil && *p.ID != "" {
		if parsed, errParse := uuid.Parse(*p.ID); errParse == nil {
			userID = parsed
		}
	}

	dob, err := parseDateOfBirthStr(p.DateOfBirth)
	if err != nil {
		return "", "", nil, errors.New("invalid date_of_birth format")
	}

	user := &entities.User{
		Email:           &email,
		PasswordHash:    passwordHash,
		Status:          entities.UserStatusActive,
		FullName:        p.FullName,
		DateOfBirth:     dob,
		HeightCM:        getInt(p.HeightCM),
		Bio:             getString(p.Bio),
		LocationCity:    getString(p.LocationCity),
		LocationCountry: getString(p.LocationCountry),
		Latitude:        p.Latitude,
		Longitude:       p.Longitude,
		GenderID:        parseUUIDPtr(p.Gender),
	}
	user.ID = userID

	if restoring {
		user.DeletedAt = nil
		// A new entity: the account cleanup deleted the old one.
		ent := &entities.Entity{Type: entities.EntityTypeUser}
		if err := u.entityRepo.Create(ctx, ent); err != nil {
			log.Printf("[AuthService] re-creating the entity of restored user %s: %v", userID, err)
		} else {
			user.EntityID = ent.ID
		}
	}

	if relIDs := parseCommaSeparatedUUIDs(p.LookingFor); len(relIDs) > 0 {
		user.RelationshipTypeID = &relIDs[0]
	}
	user.InterestedGenders = toMasterGenders(parseCommaSeparatedUUIDs(p.InterestedIn))
	user.Interests = toMasterInterests(parseStringArrayToUUIDs(p.Interests))
	user.Languages = toMasterLanguages(parseStringArrayToUUIDs(p.Languages))

	user.Photos, err = u.registrationPhotos(ctx, userID, p.Photos, picture)
	if err != nil {
		return "", "", nil, err
	}

	if restoring {
		if err := u.repo.Update(user); err != nil {
			return "", "", nil, err
		}
		if link != nil {
			if err := u.repo.LinkProvider(userID, link.Provider, link.ProviderUserID, link.Email); err != nil {
				return "", "", nil, err
			}
		}
	} else {
		if link != nil {
			l := *link
			l.UserID = userID
			user.AuthProviders = []entities.AuthProvider{l}
		}
		if err := u.repo.CreateWithRelations(user); err != nil {
			return "", "", nil, err
		}
	}
	u.claimPhotos(ctx, userID, user.Photos)

	// The full user, with master data preloaded, for the response.
	if fullUser, err := u.repo.GetWithRelations(userID); err == nil {
		user = fullUser
	}

	token, refresh, err := u.signIn(userID, device)
	if err == nil && !restoring && u.promotionService != nil {
		// The registration offer is for new accounts only.
		go u.promotionService.GrantRegistration(context.Background(), userID)
	}
	return token, refresh, user, err
}

func (u *AuthService) LoginEmail(dto LoginEmailDTO) (string, string, *entities.User, error) {
	// Before anything is created: a sign-in must say what it runs on.
	if err := dto.Device.validate(); err != nil {
		return "", "", nil, err
	}
	user, err := u.repo.GetByEmail(normalizeEmail(dto.Email))
	if err != nil {
		return "", "", nil, ErrWrongCredentials
	}
	if user.PasswordHash == nil {
		if user.Status == entities.UserStatusBanned {
			return "", "", nil, ErrUserBanned
		}
		// Signed up with Google or Apple: say so rather than "wrong password".
		return "", "", nil, u.methodsError(ErrPasswordNotSet, user)
	}
	if !auth.CheckPasswordHash(dto.Password, *user.PasswordHash) {
		return "", "", nil, ErrWrongCredentials
	}
	if user.Status == entities.UserStatusBanned {
		return "", "", nil, ErrUserBanned
	}

	fullUser, _ := u.repo.GetWithRelations(user.ID)
	if fullUser != nil {
		user = fullUser
	}

	token, refresh, err := u.signIn(user.ID, dto.Device)
	return token, refresh, user, err
}

// RefreshToken trades a refresh token for new tokens. The token must belong
// to the device asking, and that device must still be signed in; each token
// works once.
func (u *AuthService) RefreshToken(refreshTokenStr string, client DeviceDTO) (string, string, error) {
	tokenRec, err := u.sessionRepo.GetRefreshTokenByHash(auth.HashToken(refreshTokenStr))
	if err != nil || tokenRec.RevokedAt != nil || tokenRec.ExpiresAt.Before(time.Now()) {
		return "", "", ErrInvalidSession
	}
	// A deleted account is gone at once, not when its cleanup runs.
	owner, err := u.repo.GetByID(tokenRec.UserID)
	if err != nil {
		return "", "", ErrInvalidSession
	}
	if owner.Status == entities.UserStatusBanned {
		return "", "", ErrUserBanned
	}

	ctx := context.Background()
	device, err := u.devices.Get(ctx, tokenRec.UserID, client.DeviceID)
	if err != nil || device.SignedOutAt != nil || device.ID != tokenRec.DeviceID {
		return "", "", ErrInvalidSession
	}
	if err := u.sessionRepo.RevokeRefreshToken(tokenRec.ID); err != nil {
		return "", "", err
	}

	seen := repository.DeviceSeen{At: time.Now(), IP: client.IP, Platform: client.Platform, AppVersion: client.AppVersion, UserAgent: client.UserAgent}
	if err := u.devices.Seen(ctx, tokenRec.UserID, client.DeviceID, seen); err != nil {
		log.Printf("[AuthService] recording device %s seen: %v", client.DeviceID, err)
	}
	return u.issueTokens(tokenRec.UserID, device.ID)
}

// Logout signs out one device: its tokens stop working and it gets no more
// push notifications. The user's other devices stay signed in.
func (u *AuthService) Logout(userID uuid.UUID, deviceID string) error {
	ctx := context.Background()
	device, err := u.devices.Get(ctx, userID, deviceID)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil // nothing signed in there
	}
	if err != nil {
		return err
	}
	if err := u.sessionRepo.RevokeDeviceTokens(device.ID); err != nil {
		return err
	}
	return u.devices.SignOut(ctx, userID, deviceID, time.Now())
}

// LogoutAll signs out every device of the user, e.g. after losing a phone.
func (u *AuthService) LogoutAll(userID uuid.UUID) error {
	if err := u.sessionRepo.RevokeAllUserTokens(userID); err != nil {
		return err
	}
	return u.devices.SignOutAll(context.Background(), userID, time.Now())
}
