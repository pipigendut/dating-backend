package v1

import (
	dtov1 "github.com/pipigendut/dating-backend/internal/delivery/http/dto/mobile/v1"

	"errors"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	base "github.com/pipigendut/dating-backend/internal/delivery/http/dto"
	mapper "github.com/pipigendut/dating-backend/internal/delivery/http/mapper"
	"github.com/pipigendut/dating-backend/internal/entities"
	"github.com/pipigendut/dating-backend/internal/services"
)

func NewSwipeHandler(swipeSvc services.SwipeService, storageService storageUsecase, users userGetter) *SwipeHandler {
	return &SwipeHandler{
		swipeService:   swipeSvc,
		storageService: storageService,
		users:          users,
	}
}

type SwipeHandler struct {
	swipeService   services.SwipeService
	storageService storageUsecase
	users          userGetter
}

// GetCandidates godoc
// @Summary      Get swipe candidates
// @Description  Fetches a list of potential entities (solo users or groups) based on entity type and user preferences.
// @Tags         swipe
// @Accept       json
// @Produce      json
// @Security     BearerAuth
// @Param        query query dtov1.SwipeCandidatesFilter false "Filter criteria"
// @Success      200  {object}  base.BaseResponse{data=[]dtov1.EntityResponse} "Candidate list"
// @Router       /swipe/candidates [get]
func (h *SwipeHandler) GetCandidates(c *gin.Context) {
	userID := c.MustGet("userID").(uuid.UUID)

	var filter dtov1.SwipeCandidatesFilter
	if err := c.ShouldBindQuery(&filter); err != nil {
		base.Error(c, http.StatusBadRequest, "Invalid filter parameters", err.Error())
		return
	}

	svcFilter := services.SwipeFilter{
		Distance:          filter.Distance,
		StrictDistance:    filter.StrictDistance,
		MinAge:            filter.MinAge,
		MaxAge:            filter.MaxAge,
		Genders:           h.parseUUIDs(filter.Genders),
		Interests:         h.parseUUIDs(filter.Interests),
		RelationshipTypes: h.parseUUIDs(filter.RelationshipTypes),
		Latitude:          filter.Latitude,
		Longitude:         filter.Longitude,
		MinHeight:         filter.MinHeight,
		MaxHeight:         filter.MaxHeight,
	}

	// Set swiper entity
	swiperID, err := uuid.Parse(filter.SwiperEntityID)
	if err != nil {
		base.Error(c, http.StatusBadRequest, "Invalid swiper_entity_id", err.Error())
		return
	}
	svcFilter.SwiperEntityID = swiperID

	// Route to the correct service method based on entity_type
	var candidates []services.SwipeCandidate
	if filter.EntityType == "group" {
		if filter.EntityType != "" {
			et := entities.EntityType(filter.EntityType)
			svcFilter.EntityType = &et
		}
		candidates, err = h.swipeService.GetSwipeGroupCandidates(c.Request.Context(), userID, svcFilter, 10)
	} else {
		// Default: user swiper fetching user candidates
		candidates, err = h.swipeService.GetSwipeUserCandidates(c.Request.Context(), userID, svcFilter, 10)
	}

	if errors.Is(err, services.ErrHiddenFromSwipe) {
		base.Error(c, http.StatusForbidden, err.Error(), gin.H{"code": "hidden_from_swipe"})
		return
	}
	if err != nil {
		base.Error(c, http.StatusInternalServerError, "Failed to get swipe candidates", err.Error())
		return
	}

	viewer, ok := viewerOf(c, h.users)
	if !ok {
		return
	}
	respEntities := make([]dtov1.EntityResponse, 0, len(candidates))
	for _, candidate := range candidates {
		respEntities = append(respEntities, h.entityResponse(&candidate.Entity, candidate.User, candidate.Group, viewer))
	}

	base.OK(c, respEntities)
}

