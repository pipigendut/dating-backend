package v1

import (
	"errors"
	"math"
	"strconv"

	dtov1 "github.com/pipigendut/dating-backend/internal/delivery/http/dto/mobile/v1"
	"github.com/pipigendut/dating-backend/internal/entities"
	"github.com/pipigendut/dating-backend/internal/logging"
	"github.com/pipigendut/dating-backend/internal/providers/identity"

	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/pipigendut/dating-backend/internal/delivery/http/clientinfo"
	base "github.com/pipigendut/dating-backend/internal/delivery/http/dto"
	"github.com/pipigendut/dating-backend/internal/delivery/http/mapper"
	"github.com/pipigendut/dating-backend/internal/services"
)

var authLogger = logging.Component("auth")

type AuthHandler struct {
	svc            *services.AuthService
	storageService *services.MediaService
}

func NewAuthHandler(svc *services.AuthService, storageService *services.MediaService) *AuthHandler {
	return &AuthHandler{svc: svc, storageService: storageService}
}

// CheckEmail godoc
// @Summary      Check if email exists
// @Description  Whether an account has this email, and how it signs in (password, google, apple), so the app can offer the right way in.
// @Tags         auth
// @Accept       json
// @Produce      json
// @Param        X-Turnstile-Token  header  string  true  "Cloudflare Turnstile token, good once (400 captcha_required without it, 403 captcha_failed when bad, 503 captcha_unavailable)"
// @Param        request  body      dtov1.CheckEmailRequest  true  "Email to check"
// @Success      200      {object}  base.BaseResponse{data=dtov1.CheckEmailResponse}
// @Failure      400      {object}  base.BaseResponse
// @Failure      403      {object}  base.BaseResponse "Turnstile token refused"
// @Router       /auth/check-email [post]
func (h *AuthHandler) CheckEmail(c *gin.Context) {
	var req dtov1.CheckEmailRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		base.Error(c, http.StatusBadRequest, "Invalid request", err.Error())
		return
	}

	exists, methods, err := h.svc.CheckEmail(req.Email)
	if err != nil {
		base.Error(c, http.StatusInternalServerError, "Internal server error", err.Error())
		return
	}
	if methods == nil {
		methods = []string{}
	}

	base.OK(c, dtov1.CheckEmailResponse{Exists: exists, Methods: methods})
}

// Register godoc
// @Summary      Register via Email
// @Description  Creates an account that signs in with email and password. The email must be proven first: email_token comes from POST /auth/email-codes/verify (400 email_not_verified without it). An email that already has an account is refused with 409 and errors.code email_registered, with errors.methods naming how it signs in.
// @Tags         auth
// @Accept       json
// @Produce      json
// @Param        request  body      dtov1.RegisterEmailRequest  true  "Registration details"
// @Success      200      {object}  base.BaseResponse{data=dtov1.AuthResponse}
// @Failure      400      {object}  base.BaseResponse
// @Router       /auth/register [post]
func (h *AuthHandler) Register(c *gin.Context) {
	var req dtov1.RegisterEmailRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		base.Error(c, http.StatusBadRequest, "Invalid request", err.Error())
		return
	}
	if !knownPlatform(c) {
		return
	}

	token, refresh, user, err := h.svc.RegisterEmail(services.RegisterEmailDTO{
		Email:      req.Email,
		Password:   req.Password,
		EmailToken: req.EmailToken,
		Profile:    registrationProfile(req.RegistrationProfileRequest),
		Device:     deviceFrom(c, req.Device),
	})
	if err != nil {
		authError(c, err, http.StatusBadRequest)
		return
	}

	base.OK(c, dtov1.AuthResponse{Token: token, RefreshToken: sessionRefresh(c, refresh), User: mapper.ToOwnProfileResponse(user, h.storageService)})
}

