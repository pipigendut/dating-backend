package v1

import (
	dtov1 "github.com/pipigendut/dating-backend/internal/delivery/http/dto/mobile/v1"

	"errors"
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	base "github.com/pipigendut/dating-backend/internal/delivery/http/dto"
	"github.com/pipigendut/dating-backend/internal/delivery/http/mapper"
	"github.com/pipigendut/dating-backend/internal/entities"
	appErrors "github.com/pipigendut/dating-backend/internal/infra/errors"
	"github.com/pipigendut/dating-backend/internal/services"
	"github.com/pipigendut/dating-backend/internal/username"
)

func NewUserHandler(userService *services.UserService, storageService *services.MediaService, verifyService *services.VerificationService, entitySvc services.EntityService, blocks blockChecker) *UserHandler {
	return &UserHandler{
		userService:    userService,
		storageService: storageService,
		verifyService:  verifyService,
		entityService:  entitySvc,
		blocks:         blocks,
	}
}

type UserHandler struct {
	userService    *services.UserService
	storageService *services.MediaService
	verifyService  *services.VerificationService
	entityService  services.EntityService
	blocks         blockChecker
}

// GetMyProfile godoc
// @Summary      The signed-in user's own profile
// @Description  Everything about the signed-in user, including what others never see: email, date of birth, coordinates, plan and balances.
// @Tags         users
// @Produce      json
// @Security     BearerAuth
// @Success      200  {object}  base.BaseResponse{data=dtov1.OwnProfileResponse} "Own profile"
// @Router       /users/profile [get]
func (h *UserHandler) GetMyProfile(c *gin.Context) {
	userID := c.MustGet("userID").(uuid.UUID)
	user, err := h.userService.GetProfile(userID.String())
	if err != nil {
		if appErr, ok := err.(*appErrors.AppError); ok {
			base.Error(c, appErr.Code, appErr.Message, nil)
			return
		}
		base.Error(c, http.StatusInternalServerError, "Internal server error", err.Error())
		return
	}
	base.OK(c, mapper.ToOwnProfileResponse(user, h.storageService))
}

// GetProfile godoc
// @Summary      A user's public profile
// @Description  What the app shows about a user: no email, date of birth or coordinates; the distance from the signed-in user's saved location in whole km (null when either location is unknown). The signed-in user's own profile is GET /users/profile.
// @Tags         users
// @Accept       json
// @Produce      json
// @Security     BearerAuth
// @Param        id   path      string  true  "User ID"
// @Success      200  {object}  base.BaseResponse{data=dtov1.PublicProfileResponse} "Public profile"
// @Failure      400  {object}  base.BaseResponse "Invalid request"
// @Failure      404  {object}  base.BaseResponse "User not found"
// @Failure      500  {object}  base.BaseResponse "Internal server error"
// @Router       /users/profile/{id} [get]
func (h *UserHandler) GetProfile(c *gin.Context) {
	id := c.Param("id")
	user, err := h.userService.GetProfile(id)
	if err != nil {
		if appErr, ok := err.(*appErrors.AppError); ok {
			base.Error(c, appErr.Code, appErr.Message, nil)
			return
		}
		base.Error(c, http.StatusInternalServerError, "Internal server error", err.Error())
		return
	}
	// Someone blocked (either way) looks like they do not exist.
	if viewer := c.MustGet("userID").(uuid.UUID); viewer != user.ID {
		hidden, err := h.blocks.HiddenFrom(c.Request.Context(), viewer, user.EntityID)
		if err != nil {
			base.Error(c, http.StatusInternalServerError, "Internal server error", nil)
			return
		}
		if hidden {
			base.Error(c, http.StatusNotFound, "User not found", nil)
			return
		}
	}

	viewer, ok := viewerOf(c, h.userService)
	if !ok {
		return
	}
	base.OK(c, mapper.ToPublicProfileResponse(user, viewer, h.storageService))
}

