// Package adminhandler serves the admin dashboard API under /api/admin.
package adminhandler

import (
	"errors"
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	base "github.com/pipigendut/dating-backend/internal/delivery/http/dto"
	admindto "github.com/pipigendut/dating-backend/internal/delivery/http/dto/admin"
	"github.com/pipigendut/dating-backend/internal/delivery/http/middleware"
	"github.com/pipigendut/dating-backend/internal/repository"
	"github.com/pipigendut/dating-backend/internal/services"
	adminsvc "github.com/pipigendut/dating-backend/internal/services/admin"
)

// Services are the admin services the handlers use.
type Services struct {
	Auth          *adminsvc.AuthService
	Accounts      *adminsvc.AccountService
	Users         *adminsvc.UserService
	Verifications *adminsvc.VerificationService
	Reports       *adminsvc.ReportService
	Events        *adminsvc.EventService
	Media         *adminsvc.MediaService
	Configs       *adminsvc.ConfigService
	Catalog       *adminsvc.CatalogService
	Payments      *adminsvc.PaymentService
	Promotions    *adminsvc.PromotionService
	Announcements *adminsvc.AnnouncementService
	Stats         *adminsvc.StatsService
	Auditor       *adminsvc.Auditor
}

// Handler serves every admin endpoint.
type Handler struct {
	svc Services
}

func New(svc Services) *Handler {
	return &Handler{svc: svc}
}

// actor builds the Actor of the request for services and the audit log.
func actor(c *gin.Context) adminsvc.Actor {
	return adminsvc.Actor{Principal: middleware.AdminPrincipal(c), IP: c.ClientIP()}
}

// fail answers with the status that fits err. Messages of known errors are
// meant for the dashboard user; anything else is an internal error.
func fail(c *gin.Context, err error) {
	status, message := http.StatusInternalServerError, "Something went wrong"
	switch {
	case errors.Is(err, adminsvc.ErrValidation), errors.Is(err, services.ErrInvalidVerification),
		errors.Is(err, services.ErrInvalidMedia), errors.Is(err, services.ErrUnknownMediaPurpose):
		status, message = http.StatusBadRequest, err.Error()
	case errors.Is(err, adminsvc.ErrInvalidCredentials), errors.Is(err, adminsvc.ErrInvalidRefreshToken),
		errors.Is(err, adminsvc.ErrUnauthenticated), errors.Is(err, adminsvc.ErrAccountInactive),
		errors.Is(err, adminsvc.ErrInvalidMFAToken), errors.Is(err, adminsvc.ErrInvalidMFACode):
		status, message = http.StatusUnauthorized, err.Error()
	case errors.Is(err, adminsvc.ErrAccountLocked):
		status, message = http.StatusTooManyRequests, err.Error()
	case errors.Is(err, adminsvc.ErrForbidden), errors.Is(err, services.ErrMediaForbidden):
		status, message = http.StatusForbidden, err.Error()
	case errors.Is(err, adminsvc.ErrNotFound), errors.Is(err, services.ErrVerificationNotFound), errors.Is(err, services.ErrMediaNotFound):
		status, message = http.StatusNotFound, err.Error()
	case errors.Is(err, adminsvc.ErrConflict), errors.Is(err, services.ErrVerificationNotPending), errors.Is(err, services.ErrMediaNotReady),
		errors.Is(err, services.ErrVerificationSelfiePending), errors.Is(err, services.ErrVerificationSelfieDeleted):
		status, message = http.StatusConflict, err.Error()
	case errors.Is(err, services.ErrMediaTooLarge):
		status, message = http.StatusRequestEntityTooLarge, err.Error()
	case errors.Is(err, services.ErrUnsupportedMediaType):
		status, message = http.StatusUnsupportedMediaType, err.Error()
	case errors.Is(err, services.ErrStorageNotConfigured):
		status, message = http.StatusServiceUnavailable, err.Error()
	}
	if status == http.StatusInternalServerError {
		_ = c.Error(err) // logged by gin
	}
	base.Error(c, status, message, nil)
}

// bind decodes the JSON body, answering 400 when it does not fit.
func bind(c *gin.Context, dst any) bool {
	if err := c.ShouldBindJSON(dst); err != nil {
		base.Error(c, http.StatusBadRequest, "Invalid request body", err.Error())
		return false
	}
	return true
}

// pathID parses a UUID path parameter, answering 400 when it is malformed.
func pathID(c *gin.Context, name string) (uuid.UUID, bool) {
	id, err := uuid.Parse(c.Param(name))
	if err != nil {
		base.Error(c, http.StatusBadRequest, "Invalid "+name, nil)
		return uuid.Nil, false
	}
	return id, true
}

// page reads ?page= and ?page_size=.
func page(c *gin.Context) repository.Page {
	n, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
	size, _ := strconv.Atoi(c.DefaultQuery("page_size", strconv.Itoa(repository.DefaultPageSize)))
	return repository.Page{Number: n, Size: size}.Normalize()
}

// optionalBool reads a "true"/"false" query parameter; anything else is unset.
func optionalBool(c *gin.Context, name string) *bool {
	switch c.Query(name) {
	case "true":
		v := true
		return &v
	case "false":
		v := false
		return &v
	}
	return nil
}

func paginated[T any](items []T, p repository.Page, total int64) admindto.Paginated[T] {
	if items == nil {
		items = []T{}
	}
	return admindto.Paginated[T]{Items: items, Page: p.Number, PageSize: p.Size, Total: total}
}

func mapEach[S, T any](in []S, f func(*S) T) []T {
	out := make([]T, 0, len(in))
	for i := range in {
		out = append(out, f(&in[i]))
	}
	return out
}
