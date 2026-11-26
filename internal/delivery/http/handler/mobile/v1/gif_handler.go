package v1

import (
	"errors"
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	base "github.com/pipigendut/dating-backend/internal/delivery/http/dto"
	dtov1 "github.com/pipigendut/dating-backend/internal/delivery/http/dto/mobile/v1"
	"github.com/pipigendut/dating-backend/internal/entities"
	"github.com/pipigendut/dating-backend/internal/services"
)

type GifHandler struct {
	gifService  services.GifService
	chatService services.ChatService
}

func NewGifHandler(gifSvc services.GifService, chatSvc services.ChatService) *GifHandler {
	return &GifHandler{
		gifService:  gifSvc,
		chatService: chatSvc,
	}
}

func (h *GifHandler) Search(c *gin.Context) {
	userID := c.MustGet("userID").(uuid.UUID)
	query := c.Query("q")
	limit, _ := strconv.Atoi(c.DefaultQuery("limit", "20"))
	offset, _ := strconv.Atoi(c.DefaultQuery("offset", "0"))
	locale := c.DefaultQuery("locale", "id")

	gifs, err := h.gifService.Search(c.Request.Context(), userID.String(), query, locale, limit, offset)
	if err != nil {
		base.Error(c, http.StatusInternalServerError, "Failed to search GIFs", err.Error())
		return
	}

	base.OK(c, gifs)
}

func (h *GifHandler) Trending(c *gin.Context) {
	userID := c.MustGet("userID").(uuid.UUID)
	limit, _ := strconv.Atoi(c.DefaultQuery("limit", "20"))
	offset, _ := strconv.Atoi(c.DefaultQuery("offset", "0"))
	locale := c.DefaultQuery("locale", "id")

	gifs, err := h.gifService.Trending(c.Request.Context(), userID.String(), locale, limit, offset)
	if err != nil {
		base.Error(c, http.StatusInternalServerError, "Failed to fetch trending GIFs", err.Error())
		return
	}

	base.OK(c, gifs)
}

func (h *GifHandler) SendGifMessage(c *gin.Context) {
	userID := c.MustGet("userID").(uuid.UUID)

	var req dtov1.SendGifRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		base.Error(c, http.StatusBadRequest, "Invalid request body", err.Error())
		return
	}

	// A GIF is hosted by the provider: its URL is the message content.
	err := h.chatService.SendMessage(c.Request.Context(), userID, req.ConversationID, entities.MessageTypeGif, req.URL, &entities.MessageMetadata{
		GifProvider: "klipy", // Can be based on config later
		ImageWidth:  req.Width,
		ImageHeight: req.Height,
	}, nil)
	if err != nil {
		if status, ok := chatAccessErrorStatus(err); ok {
			var limited *services.TooManyMessagesError
			if errors.As(err, &limited) {
				c.Header("Retry-After", strconv.Itoa(int(limited.RetryAfter.Seconds())+1))
				base.Error(c, status, "You are sending messages too fast. Please wait a moment.", nil)
				return
			}
			base.Error(c, status, "Failed to send GIF message", err.Error())
			return
		}
		base.Error(c, http.StatusInternalServerError, "Failed to send GIF message", err.Error())
		return
	}

	base.OK(c, gin.H{"status": "queued"})
}