// Login godoc
// @Summary      Login via Email
// @Description  Signs in with email and password. An account without a password (it signed up with Google or Apple) is refused with 409 and errors.code password_not_set, with errors.methods.
// @Tags         auth
// @Accept       json
// @Produce      json
// @Param        X-Turnstile-Token  header  string  true  "Cloudflare Turnstile token, good once (400 captcha_required without it, 403 captcha_failed when bad, 503 captcha_unavailable)"
// @Param        request  body      dtov1.LoginEmailRequest  true  "Login credentials"
// @Success      200      {object}  base.BaseResponse{data=dtov1.AuthResponse}
// @Failure      401      {object}  base.BaseResponse
// @Failure      403      {object}  base.BaseResponse "Turnstile token refused"
// @Router       /auth/login [post]
func (h *AuthHandler) Login(c *gin.Context) {
	var req dtov1.LoginEmailRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		base.Error(c, http.StatusBadRequest, "Invalid request", err.Error())
		return
	}
	if !knownPlatform(c) {
		return
	}

	dto := services.LoginEmailDTO{
		Email:    req.Email,
		Password: req.Password,
		Device:   deviceFrom(c, req.Device),
	}

	token, refresh, user, err := h.svc.LoginEmail(dto)
	if err != nil {
		authError(c, err, http.StatusInternalServerError)
		return
	}

	base.OK(c, dtov1.AuthResponse{Token: token, RefreshToken: sessionRefresh(c, refresh), User: mapper.ToOwnProfileResponse(user, h.storageService)})
}

// RequestEmailCode godoc
// @Summary      Email a one-time code
// @Description  sign_up: proves the email before an email sign-up; refused with 409 email_registered (and errors.methods) for an email that has an account. password_reset: for choosing a new password; refused with 409 password_not_set (and errors.methods) for an account without a password (Google/Apple-only), and returns 200 without emailing for unknown or banned addresses. One code per email and purpose works at a time, for 10 minutes; another can be asked after resend_at (429 code_cooldown before, with Retry-After), up to the daily per-purpose limit in app_configs (429 code_daily_limit).
// @Tags         auth
// @Accept       json
// @Produce      json
// @Param        X-Turnstile-Token  header  string  true  "Cloudflare Turnstile token, good once (400 captcha_required without it, 403 captcha_failed when bad, 503 captcha_unavailable)"
// @Param        request  body      dtov1.RequestEmailCodeRequest  true  "Email and purpose"
// @Success      200      {object}  base.BaseResponse{data=dtov1.EmailCodeSentResponse}
// @Failure      403      {object}  base.BaseResponse "Turnstile token refused"
// @Failure      409      {object}  base.BaseResponse{errors=dtov1.SignInMethodsErrorResponse}
// @Failure      429      {object}  base.BaseResponse
// @Router       /auth/email-codes [post]
func (h *AuthHandler) RequestEmailCode(c *gin.Context) {
	var req dtov1.RequestEmailCodeRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		base.Error(c, http.StatusBadRequest, "Invalid request", err.Error())
		return
	}
	sent, err := h.svc.RequestEmailCode(c.Request.Context(), req.Email, entities.EmailCodePurpose(req.Purpose))
	if err != nil {
		authError(c, err, http.StatusInternalServerError)
		return
	}
	base.OK(c, dtov1.EmailCodeSentResponse{ExpiresAt: sent.ExpiresAt, ResendAt: sent.ResendAt})
}

// VerifyEmailCode godoc
// @Summary      Prove the email of an email sign-up
// @Description  Trades the sign_up code for the email_token POST /auth/register needs (valid 24 hours). A wrong code answers 400 code_invalid; after 5 wrong codes the code stops working (400 too_many_attempts) and a new one must be asked.
// @Tags         auth
// @Accept       json
// @Produce      json
// @Param        request  body      dtov1.VerifyEmailCodeRequest  true  "Email and code"
// @Success      200      {object}  base.BaseResponse{data=dtov1.EmailVerifiedResponse}
// @Failure      400      {object}  base.BaseResponse
// @Router       /auth/email-codes/verify [post]
func (h *AuthHandler) VerifyEmailCode(c *gin.Context) {
	var req dtov1.VerifyEmailCodeRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		base.Error(c, http.StatusBadRequest, "Invalid request", err.Error())
		return
	}
	token, exp, err := h.svc.VerifySignUpEmail(c.Request.Context(), req.Email, req.Code)
	if err != nil {
		authError(c, err, http.StatusInternalServerError)
		return
	}
	base.OK(c, dtov1.EmailVerifiedResponse{EmailToken: token, ExpiresAt: exp})
}