// UpdateProfile godoc
// @Summary      Update user profile
// @Description  Updates the authenticated user's profile information, including photos and preferences.
// @Tags         users
// @Accept       json
// @Produce      json
// @Security     BearerAuth
// @Param        request body dtov1.UpdateProfileRequest true "Profile update details"
// @Success      200  {object}  base.BaseResponse{data=dtov1.OwnProfileResponse} "Updated profile"
// @Failure      400  {object}  base.BaseResponse "Invalid request; errors.code underage when the date of birth is under 18, invalid_date_of_birth when it is not a real one, username_invalid when the username breaks the format"
// @Failure      409  {object}  base.BaseResponse "errors.code username_taken, or username_too_soon with errors.next_change_at (changed less than 30 days ago)"
// @Router       /users/profile [patch]
func (h *UserHandler) UpdateProfile(c *gin.Context) {
	userID := c.MustGet("userID").(uuid.UUID)

	var req dtov1.UpdateProfileRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		base.Error(c, http.StatusBadRequest, "Invalid request", err.Error())
		return
	}

	var photosDTO *[]services.PhotoDTO
	if req.Photos != nil {
		mapped := make([]services.PhotoDTO, len(*req.Photos))
		for i, p := range *req.Photos {
			mapped[i] = services.PhotoDTO{ID: p.ID, MediaID: p.MediaID, IsMain: p.IsMain, Destroy: p.Destroy}
		}
		photosDTO = &mapped
	}

	serviceReq := services.UpdateProfileRequest{
		FullName:         req.FullName,
		Username:         req.Username,
		DateOfBirth:      req.DateOfBirth,
		Gender:           req.Gender,
		HeightCM:         req.HeightCM,
		Bio:              req.Bio,
		InterestedIn:     req.InterestedIn,
		RelationshipType: req.RelationshipType,
		LocationCity:     req.LocationCity,
		LocationCountry:  req.LocationCountry,
		Latitude:         req.Latitude,
		Longitude:        req.Longitude,
		Interests:        req.Interests,
		Languages:        req.Languages,
		Photos:           photosDTO,
		ShowInSwipe:      req.ShowInSwipe,
	}

	if req.Status != nil {
		status := entities.UserStatus(*req.Status)
		serviceReq.Status = &status
	}

	if err := h.userService.UpdateProfile(userID, serviceReq); err != nil {
		if code, ok := dateOfBirthErrorCode(err); ok {
			base.Error(c, http.StatusBadRequest, err.Error(), gin.H{"code": code})
			return
		}
		if usernameError(c, err) {
			return
		}
		if appErr, ok := err.(*appErrors.AppError); ok {
			base.Error(c, appErr.Code, appErr.Message, nil)
			return
		}
		base.Error(c, http.StatusInternalServerError, "Failed to update profile", err.Error())
		return
	}

	updatedUser, err := h.userService.GetProfile(userID.String())
	if err != nil {
		base.Error(c, http.StatusInternalServerError, "Failed to fetch updated profile", err.Error())
		return
	}

	base.OK(c, mapper.ToOwnProfileResponse(updatedUser, h.storageService))
}

// usernameError answers a refused username, reporting whether err was one.
func usernameError(c *gin.Context, err error) bool {
	var tooSoon *services.UsernameTooSoonError
	switch {
	case errors.Is(err, username.ErrInvalid):
		base.Error(c, http.StatusBadRequest, err.Error(), gin.H{"code": "username_invalid"})
	case errors.Is(err, services.ErrUsernameTaken):
		base.Error(c, http.StatusConflict, err.Error(), gin.H{"code": "username_taken"})
	case errors.As(err, &tooSoon):
		base.Error(c, http.StatusConflict, err.Error(), gin.H{"code": "username_too_soon", "next_change_at": tooSoon.Next})
	default:
		return false
	}
	return true
}

// dateOfBirthErrorCode is the errors.code of a refused date of birth.
func dateOfBirthErrorCode(err error) (string, bool) {
	switch {
	case errors.Is(err, services.ErrUnderage):
		return "underage", true
	case errors.Is(err, services.ErrInvalidDateOfBirth):
		return "invalid_date_of_birth", true
	}
	return "", false
}