// Swipe godoc
// @Summary      Record a swipe
// @Description  Records a user's swipe (LIKE, PASS, or CRUSH) on a target entity and checks for a mutual match.
// @Tags         swipe
// @Accept       json
// @Produce      json
// @Security     BearerAuth
// @Param        request body dtov1.SwipeRequest true "Swipe action details"
// @Success      200  {object}  base.BaseResponse{data=dtov1.MatchResponse} "Swipe recorded result"
// @Router       /swipe [post]
func (h *SwipeHandler) Swipe(c *gin.Context) {
	userID := c.MustGet("userID").(uuid.UUID)

	var req dtov1.SwipeRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		base.Error(c, http.StatusBadRequest, "Invalid request", err.Error())
		return
	}

	match, matchedEntity, err := h.swipeService.CreateSwipe(c.Request.Context(), userID, req.SwiperEntityID, req.SwipedEntityID, req.Direction)
	if errors.Is(err, services.ErrHiddenFromSwipe) {
		base.Error(c, http.StatusForbidden, err.Error(), gin.H{"code": "hidden_from_swipe"})
		return
	}
	if err != nil {
		base.Error(c, swipeErrorStatus(err), err.Error(), "Failed to record swipe")
		return
	}

	if match != nil {
		viewer, ok := viewerOf(c, h.users)
		if !ok {
			return
		}
		matchedEntResp := &dtov1.EntityResponse{
			ID:   matchedEntity.ID,
			Type: string(matchedEntity.Type),
		}
		if matchedEntity.Type == entities.EntityTypeUser && matchedEntity.User != nil {
			ur := mapper.ToPublicProfileLiteResponse(matchedEntity.User, viewer, h.storageService)
			matchedEntResp.User = &ur
		} else if matchedEntity.Type == entities.EntityTypeGroup && matchedEntity.Group != nil {
			gr := mapper.ToGroupResponse(matchedEntity.Group, viewer, h.storageService)
			matchedEntResp.Group = &gr
		}

		base.OK(c, dtov1.MatchResponse{
			IsMatch:       true,
			MatchID:       match.ID,
			MatchedEntity: matchedEntResp,
		})
		return
	}

	base.OK(c, dtov1.MatchResponse{IsMatch: false})
}

// Likes lists come in pages of likesPageSize, at most maxLikesPageSize.
const (
	likesPageSize    = 20
	maxLikesPageSize = 50
)

// GetIncomingLikes godoc
// @Summary      Get incoming likes
// @Description  Returns the likes and crushes the user (or their groups) received. Without the see_likes plan feature each like is locked: no entity, and blurred_photos instead.
// @Tags         swipe
// @Accept       json
// @Produce      json
// @Security     BearerAuth
// @Param        limit query int false "Likes per page, 1 to 50" default(20)
// @Param        offset query int false "Likes to skip, newest first" default(0)
// @Success      200  {object}  base.BaseResponse{data=[]dtov1.IncomingLikeResponse} "Incoming likes list"
// @Router       /swipe/likes [get]
func (h *SwipeHandler) GetIncomingLikes(c *gin.Context) {
	userID := c.MustGet("userID").(uuid.UUID)

	limit, offset, ok := page(c, likesPageSize, maxLikesPageSize)
	if !ok {
		return
	}
	likes, err := h.swipeService.GetIncomingLikes(c.Request.Context(), userID, limit, offset)
	if err != nil {
		base.Error(c, http.StatusInternalServerError, "Failed to get incoming likes", err.Error())
		return
	}

	viewer, ok := viewerOf(c, h.users)
	if !ok {
		return
	}
	var respLikes []dtov1.IncomingLikeResponse
	for _, like := range likes {
		resp := dtov1.IncomingLikeResponse{
			ID:             like.SwipeID.String(),
			Locked:         like.Locked,
			BlurredPhotos:  like.BlurredPhotos,
			IsCrush:        like.IsCrush,
			IsBoosted:      like.IsBoosted,
			SwipeTime:      like.CreatedAt.Format(time.RFC3339),
			TargetEntityID: like.TargetEntityID.String(),
		}
		if !like.Locked {
			entResp := h.entityResponse(&like.Entity, like.User, like.Group, viewer)
			resp.Entity = &entResp
		}
		respLikes = append(respLikes, resp)
	}

	base.OK(c, respLikes)
}