// ResetPassword godoc
// @Summary      Choose a new password
// @Description  With the password_reset code. Every device of the account is signed out; sign in again with the new password.
// @Tags         auth
// @Accept       json
// @Produce      json
// @Param        request  body      dtov1.ResetPasswordRequest  true  "Email, code and new password"
// @Success      200      {object}  base.BaseResponse
// @Failure      400      {object}  base.BaseResponse
// @Router       /auth/password-reset [post]
func (h *AuthHandler) ResetPassword(c *gin.Context) {
	var req dtov1.ResetPasswordRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		base.Error(c, http.StatusBadRequest, "Invalid request", err.Error())
		return
	}
	if err := h.svc.ResetPassword(c.Request.Context(), req.Email, req.Code, req.Password); err != nil {
		authError(c, err, http.StatusInternalServerError)
		return
	}
	base.OK(c, nil)
}

// AppleNonce godoc
// @Summary      Nonce for Sign in with Apple
// @Description  A single-use nonce for one Sign in with Apple request, good for 10 minutes. The app passes it as is to Apple (nonce of the request), Apple copies it into the identity token, and POST /auth/apple and POST /users/sign-in-methods/apple accept a token only with a nonce from here that was not used yet (401 invalid_token otherwise).
// @Tags         auth
// @Produce      json
// @Success      200  {object}  base.BaseResponse{data=dtov1.AppleNonceResponse}
// @Failure      503  {object}  base.BaseResponse "Sign in with Apple is not configured"
// @Router       /auth/apple/nonce [post]
func (h *AuthHandler) AppleNonce(c *gin.Context) {
	n, err := h.svc.SignInNonce(c.Request.Context(), identity.Apple)
	if err != nil {
		authError(c, err, http.StatusInternalServerError)
		return
	}
	base.OK(c, dtov1.AppleNonceResponse{Nonce: n.Value, ExpiresAt: n.ExpiresAt})
}

// ProviderSignIn godoc
// @Summary      Sign in with Google or Apple
// @Description  Verifies the provider's ID token. A linked provider account signs in (status signed_in). An email with no account starts a sign-up (status sign_up): run onboarding, then finish with POST /auth/{provider}/register and the signup token. An email whose account has not connected this provider is refused with 409, errors.code provider_not_linked and errors.methods: the user signs in another way and connects it in Settings. An Apple token must carry an unused nonce from POST /auth/apple/nonce (401 invalid_token otherwise).
// @Tags         auth
// @Accept       json
// @Produce      json
// @Param        provider path      string                       true "Provider" Enums(google, apple)
// @Param        request  body      dtov1.ProviderSignInRequest  true "ID token"
// @Success      200      {object}  base.BaseResponse{data=dtov1.ProviderSignInResponse}
// @Failure      401      {object}  base.BaseResponse "Invalid ID token"
// @Failure      409      {object}  base.BaseResponse{errors=dtov1.SignInMethodsErrorResponse}
// @Router       /auth/{provider} [post]
func (h *AuthHandler) ProviderSignIn(provider identity.Provider) gin.HandlerFunc {
	return func(c *gin.Context) {
		var req dtov1.ProviderSignInRequest
		if err := c.ShouldBindJSON(&req); err != nil {
			base.Error(c, http.StatusBadRequest, "Invalid request", err.Error())
			return
		}
		if !knownPlatform(c) {
			return
		}
		res, err := h.svc.ProviderSignIn(c.Request.Context(), provider, req.IDToken, deviceFrom(c, req.Device))
		if err != nil {
			authError(c, err, http.StatusInternalServerError)
			return
		}
		if res.Signup != nil {
			base.OK(c, dtov1.ProviderSignInResponse{Status: "sign_up", Signup: &dtov1.ProviderSignupResponse{
				SignupToken: res.Signup.Token, ExpiresAt: res.Signup.ExpiresAt,
				Email: res.Signup.Email, FullName: res.Signup.Name, Picture: res.Signup.Picture,
			}})
			return
		}
		user := mapper.ToOwnProfileResponse(res.User, h.storageService)
		base.OK(c, dtov1.ProviderSignInResponse{Status: "signed_in", Token: res.Token, RefreshToken: sessionRefresh(c, res.RefreshToken), User: &user})
	}
}

