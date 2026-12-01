package v1

import (
	"context"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	base "github.com/pipigendut/dating-backend/internal/delivery/http/dto"
	dtov1 "github.com/pipigendut/dating-backend/internal/delivery/http/dto/mobile/v1"
	"github.com/pipigendut/dating-backend/internal/invitecode"
	"github.com/pipigendut/dating-backend/internal/repository"
	"github.com/pipigendut/dating-backend/internal/services"
)

// The Events screen (its sections, filtered and paged) and invite codes.

func (h *EventHandler) listPage(page *services.EventPage, number, size int) dtov1.EventListPage {
	out := dtov1.EventListPage{Items: make([]dtov1.EventListItem, 0, len(page.Rows)), Page: number, PageSize: size, Total: page.Total}
	for i := range page.Rows {
		r := &page.Rows[i]
		item := dtov1.EventListItem{
			Event: h.summary(&r.Event), ParticipantCount: r.ParticipantCount, Organizer: r.Organizer,
			InviteID: r.InviteID, InviteExpiresAt: r.InviteExpiresAt,
		}
		if st, ok := page.Requests[r.Event.ID]; ok {
			item.MyRequest = requestState(&st)
		}
		out.Items = append(out.Items, item)
	}
	return out
}

// EventsOverview godoc
// @Summary  The Events screen: the first 3 of your events, invitations and public events, with their totals
// @Description Each event is in one section only: yours (taking part or organizing), else an invitation, else public. Happening now first, then the soonest.
// @Tags     events
// @Security BearerAuth
// @Success  200 {object} base.BaseResponse{data=dtov1.EventsOverviewResponse}
// @Router   /events [get]
func (h *EventHandler) EventsOverview(c *gin.Context) {
	userID := c.MustGet("userID").(uuid.UUID)
	o, err := h.events.Overview(c.Request.Context(), userID)
	if err != nil {
		eventError(c, err)
		return
	}
	n := services.OverviewSize
	base.OK(c, dtov1.EventsOverviewResponse{
		Mine: h.listPage(&o.Mine, 1, n), Invitations: h.listPage(&o.Invitations, 1, n), Public: h.listPage(&o.Public, 1, n),
		PastTotal: o.PastTotal,
	})
}

// ListEvents godoc
// @Summary  One section of Events, filtered and paged ("See all")
// @Tags     events
// @Security BearerAuth
// @Param    section    query string true  "mine, invitations, public or past"
// @Param    q          query string false "Part of the title, venue or city"
// @Param    when       query string false "now, today, week or month (empty: any time)"
// @Param    city       query string false "A city from GET /events/cities"
// @Param    places_left query bool  false "Only events that are not full"
// @Param    role       query string false "mine only: organizer or participant"
// @Param    day_end    query string false "When your today ends (RFC 3339), for when=today"
// @Param    page       query int    false "Page (from 1)"
// @Param    page_size  query int    false "Page size (default 20)"
// @Success  200 {object} base.BaseResponse{data=dtov1.EventListPage}
// @Failure  400 {object} base.BaseResponse "Unknown section, when or role"
// @Router   /events/list [get]
func (h *EventHandler) ListEvents(c *gin.Context) {
	userID := c.MustGet("userID").(uuid.UUID)
	section := repository.EventSection(c.Query("section"))
	switch section {
	case repository.EventSectionMine, repository.EventSectionInvitations, repository.EventSectionPublic, repository.EventSectionPast:
	default:
		base.Error(c, http.StatusBadRequest, "section is mine, invitations, public or past", nil)
		return
	}
	when := repository.EventWhen(c.Query("when"))
	switch when {
	case repository.EventWhenAny, repository.EventWhenNow, repository.EventWhenToday, repository.EventWhenWeek, repository.EventWhenMonth:
	default:
		base.Error(c, http.StatusBadRequest, "when is now, today, week or month", nil)
		return
	}
	var organizer *bool
	switch c.Query("role") {
	case "":
	case "organizer", "participant":
		v := c.Query("role") == "organizer"
		organizer = &v
	default:
		base.Error(c, http.StatusBadRequest, "role is organizer or participant", nil)
		return
	}
	var dayEnd time.Time
	if s := c.Query("day_end"); s != "" {
		dayEnd, _ = time.Parse(time.RFC3339, s)
	}
	size := repository.DefaultPageSize
	if c.Query("page_size") != "" {
		size = pageOf(c).Size
	}
	page := repository.Page{Number: pageOf(c).Number, Size: size}.Normalize()
	out, err := h.events.ListEvents(c.Request.Context(), userID, services.EventListQuery{
		Section: section, Q: c.Query("q"), When: when, City: c.Query("city"),
		PlacesLeft: c.Query("places_left") == "true", Organizer: organizer, DayEnd: dayEnd, Page: page,
	})
	if err != nil {
		eventError(c, err)
		return
	}
	base.OK(c, h.listPage(out, page.Number, page.Size))
}