// GetLikesSent godoc
// @Summary      Get sent likes
// @Description  Returns a list of entities that the specified entity has liked.
// @Tags         swipe
// @Accept       json
// @Produce      json
// @Security     BearerAuth
// @Param        limit query int false "Likes per page, 1 to 50" default(20)
// @Param        offset query int false "Likes to skip, newest first" default(0)
// @Success      200  {object}  base.BaseResponse{data=[]dtov1.SentLikeResponse} "Sent likes list"
// @Router       /swipe/likes/sent [get]
func (h *SwipeHandler) GetLikesSent(c *gin.Context) {
	userID := c.MustGet("userID").(uuid.UUID)

	limit, offset, ok := page(c, likesPageSize, maxLikesPageSize)
	if !ok {
		return
	}
	likes, err := h.swipeService.GetLikesSent(c.Request.Context(), userID, limit, offset)
	if err != nil {
		base.Error(c, http.StatusInternalServerError, "Failed to get sent likes", err.Error())
		return
	}

	viewer, ok := viewerOf(c, h.users)
	if !ok {
		return
	}
	var respLikes []dtov1.SentLikeResponse
	for _, like := range likes {
		entResp := h.entityResponse(&like.Entity, like.User, like.Group, viewer)

		respLikes = append(respLikes, dtov1.SentLikeResponse{
			ID:             like.SwipeID.String(),
			Entity:         entResp,
			IsCrush:        like.IsCrush,
			IsBoosted:      like.IsBoosted,
			CreatedAt:      like.CreatedAt.Format(time.RFC3339),
			ExpiresAt:      like.ExpiresAt.Format(time.RFC3339),
			SwiperEntityID: like.SwiperEntityID.String(),
		})
	}

	base.OK(c, respLikes)
}

// Unmatch godoc
// @Summary      Unmatch an entity
// @Description  Removes an existing match between the specified swiper entity and another entity.
// @Tags         swipe
// @Accept       json
// @Produce      json
// @Security     BearerAuth
// @Param        swiper_entity_id query string true "Swiper Entity ID"
// @Success      200  {object}  base.BaseResponse "Successfully unmatched"
// @Router       /swipe/unmatch/{entity_id} [post]
func (h *SwipeHandler) Unmatch(c *gin.Context) {
	userID := c.MustGet("userID").(uuid.UUID)
	targetEntityID, err := uuid.Parse(c.Param("entity_id"))
	if err != nil {
		base.Error(c, http.StatusBadRequest, "Invalid entity ID", err.Error())
		return
	}

	swiperEntityID, err := uuid.Parse(c.Query("swiper_entity_id"))
	if err != nil {
		base.Error(c, http.StatusBadRequest, "Invalid swiper_entity_id parameter", err.Error())
		return
	}

	if err := h.swipeService.DeleteMatch(c.Request.Context(), userID, swiperEntityID, targetEntityID); err != nil {
		base.Error(c, swipeErrorStatus(err), "Failed to unmatch", err.Error())
		return
	}

	base.OK(c, nil)
}

// Unlike godoc
// @Summary      Unlike an entity
// @Description  Removes a one-way swipe from the current active entity to another entity.
// @Tags         swipe
// @Accept       json
// @Produce      json
// @Security     BearerAuth
// @Param        entity_id path string true "Target Entity ID"
// @Param        swiper_entity_id query string true "Swiper Entity ID"
// @Success      200  {object}  base.BaseResponse "Successfully unliked"
// @Router       /swipe/unlike/{entity_id} [delete]
func (h *SwipeHandler) Unlike(c *gin.Context) {
	userID := c.MustGet("userID").(uuid.UUID)
	targetEntityID, err := uuid.Parse(c.Param("entity_id"))
	if err != nil {
		base.Error(c, http.StatusBadRequest, "Invalid entity ID", err.Error())
		return
	}

	swiperEntityID, err := uuid.Parse(c.Query("swiper_entity_id"))
	if err != nil {
		base.Error(c, http.StatusBadRequest, "Invalid swiper_entity_id parameter", err.Error())
		return
	}

	if err := h.swipeService.Unlike(c.Request.Context(), userID, swiperEntityID, targetEntityID); err != nil {
		base.Error(c, swipeErrorStatus(err), "Failed to unlike", err.Error())
		return
	}

	base.OK(c, nil)
}