// ProviderRegister godoc
// @Summary      Finish a Google or Apple sign-up
// @Description  Creates the account a sign-in with status sign_up started, signed in with that provider account (no password). The signup token is valid for 24 hours.
// @Tags         auth
// @Accept       json
// @Produce      json
// @Param        provider path      string                         true "Provider" Enums(google, apple)
// @Param        request  body      dtov1.ProviderRegisterRequest  true "Signup token and profile"
// @Success      200      {object}  base.BaseResponse{data=dtov1.AuthResponse}
// @Failure      401      {object}  base.BaseResponse "Signup token expired or invalid"
// @Failure      409      {object}  base.BaseResponse{errors=dtov1.SignInMethodsErrorResponse}
// @Router       /auth/{provider}/register [post]
func (h *AuthHandler) ProviderRegister(provider identity.Provider) gin.HandlerFunc {
	return func(c *gin.Context) {
		var req dtov1.ProviderRegisterRequest
		if err := c.ShouldBindJSON(&req); err != nil {
			base.Error(c, http.StatusBadRequest, "Invalid request", err.Error())
			return
		}
		if !knownPlatform(c) {
			return
		}
		token, refresh, user, err := h.svc.ProviderRegister(c.Request.Context(), provider, services.ProviderRegisterDTO{
			SignupToken: req.SignupToken,
			Profile:     registrationProfile(req.RegistrationProfileRequest),
			Device:      deviceFrom(c, req.Device),
		})
		if err != nil {
			authError(c, err, http.StatusBadRequest)
			return
		}
		base.OK(c, dtov1.AuthResponse{Token: token, RefreshToken: sessionRefresh(c, refresh), User: mapper.ToOwnProfileResponse(user, h.storageService)})
	}
}

// ListSignInMethods godoc
// @Summary      The account's sign-in methods
// @Description  Whether it has a password, the Google and Apple accounts connected to it, and the providers that can be connected.
// @Tags         users
// @Produce      json
// @Security     BearerAuth
// @Success      200  {object}  base.BaseResponse{data=dtov1.SignInMethodsResponse}
// @Router       /users/sign-in-methods [get]
func (h *AuthHandler) ListSignInMethods(c *gin.Context) {
	m, err := h.svc.ListSignInMethods(c.Request.Context(), c.MustGet("userID").(uuid.UUID))
	if err != nil {
		authError(c, err, http.StatusInternalServerError)
		return
	}
	base.OK(c, signInMethodsResponse(m))
}