// EventCities godoc
// @Summary  The cities of the events you can find, A to Z (for the City filter)
// @Tags     events
// @Security BearerAuth
// @Success  200 {object} base.BaseResponse{data=[]string}
// @Router   /events/cities [get]
func (h *EventHandler) EventCities(c *gin.Context) {
	userID := c.MustGet("userID").(uuid.UUID)
	cities, err := h.events.EventCities(c.Request.Context(), userID)
	if err != nil {
		eventError(c, err)
		return
	}
	base.OK(c, cities)
}

// GetInviteCode godoc
// @Summary  The event's invite code (made on first use), for its organizers
// @Description Whoever types it in the app (Events → Join with a code) can request to join; the organizers approve.
// @Tags     events
// @Security BearerAuth
// @Param    id path string true "Event ID"
// @Success  200 {object} base.BaseResponse{data=dtov1.EventInviteCodeResponse}
// @Router   /events/{id}/invite-code [get]
func (h *EventHandler) GetInviteCode(c *gin.Context) {
	h.inviteCode(c, h.events.InviteCode)
}

// NewInviteCode godoc
// @Summary  Replace the event's invite code; the old one stops working
// @Tags     events
// @Security BearerAuth
// @Param    id path string true "Event ID"
// @Success  200 {object} base.BaseResponse{data=dtov1.EventInviteCodeResponse}
// @Router   /events/{id}/invite-code [post]
func (h *EventHandler) NewInviteCode(c *gin.Context) {
	h.inviteCode(c, h.events.NewInviteCode)
}

func (h *EventHandler) inviteCode(c *gin.Context, get func(ctx context.Context, organizerID, eventID uuid.UUID) (string, error)) {
	userID := c.MustGet("userID").(uuid.UUID)
	id, ok := pathUUID(c, "id")
	if !ok {
		return
	}
	code, err := get(c.Request.Context(), userID, id)
	if err != nil {
		eventError(c, err)
		return
	}
	base.OK(c, dtov1.EventInviteCodeResponse{Code: invitecode.Format(code)})
}

// PreviewInviteCode godoc
// @Summary  The event an invite code leads to, as you see it (a visitor if you are not in it)
// @Tags     events
// @Security BearerAuth
// @Param    code path string true "Invite code (any case, dash optional)"
// @Success  200 {object} base.BaseResponse{data=dtov1.EventResponse}
// @Failure  404 {object} base.BaseResponse "No event has this code"
// @Router   /event-codes/{code} [get]
func (h *EventHandler) PreviewInviteCode(c *gin.Context) {
	userID := c.MustGet("userID").(uuid.UUID)
	view, err := h.events.PreviewInviteCode(c.Request.Context(), userID, strings.TrimSpace(c.Param("code")))
	if err != nil {
		eventError(c, err)
		return
	}
	base.OK(c, h.eventResponse(view))
}

// RequestByInviteCode godoc
// @Summary  Ask to join the event an invite code leads to; its organizers approve or reject
// @Tags     events
// @Security BearerAuth
// @Param    code path string true "Invite code"
// @Success  200 {object} base.BaseResponse{data=dtov1.JoinRequestStateDTO}
// @Failure  409 {object} base.BaseResponse "Already in, invited or asked; or errors.code request_cooldown with errors.retry_at"
// @Router   /event-codes/{code}/request [post]
func (h *EventHandler) RequestByInviteCode(c *gin.Context) {
	userID := c.MustGet("userID").(uuid.UUID)
	request, err := h.events.RequestByInviteCode(c.Request.Context(), userID, strings.TrimSpace(c.Param("code")))
	if err != nil {
		eventError(c, err)
		return
	}
	base.OK(c, dtov1.JoinRequestStateDTO{Status: string(request.Status)})
}
