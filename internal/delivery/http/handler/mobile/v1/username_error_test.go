package v1

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/pipigendut/dating-backend/internal/services"
	"github.com/pipigendut/dating-backend/internal/username"
)

// The app tells refused usernames apart by errors.code.
func TestUsernameErrorsHaveCodes(t *testing.T) {
	gin.SetMode(gin.TestMode)
	next := time.Date(2026, 12, 30, 0, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		err    error
		status int
		code   string
	}{
		{username.ErrInvalid, http.StatusBadRequest, "username_invalid"},
		{services.ErrUsernameTaken, http.StatusConflict, "username_taken"},
		{&services.UsernameTooSoonError{Next: next}, http.StatusConflict, "username_too_soon"},
	} {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		if !usernameError(c, tc.err) {
			t.Fatalf("%v not answered", tc.err)
		}
		var body struct {
			Errors struct {
				Code         string     `json:"code"`
				NextChangeAt *time.Time `json:"next_change_at"`
			} `json:"errors"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
			t.Fatal(err)
		}
		if w.Code != tc.status || body.Errors.Code != tc.code {
			t.Errorf("%v: %d %q, want %d %q", tc.err, w.Code, body.Errors.Code, tc.status, tc.code)
		}
		if tc.code == "username_too_soon" && (body.Errors.NextChangeAt == nil || !body.Errors.NextChangeAt.Equal(next)) {
			t.Errorf("too soon without next_change_at: %s", w.Body.String())
		}
	}
	if usernameError(nil, errors.New("something else")) {
		t.Fatal("an unrelated error was answered as a username one")
	}
}