// DeleteAccount godoc
// @Summary      Delete user account
// @Description  Deletes the signed-in user's account at once: email, name, date of birth, location, profile, photos, sign-in links, devices and sessions are wiped; matches and chats end shortly after. Messages, reports, orders and verification requests stay, pointing at a "Deleted user". The email can sign up again, as a new account.
// @Tags         users
// @Security     BearerAuth
// @Success      200  {object}  base.BaseResponse "Successfully deleted"
// @Failure      409  {object}  base.BaseResponse "The user organizes an event that is running"
// @Router       /users/profile [delete]
func (h *UserHandler) DeleteAccount(c *gin.Context) {
	userID := c.MustGet("userID").(uuid.UUID)

	if err := h.userService.DeleteAccount(userID); err != nil {
		if errors.Is(err, services.ErrOrganizesOngoingEvent) {
			base.Error(c, http.StatusConflict,
				"You organize an event that is running. End it first, then you can delete your account.", err.Error())
			return
		}
		base.Error(c, http.StatusInternalServerError, "Failed to delete account", err.Error())
		return
	}

	base.OK(c, nil)
}

// SubmitVerification godoc
// @Summary      Submit a selfie for face verification
// @Description  Upload the selfie first through the media flow with purpose "verification_selfie", then send its media_id here. Depending on the face_verification_mode app config, the request is decided immediately (auto_onnx, auto_mock) or waits for an admin (manual). Returns 503 when the face matcher cannot run (for example the ONNX model is missing); the attempt is not counted.
// @Tags         users
// @Accept       json
// @Produce      json
// @Security     BearerAuth
// @Param        request body dtov1.SubmitVerificationRequest true "Selfie"
// @Success      200  {object}  base.BaseResponse{data=dtov1.VerificationResponse} "Verification request"
// @Router       /users/verifications [post]
func (h *UserHandler) SubmitVerification(c *gin.Context) {
	userID := c.MustGet("userID").(uuid.UUID)

	var req dtov1.SubmitVerificationRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		base.Error(c, http.StatusBadRequest, "Invalid request", err.Error())
		return
	}

	result, err := h.verifyService.Submit(c.Request.Context(), userID, req.MediaID)
	if err != nil {
		switch {
		case errors.Is(err, services.ErrFaceVerificationLimitExceeded):
			base.Error(c, http.StatusTooManyRequests, "Daily Limit Exceeded", err.Error())
		case errors.Is(err, services.ErrVerificationPending), errors.Is(err, services.ErrAlreadyVerified):
			base.Error(c, http.StatusConflict, err.Error(), err.Error())
		case errors.Is(err, services.ErrNoProfilePhoto), errors.Is(err, services.ErrInvalidMedia), errors.Is(err, services.ErrMediaNotReady):
			base.Error(c, http.StatusBadRequest, err.Error(), err.Error())
		case errors.Is(err, services.ErrMediaForbidden), errors.Is(err, services.ErrMediaNotFound):
			base.Error(c, http.StatusBadRequest, "Invalid selfie", err.Error())
		case errors.Is(err, services.ErrFaceVerificationFailed):
			// The cause (e.g. a missing ONNX model) is logged by the service.
			base.Error(c, http.StatusServiceUnavailable, "Face verification failed", err.Error())
		default:
			base.Error(c, http.StatusInternalServerError, "Verification process failed", err.Error())
		}
		return
	}

	base.OK(c, mapper.ToVerificationResponse(result, h.verifyService.Mode()))
}

// GetVerification godoc
// @Summary      The user's latest face verification request
// @Description  Returns the latest request and the current mode, or a null request when the user never submitted one.
// @Tags         users
// @Produce      json
// @Security     BearerAuth
// @Success      200  {object}  base.BaseResponse{data=dtov1.VerificationStatusResponse} "Verification status"
// @Router       /users/verifications/latest [get]
func (h *UserHandler) GetVerification(c *gin.Context) {
	userID := c.MustGet("userID").(uuid.UUID)

	latest, err := h.verifyService.Latest(c.Request.Context(), userID)
	if err != nil {
		base.Error(c, http.StatusInternalServerError, "Failed to load verification status", err.Error())
		return
	}

	resp := dtov1.VerificationStatusResponse{Mode: string(h.verifyService.Mode())}
	if latest != nil {
		r := mapper.ToVerificationResponse(latest, h.verifyService.Mode())
		resp.Request = &r
	}
	base.OK(c, resp)
}