// LinkSignInMethod godoc
// @Summary      Connect Google or Apple
// @Description  Connects the provider account of the ID token, so the user can also sign in with it. Its email must be the account's (409 email_mismatch), except an Apple Hide My Email address. A provider account connected to someone else is refused (409 linked_elsewhere), as is a second account of the same provider (409 already_linked). An Apple token must carry an unused nonce from POST /auth/apple/nonce (401 invalid_token otherwise).
// @Tags         users
// @Accept       json
// @Produce      json
// @Security     BearerAuth
// @Param        provider path      string                         true "Provider" Enums(google, apple)
// @Param        request  body      dtov1.LinkSignInMethodRequest  true "ID token"
// @Success      200      {object}  base.BaseResponse{data=dtov1.SignInMethodsResponse}
// @Router       /users/sign-in-methods/{provider} [post]
func (h *AuthHandler) LinkSignInMethod(c *gin.Context) {
	provider, ok := identity.Known(c.Param("provider"))
	if !ok {
		base.Error(c, http.StatusNotFound, "Unknown sign-in provider", nil)
		return
	}
	var req dtov1.LinkSignInMethodRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		base.Error(c, http.StatusBadRequest, "Invalid request", err.Error())
		return
	}
	m, err := h.svc.LinkSignInProvider(c.Request.Context(), c.MustGet("userID").(uuid.UUID), provider, req.IDToken)
	if err != nil {
		authError(c, err, http.StatusInternalServerError)
		return
	}
	base.OK(c, signInMethodsResponse(m))
}

// UnlinkSignInMethod godoc
// @Summary      Disconnect Google or Apple
// @Description  The account's only way to sign in cannot be disconnected (409 last_method).
// @Tags         users
// @Produce      json
// @Security     BearerAuth
// @Param        provider path      string  true "Provider" Enums(google, apple)
// @Success      200      {object}  base.BaseResponse{data=dtov1.SignInMethodsResponse}
// @Router       /users/sign-in-methods/{provider} [delete]
func (h *AuthHandler) UnlinkSignInMethod(c *gin.Context) {
	provider, ok := identity.Known(c.Param("provider"))
	if !ok {
		base.Error(c, http.StatusNotFound, "Unknown sign-in provider", nil)
		return
	}
	m, err := h.svc.UnlinkSignInProvider(c.Request.Context(), c.MustGet("userID").(uuid.UUID), provider)
	if err != nil {
		authError(c, err, http.StatusInternalServerError)
		return
	}
	base.OK(c, signInMethodsResponse(m))
}

func signInMethodsResponse(m *services.SignInMethods) dtov1.SignInMethodsResponse {
	out := dtov1.SignInMethodsResponse{Email: m.Email, HasPassword: m.HasPassword, Linked: []dtov1.LinkedSignInMethodResponse{}, Available: []string{}}
	for _, l := range m.Linked {
		out.Linked = append(out.Linked, dtov1.LinkedSignInMethodResponse{Provider: l.Provider, Email: l.Email, LinkedAt: l.CreatedAt})
	}
	for _, p := range m.Available {
		out.Available = append(out.Available, string(p))
	}
	return out
}

// signInMethodsCodes names, for the app, why a sign-in or sign-up that the
// account's methods explain was refused.
var signInMethodsCodes = map[error]string{
	services.ErrEmailRegistered:   "email_registered",
	services.ErrProviderNotLinked: "provider_not_linked",
	services.ErrPasswordNotSet:    "password_not_set",
}

