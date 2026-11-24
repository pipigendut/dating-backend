package v1

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/pipigendut/dating-backend/internal/entities"
	"github.com/pipigendut/dating-backend/internal/services"
)

func TestSwipeErrorStatus(t *testing.T) {
	cases := []struct {
		err  error
		want int
	}{
		{services.ErrDailySwipeLimitReached, http.StatusTooManyRequests},
		{fmt.Errorf("tx: %w", services.ErrDailySwipeLimitReached), http.StatusTooManyRequests},
		{services.ErrInsufficientCrushBalance, http.StatusPaymentRequired},
		{services.ErrNotEntityOwner, http.StatusForbidden},
		{services.ErrMatchNotFound, http.StatusNotFound},
		{errors.New("db down"), http.StatusInternalServerError},
	}
	for _, tc := range cases {
		if got := swipeErrorStatus(tc.err); got != tc.want {
			t.Errorf("swipeErrorStatus(%v) = %d, want %d", tc.err, got, tc.want)
		}
	}
}

// The app shows these verbatim, so the wording is part of the API.
func TestSwipeErrorMessagesAreStable(t *testing.T) {
	if got := services.ErrDailySwipeLimitReached.Error(); got != "Daily swipe limit reached" {
		t.Errorf("daily limit message = %q", got)
	}
	if got := services.ErrInsufficientCrushBalance.Error(); got != "Insufficient crush balance" {
		t.Errorf("crush balance message = %q", got)
	}
}

type stubChatService struct {
	services.ChatService
	err error
}

func (s stubChatService) GetMessages(context.Context, uuid.UUID, uuid.UUID, int, int) ([]entities.Message, error) {
	return nil, s.err
}

func TestGetMessagesAccessErrors(t *testing.T) {
	gin.SetMode(gin.TestMode)
	cases := []struct {
		err  error
		want int
	}{
		{services.ErrNotConversationParticipant, http.StatusForbidden},
		{services.ErrConversationNotFound, http.StatusNotFound},
		{errors.New("db down"), http.StatusInternalServerError},
	}
	for _, tc := range cases {
		h := &ChatHandler{chatService: stubChatService{err: tc.err}}
		r := gin.New()
		r.GET("/conversations/:id/messages", func(c *gin.Context) {
			c.Set("userID", uuid.New())
			h.GetMessages(c)
		})

		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, "/conversations/"+uuid.NewString()+"/messages", nil)
		r.ServeHTTP(rec, req)

		if rec.Code != tc.want {
			t.Errorf("error %q: status = %d, want %d", tc.err, rec.Code, tc.want)
		}
	}
}