// RewindSwipe godoc
// @Summary      Rewind the last pass
// @Description  Takes back the swiper's most recent swipe when it was a pass on swiped_entity_id, so the card can be seen again. Likes and crushes cannot be rewound. For plans with the rewind feature. A pass that had cleared the other side's like restores it.
// @Tags         swipe
// @Accept       json
// @Produce      json
// @Security     BearerAuth
// @Param        request body dtov1.RewindSwipeRequest true "Pass to rewind"
// @Success      200  {object}  base.BaseResponse
// @Failure      402  {object}  base.BaseResponse "Not in the user's plan"
// @Failure      409  {object}  base.BaseResponse "Not the last swipe, or not a pass"
// @Router       /swipe/rewind [post]
func (h *SwipeHandler) RewindSwipe(c *gin.Context) {
	userID := c.MustGet("userID").(uuid.UUID)
	var req dtov1.RewindSwipeRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		base.Error(c, http.StatusBadRequest, "Invalid request", err.Error())
		return
	}
	if err := h.swipeService.RewindSwipe(c.Request.Context(), userID, req.SwiperEntityID, req.SwipedEntityID); err != nil {
		status := swipeErrorStatus(err)
		message := "Failed to rewind the swipe"
		if status != http.StatusInternalServerError {
			message = err.Error()
		}
		base.Error(c, status, message, err.Error())
		return
	}
	base.OK(c, nil)
}

func (h *SwipeHandler) parseUUIDs(strs []string) []uuid.UUID {
	var uuids []uuid.UUID
	for _, s := range strs {
		if u, err := uuid.Parse(s); err == nil {
			uuids = append(uuids, u)
		}
	}
	return uuids
}

// GetLikesCount godoc
// @Summary      Get likes summary (count and last photo)
// @Description  Returns the total count of unexpired likes and the most recent liker's photo, blurred (a tiny JPEG data URL).
// @Tags         swipe
// @Accept       json
// @Produce      json
// @Security     BearerAuth
// @Success      200  {object}  base.BaseResponse{data=dtov1.LikesSummaryResponse} "Likes summary data"
// @Router       /swipe/likes/count [get]
func (h *SwipeHandler) GetLikesCount(c *gin.Context) {
	userID := c.MustGet("userID").(uuid.UUID)

	summary, err := h.swipeService.GetLikesSummary(c.Request.Context(), userID)
	if err != nil {
		base.Error(c, http.StatusInternalServerError, "Failed to get likes summary", err.Error())
		return
	}

	base.OK(c, dtov1.LikesSummaryResponse{
		Count:     summary.Count,
		LastPhoto: summary.LastPhotoPreview,
	})
}

// entityResponse is a user or a group as viewer sees them.
func (h *SwipeHandler) entityResponse(ent *entities.Entity, user *entities.User, group *entities.Group, viewer mapper.Viewer) dtov1.EntityResponse {
	resp := dtov1.EntityResponse{ID: ent.ID, Type: string(ent.Type)}
	if user != nil {
		ur := mapper.ToPublicProfileResponse(user, viewer, h.storageService)
		resp.User = &ur
	}
	if group != nil {
		gr := mapper.ToGroupResponse(group, viewer, h.storageService)
		resp.Group = &gr
	}
	return resp
}

// swipeErrorStatus maps a swipe service error to an HTTP status. Running out of
// swipes or crushes is a client-side limit, not a server failure.
func swipeErrorStatus(err error) int {
	switch {
	case errors.Is(err, services.ErrNotEntityOwner):
		return http.StatusForbidden
	case errors.Is(err, services.ErrMatchNotFound), errors.Is(err, services.ErrEntityNotFound):
		return http.StatusNotFound
	case errors.Is(err, services.ErrLikeLimitReached):
		return http.StatusTooManyRequests
	case errors.Is(err, services.ErrInsufficientCrushBalance), errors.Is(err, services.ErrRewindNotInPlan):
		return http.StatusPaymentRequired
	case errors.Is(err, services.ErrNothingToRewind), errors.Is(err, services.ErrRewindOnlyPass):
		return http.StatusConflict
	}
	return http.StatusInternalServerError
}