// authError answers a refused sign-in, sign-up or sign-in method change.
// Errors it does not know get fallback.
func authError(c *gin.Context, err error, fallback int) {
	var me *services.SignInMethodsError
	if errors.As(err, &me) {
		methods := me.Methods
		if methods == nil {
			methods = []string{}
		}
		base.Error(c, http.StatusConflict, err.Error(), dtov1.SignInMethodsErrorResponse{Code: signInMethodsCodes[me.Err], Methods: methods})
		return
	}
	var cooldown *services.EmailCodeCooldownError
	if errors.As(err, &cooldown) {
		seconds := int(math.Ceil(cooldown.RetryAfter.Seconds()))
		c.Header("Retry-After", strconv.Itoa(seconds))
		base.Error(c, http.StatusTooManyRequests, err.Error(), gin.H{"code": "code_cooldown", "retry_after": seconds})
		return
	}
	coded := []struct {
		err    error
		status int
		code   string
	}{
		{services.ErrUserBanned, http.StatusForbidden, "banned"},
		{services.ErrWrongCredentials, http.StatusUnauthorized, "wrong_credentials"},
		{identity.ErrInvalidToken, http.StatusUnauthorized, "invalid_token"},
		{services.ErrInvalidSignupToken, http.StatusUnauthorized, "signup_expired"},
		{identity.ErrNotConfigured, http.StatusServiceUnavailable, "provider_unavailable"},
		{services.ErrProviderEmailUnverified, http.StatusBadRequest, "email_unverified"},
		{services.ErrUnknownPlatform, http.StatusBadRequest, "unknown_platform"},
		{services.ErrProviderEmailMismatch, http.StatusConflict, "email_mismatch"},
		{services.ErrProviderLinkedElsewhere, http.StatusConflict, "linked_elsewhere"},
		{services.ErrProviderAlreadyLinked, http.StatusConflict, "already_linked"},
		{services.ErrLastSignInMethod, http.StatusConflict, "last_method"},
		{services.ErrSignInMethodNotFound, http.StatusNotFound, "not_linked"},
		{services.ErrEmailCodeInvalid, http.StatusBadRequest, "code_invalid"},
		{services.ErrEmailCodeAttempts, http.StatusBadRequest, "too_many_attempts"},
		{services.ErrEmailCodeDailyLimit, http.StatusTooManyRequests, "code_daily_limit"},
		{services.ErrEmailNotVerified, http.StatusBadRequest, "email_not_verified"},
		{services.ErrUnknownCodePurpose, http.StatusBadRequest, "unknown_purpose"},
		{services.ErrUnderage, http.StatusBadRequest, "underage"},
		{services.ErrInvalidDateOfBirth, http.StatusBadRequest, "invalid_date_of_birth"},
	}
	for _, e := range coded {
		if errors.Is(err, e.err) {
			// The message of the known error, not the details wrapped in it.
			base.Error(c, e.status, e.err.Error(), gin.H{"code": e.code})
			return
		}
	}
	if fallback >= http.StatusInternalServerError {
		authLogger.ErrorContext(c.Request.Context(), "auth request failed", "method", c.Request.Method, "path", c.FullPath(), "error", err)
	}
	base.Error(c, fallback, err.Error(), nil)
}

// registrationProfile is the onboarding profile of a sign-up request.
func registrationProfile(r dtov1.RegistrationProfileRequest) services.RegistrationProfile {
	var photos *[]services.PhotoDTO
	if r.Photos != nil {
		mapped := make([]services.PhotoDTO, len(*r.Photos))
		for i, p := range *r.Photos {
			mapped[i] = services.PhotoDTO{MediaID: p.MediaID, IsMain: p.IsMain}
		}
		photos = &mapped
	}
	return services.RegistrationProfile{
		FullName:        r.FullName,
		DateOfBirth:     r.DateOfBirth,
		Gender:          r.Gender,
		HeightCM:        r.HeightCM,
		Bio:             r.Bio,
		InterestedIn:    r.InterestedIn,
		LookingFor:      r.LookingFor,
		ShowInSwipe:     r.ShowInSwipe,
		LocationCity:    r.LocationCity,
		LocationCountry: r.LocationCountry,
		Latitude:        r.Latitude,
		Longitude:       r.Longitude,
		Interests:       r.Interests,
		Languages:       r.Languages,
		Photos:          photos,
	}
}

// Refresh godoc
// @Summary      Refresh Access Token
// @Description  A new access token (and refresh token: they rotate) for a valid refresh token and device ID. The phones send refresh_token in the body and get the new one back in it; the web app (X-Client-Platform: web) sends and gets it as the httpOnly cookie swipee_refresh, and the body has none.
// @Tags         auth
// @Accept       json
// @Produce      json
// @Param        request  body      dtov1.RefreshTokenRequest  true  "Refresh credentials"
// @Success      200      {object}  base.BaseResponse{data=dtov1.TokenResponse}
// @Failure      401      {object}  base.BaseResponse
// @Router       /auth/refresh [post]
func (h *AuthHandler) Refresh(c *gin.Context) {
	var req dtov1.RefreshTokenRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		base.Error(c, http.StatusBadRequest, "Invalid request", err.Error())
		return
	}

	refreshToken := req.RefreshToken
	if isWeb(c) {
		cookie, err := c.Cookie(refreshCookie)
		if err != nil {
			base.Error(c, http.StatusUnauthorized, services.ErrInvalidSession.Error(), nil)
			return
		}
		refreshToken = cookie
	}
	if refreshToken == "" {
		base.Error(c, http.StatusBadRequest, "Invalid request", "refresh_token is required")
		return
	}

	client := clientinfo.From(c)
	token, refresh, err := h.svc.RefreshToken(refreshToken, services.DeviceDTO{
		DeviceID:   req.DeviceID,
		Platform:   client.Platform,
		AppVersion: client.AppVersion,
		UserAgent:  client.UserAgent,
		IP:         client.IP,
	})
	if errors.Is(err, services.ErrUserBanned) {
		base.Error(c, http.StatusForbidden, err.Error(), nil)
		return
	}
	if err != nil {
		clearRefreshCookie(c)
		base.Error(c, http.StatusUnauthorized, services.ErrInvalidSession.Error(), nil)
		return
	}

	base.OK(c, dtov1.TokenResponse{Token: token, RefreshToken: sessionRefresh(c, refresh)})
}

// Logout godoc
// @Summary      Log out this device
// @Description  Signs out the device the request names: its tokens stop working and it gets no more push notifications. The user's other devices stay signed in.
// @Tags         auth
// @Security     BearerAuth
// @Accept       json
// @Produce      json
// @Param        request  body      dtov1.LogoutRequest  true  "Device"
// @Success      200      {object}  base.BaseResponse
// @Failure      401      {object}  base.BaseResponse
// @Router       /auth/logout [post]
func (h *AuthHandler) Logout(c *gin.Context) {
	var req dtov1.LogoutRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		base.Error(c, http.StatusBadRequest, "Invalid request", err.Error())
		return
	}
	// The browser forgets the session even when the server could not end it.
	clearRefreshCookie(c)
	if err := h.svc.Logout(c.MustGet("userID").(uuid.UUID), req.DeviceID); err != nil {
		base.Error(c, http.StatusInternalServerError, "Failed to log out", err.Error())
		return
	}
	base.OK(c, nil)
}

// LogoutAll godoc
// @Summary      Log out of all devices
// @Description  Signs out every device of the user, this one included.
// @Tags         auth
// @Security     BearerAuth
// @Produce      json
// @Success      200      {object}  base.BaseResponse
// @Failure      401      {object}  base.BaseResponse
// @Router       /auth/logout-all [post]
func (h *AuthHandler) LogoutAll(c *gin.Context) {
	// The browser forgets the session even when the server could not end it.
	clearRefreshCookie(c)
	if err := h.svc.LogoutAll(c.MustGet("userID").(uuid.UUID)); err != nil {
		base.Error(c, http.StatusInternalServerError, "Failed to log out", err.Error())
		return
	}
	base.OK(c, nil)
}

// knownPlatform refuses a sign-in that does not say whether it comes from
// iOS, Android or the web (the app always sends it).
func knownPlatform(c *gin.Context) bool {
	if clientinfo.From(c).Platform == "" {
		base.Error(c, http.StatusBadRequest, "Unknown client platform", "send the "+clientinfo.HeaderPlatform+" header: ios, android or web")
		return false
	}
	return true
}

// deviceFrom is the device a sign-in happens on: the body's description of
// it, and what the request headers say.
func deviceFrom(c *gin.Context, d dtov1.DeviceRequest) services.DeviceDTO {
	client := clientinfo.From(c)
	return services.DeviceDTO{
		DeviceID:    d.DeviceID,
		Platform:    client.Platform,
		DeviceName:  d.DeviceName,
		DeviceModel: d.DeviceModel,
		OSVersion:   d.OSVersion,
		AppVersion:  d.AppVersion,
		UserAgent:   client.UserAgent,
		FCMToken:    d.FCMToken,
		IP:          client.IP,
	}
}
