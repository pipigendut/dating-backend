package services

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/pipigendut/dating-backend/internal/entities"
	"github.com/pipigendut/dating-backend/internal/repository"
	"gorm.io/gorm"
)

// The data export is the user's right of access and portability (UU PDP No.
// 27/2022): everything Swipee holds about the requester, in one file.
//
// Other people appear in it only as what the requester already sees of them:
// a display name and an entity id. Their emails, birthdays, coordinates and
// messages are their own personal data and never part of someone else's
// export; a conversation lists who was in it and how many messages it holds,
// and only the requester's own messages in full.
//
// Left out, as internal: moderation notes and admin records (audit logs,
// who reviewed or resolved what), push and session tokens, payment
// provider payloads, ranking data (impressions, scores of swipes).

// DataExport is everything held about one user.
type DataExport struct {
	GeneratedAt       time.Time                `json:"generated_at"`
	Account           ExportAccount            `json:"account"`
	Profile           ExportProfile            `json:"profile"`
	Photos            []ExportPhoto            `json:"photos"`
	Swipes            []ExportSwipe            `json:"swipes"`
	Matches           []ExportMatch            `json:"matches"`
	Unmatches         []ExportUnmatch          `json:"unmatches"`
	Blocks            []ExportBlock            `json:"blocks"`
	Reports           []ExportReport           `json:"reports"`
	Chats             []ExportConversation     `json:"chats"`
	Groups            []ExportGroup            `json:"groups"`
	Events            ExportEvents             `json:"events"`
	Purchases         ExportPurchases          `json:"purchases"`
	AnnouncementsSeen []ExportAnnouncementView `json:"announcements_seen"`
}

// ExportParty is another user or a group, as the requester sees them.
type ExportParty struct {
	EntityID uuid.UUID `json:"entity_id"`
	// Type is "user" or "group".
	Type string `json:"type"`
	Name string `json:"name"`
}

type ExportAccount struct {
	ID                   uuid.UUID                   `json:"id"`
	EntityID             uuid.UUID                   `json:"entity_id"`
	Email                *string                     `json:"email"`
	Username             string                      `json:"username"`
	CreatedAt            time.Time                   `json:"created_at"`
	Status               entities.UserStatus         `json:"status"`
	LastActiveAt         time.Time                   `json:"last_active_at"`
	ShowActive           bool                        `json:"show_active"`
	ShowInSwipe          bool                        `json:"show_in_swipe"`
	SignInMethods        ExportSignInMethods         `json:"sign_in_methods"`
	Devices              []ExportDevice              `json:"devices"`
	NotificationSettings []ExportNotificationSetting `json:"notification_settings"`
}

type ExportSignInMethods struct {
	HasPassword bool                   `json:"has_password"`
	Providers   []ExportSignInProvider `json:"providers"`
}

type ExportSignInProvider struct {
	Provider string    `json:"provider"`
	Email    string    `json:"email"`
	LinkedAt time.Time `json:"linked_at"`
}

type ExportDevice struct {
	Platform   entities.Platform `json:"platform"`
	Name       string            `json:"name"`
	Model      string            `json:"model"`
	OSVersion  string            `json:"os_version"`
	AppVersion string            `json:"app_version"`
	// UserAgent and LastIP are the browser or app and the network address
	// it last used.
	UserAgent    string     `json:"user_agent"`
	LastIP       string     `json:"last_ip"`
	FirstSeenAt  time.Time  `json:"first_seen_at"`
	LastSignInAt time.Time  `json:"last_sign_in_at"`
	LastSeenAt   time.Time  `json:"last_seen_at"`
	SignedOutAt  *time.Time `json:"signed_out_at"`
}

type ExportNotificationSetting struct {
	Type    string `json:"type"`
	Title   string `json:"title"`
	Enabled bool   `json:"enabled"`
}

type ExportProfile struct {
	Name string `json:"name"`
	// DateOfBirth is YYYY-MM-DD; nil before onboarding sets it.
	DateOfBirth       *string            `json:"date_of_birth"`
	Gender            *string            `json:"gender"`
	HeightCM          int                `json:"height_cm"`
	Bio               string             `json:"bio"`
	RelationshipType  *string            `json:"relationship_type"`
	Interests         []string           `json:"interests"`
	Languages         []string           `json:"languages"`
	InterestedGenders []string           `json:"interested_genders"`
	Location          ExportLocation     `json:"location"`
	Verification      ExportVerification `json:"verification"`
}

type ExportLocation struct {
	City      string   `json:"city"`
	Country   string   `json:"country"`
	Latitude  *float64 `json:"latitude"`
	Longitude *float64 `json:"longitude"`
}

type ExportVerification struct {
	Verified   bool                        `json:"verified"`
	VerifiedAt *time.Time                  `json:"verified_at"`
	Requests   []ExportVerificationRequest `json:"requests"`
}

type ExportVerificationRequest struct {
	ID          uuid.UUID                   `json:"id"`
	Mode        entities.VerificationMode   `json:"mode"`
	Status      entities.VerificationStatus `json:"status"`
	SubmittedAt time.Time                   `json:"submitted_at"`
	DecidedAt   *time.Time                  `json:"decided_at"`
	// Score is the face similarity an automatic check found.
	Score      *float64 `json:"score"`
	ReviewNote string   `json:"review_note"`
	// SelfieURL is a short-lived link to the selfie while it is kept.
	SelfieURL       *string    `json:"selfie_url"`
	SelfieDeletedAt *time.Time `json:"selfie_deleted_at"`
}

type ExportPhoto struct {
	ID uuid.UUID `json:"id"`
	// URL is short-lived for private storage: download the file soon.
	URL     string    `json:"url"`
	IsMain  bool      `json:"is_main"`
	AddedAt time.Time `json:"added_at"`
}

// ExportSwipe is a like, crush or pass the requester sent, as themselves or
// for a group they are in (From).
type ExportSwipe struct {
	Direction entities.SwipeDirection `json:"direction"`
	From      ExportParty             `json:"from"`
	Target    ExportParty             `json:"target"`
	Boosted   bool                    `json:"boosted"`
	At        time.Time               `json:"at"`
}

// ExportMatch is a match of the requester or of a group they are in. An
// ended one is known while its chat is kept after the unmatch.
type ExportMatch struct {
	Via       ExportParty `json:"via"`
	With      ExportParty `json:"with"`
	MatchedAt time.Time   `json:"matched_at"`
	Ended     bool        `json:"ended"`
	EndedAt   *time.Time  `json:"ended_at"`
}

// ExportUnmatch is an unmatch the requester made.
type ExportUnmatch struct {
	From   ExportParty `json:"from"`
	Target ExportParty `json:"target"`
	At     time.Time   `json:"at"`
}

type ExportBlock struct {
	Target ExportParty `json:"target"`
	At     time.Time   `json:"at"`
}

type ExportReport struct {
	ID         uuid.UUID             `json:"id"`
	Reason     entities.ReportReason `json:"reason"`
	Details    string                `json:"details"`
	TargetType string                `json:"target_type"`
	TargetName string                `json:"target_name"`
	Status     entities.ReportStatus `json:"status"`
	EventID    *uuid.UUID            `json:"event_id"`
	ReportedAt time.Time             `json:"reported_at"`
}

// ExportConversation is a chat the requester is or was in: who else was in
// it, how many messages it holds, and the requester's own messages.
type ExportConversation struct {
	ID        uuid.UUID                 `json:"id"`
	Type      entities.ConversationType `json:"type"`
	With      []string                  `json:"with"`
	StartedAt time.Time                 `json:"started_at"`
	EndedAt   *time.Time                `json:"ended_at"`
	EventID   *uuid.UUID                `json:"event_id"`
	// MessageCount is every message kept in the chat, from anyone.
	MessageCount int64           `json:"message_count"`
	YourMessages []ExportMessage `json:"your_messages"`
}

type ExportMessage struct {
	ID        uuid.UUID            `json:"id"`
	Type      entities.MessageType `json:"type"`
	Text      string               `json:"text"`
	MediaURL  *string              `json:"media_url"`
	ReplyToID *uuid.UUID           `json:"reply_to_id"`
	SentAt    time.Time            `json:"sent_at"`
	// RemovedAt is set on a message taken out of the chat that is still kept.
	RemovedAt *time.Time `json:"removed_at"`
}

type ExportGroup struct {
	ID                uuid.UUID           `json:"id"`
	EntityID          uuid.UUID           `json:"entity_id"`
	Name              string              `json:"name"`
	YouCreated        bool                `json:"you_created"`
	YouAreAdmin       bool                `json:"you_are_admin"`
	JoinedAt          time.Time           `json:"joined_at"`
	OtherMembers      []string            `json:"other_members"`
	InvitesYouCreated []ExportGroupInvite `json:"invites_you_created"`
}

type ExportGroupInvite struct {
	CreatedAt time.Time  `json:"created_at"`
	ExpiresAt time.Time  `json:"expires_at"`
	UsedAt    *time.Time `json:"used_at"`
}

type ExportEvents struct {
	Joined          []ExportEventParticipation `json:"joined"`
	Organized       []ExportEventOrganized     `json:"organized"`
	InvitesSent     []ExportEventInvite        `json:"invites_sent"`
	InvitesReceived []ExportEventInvite        `json:"invites_received"`
	// JoinRequests are the requests to join that the user made.
	JoinRequests []ExportEventJoinRequest `json:"join_requests"`
	Likes        []ExportEventLike        `json:"likes"`
	Matches      []ExportEventMatch       `json:"matches"`
	Comments     []ExportEventComment     `json:"comments"`
}

type ExportEventParticipation struct {
	EventID   uuid.UUID  `json:"event_id"`
	Event     string     `json:"event"`
	JoinedAt  time.Time  `json:"joined_at"`
	RemovedAt *time.Time `json:"removed_at"`
	// Rank and LikesReceived are the final ranking, once the event ended.
	Rank          *int `json:"rank"`
	LikesReceived *int `json:"likes_received"`
}

type ExportEventOrganized struct {
	EventID uuid.UUID `json:"event_id"`
	Event   string    `json:"event"`
	Since   time.Time `json:"since"`
}

type ExportEventJoinRequest struct {
	EventID   uuid.UUID                       `json:"event_id"`
	Event     string                          `json:"event"`
	Via       entities.EventJoinRequestVia    `json:"via"`
	Status    entities.EventJoinRequestStatus `json:"status"`
	At        time.Time                       `json:"at"`
	DecidedAt *time.Time                      `json:"decided_at"`
}

type ExportEventInvite struct {
	EventID uuid.UUID `json:"event_id"`
	Event   string    `json:"event"`
	// Other is the invitee (an invite sent) or the inviter (one received).
	Other       *string                    `json:"other"`
	Status      entities.EventInviteStatus `json:"status"`
	At          time.Time                  `json:"at"`
	RespondedAt *time.Time                 `json:"responded_at"`
}

type ExportEventLike struct {
	EventID uuid.UUID   `json:"event_id"`
	Event   string      `json:"event"`
	Liked   ExportParty `json:"liked"`
	At      time.Time   `json:"at"`
}

type ExportEventMatch struct {
	EventID uuid.UUID   `json:"event_id"`
	Event   string      `json:"event"`
	With    ExportParty `json:"with"`
	At      time.Time   `json:"at"`
}

type ExportEventComment struct {
	ID        uuid.UUID   `json:"id"`
	EventID   uuid.UUID   `json:"event_id"`
	Event     string      `json:"event"`
	On        ExportParty `json:"on"`
	ReplyToID *uuid.UUID  `json:"reply_to_id"`
	Text      string      `json:"text"`
	At        time.Time   `json:"at"`
	DeletedAt *time.Time  `json:"deleted_at"`
}

type ExportPurchases struct {
	Subscriptions        []ExportSubscription        `json:"subscriptions"`
	Balances             []ExportBalance             `json:"balances"`
	Orders               []ExportOrder               `json:"orders"`
	PromotionRedemptions []ExportPromotionRedemption `json:"promotion_redemptions"`
	Boosts               []ExportBoost               `json:"boosts"`
}

type ExportSubscription struct {
	Plan      string                      `json:"plan"`
	Source    entities.SubscriptionSource `json:"source"`
	StartedAt time.Time                   `json:"started_at"`
	ExpiresAt time.Time                   `json:"expires_at"`
	Active    bool                        `json:"active"`
}

type ExportBalance struct {
	Item       string     `json:"item"`
	Amount     int        `json:"amount"`
	LastUsedAt *time.Time `json:"last_used_at"`
}

type ExportOrder struct {
	Number     string               `json:"number"`
	Product    string               `json:"product"`
	Kind       entities.ProductKind `json:"kind"`
	Amount     float64              `json:"amount"`
	Currency   string               `json:"currency"`
	Status     entities.OrderStatus `json:"status"`
	Method     string               `json:"method"`
	Platform   entities.Platform    `json:"platform"`
	IsRenewal  bool                 `json:"is_renewal"`
	CreatedAt  time.Time            `json:"created_at"`
	PaidAt     *time.Time           `json:"paid_at"`
	RefundedAt *time.Time           `json:"refunded_at"`
}

type ExportPromotionRedemption struct {
	Promotion string                   `json:"promotion"`
	Code      *string                  `json:"code"`
	Rewards   []entities.GrantedReward `json:"rewards"`
	At        time.Time                `json:"at"`
}

type ExportBoost struct {
	StartedAt time.Time `json:"started_at"`
	ExpiresAt time.Time `json:"expires_at"`
}

type ExportAnnouncementView struct {
	Title  string    `json:"title"`
	SeenAt time.Time `json:"seen_at"`
}

// mediaURLs resolves where a client can load a media file from.
type mediaURLs interface {
	MediaURL(media *entities.Media) string
}

// DataExportService builds a user's data export.
type DataExportService struct {
	db            *gorm.DB
	users         repository.UserRepository
	devices       repository.DeviceRepository
	notifications repository.NotificationRepository
	media         mediaURLs
	now           func() time.Time
}

func NewDataExportService(db *gorm.DB, users repository.UserRepository, devices repository.DeviceRepository, notifications repository.NotificationRepository, media mediaURLs) *DataExportService {
	return &DataExportService{db: db, users: users, devices: devices, notifications: notifications, media: media, now: time.Now}
}

// exportBuild carries what the sections share while one export is built.
type exportBuild struct {
	ctx  context.Context
	db   *gorm.DB
	user *entities.User
	// sides are the entities the user acts as: their own and their groups'.
	sides []uuid.UUID
	// parties caches resolved entities.
	parties map[uuid.UUID]ExportParty
}

// Export collects everything held about the user. A deleted or unknown user
// gives gorm.ErrRecordNotFound.
func (s *DataExportService) Export(ctx context.Context, userID uuid.UUID) (*DataExport, error) {
	user, err := s.users.GetWithRelations(userID)
	if err != nil {
		return nil, err
	}
	b := &exportBuild{ctx: ctx, db: s.db.WithContext(ctx), user: user, parties: map[uuid.UUID]ExportParty{}}
	if err := b.db.Raw(`SELECT ?::uuid UNION SELECT g.entity_id FROM group_members gm JOIN groups g ON g.id = gm.group_id WHERE gm.user_id = ?`,
		user.EntityID, user.ID).Scan(&b.sides).Error; err != nil {
		return nil, err
	}

	out := &DataExport{GeneratedAt: s.now().UTC(), Photos: s.photos(user)}
	if out.Account, err = s.account(b); err != nil {
		return nil, err
	}
	if out.Profile, err = s.profile(b); err != nil {
		return nil, err
	}
	steps := []func(*exportBuild, *DataExport) error{
		s.swipes, s.matches, s.unmatches, s.blocks, s.reports, s.chats, s.groups, s.events, s.purchases, s.announcements,
	}
	for _, step := range steps {
		if err := step(b, out); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// resolve loads what the requester sees of the given entities, once each.
// Deleted users keep their placeholder name; an entity that is gone has none.
func (b *exportBuild) resolve(ids ...uuid.UUID) error {
	var missing []uuid.UUID
	for _, id := range ids {
		if _, ok := b.parties[id]; !ok {
			missing = append(missing, id)
			b.parties[id] = ExportParty{EntityID: id}
		}
	}
	if len(missing) == 0 {
		return nil
	}
	var rows []ExportParty
	if err := b.db.Raw(`
		SELECT e.id AS entity_id, e.type, COALESCE(u.full_name, g.name, '') AS name
		FROM entities e
		LEFT JOIN users u ON u.entity_id = e.id
		LEFT JOIN groups g ON g.entity_id = e.id
		WHERE e.id IN ?`, missing).Scan(&rows).Error; err != nil {
		return err
	}
	for _, r := range rows {
		b.parties[r.EntityID] = r
	}
	return nil
}

func (b *exportBuild) party(id uuid.UUID) ExportParty { return b.parties[id] }

// eventTitles maps events to their titles.
func (b *exportBuild) eventTitles(ids []uuid.UUID) (map[uuid.UUID]string, error) {
	titles := map[uuid.UUID]string{}
	if len(ids) == 0 {
		return titles, nil
	}
	var rows []struct {
		ID    uuid.UUID
		Title string
	}
	if err := b.db.Raw(`SELECT id, title FROM events WHERE id IN ?`, ids).Scan(&rows).Error; err != nil {
		return nil, err
	}
	for _, r := range rows {
		titles[r.ID] = r.Title
	}
	return titles, nil
}

// userNames maps users to their display names.
func (b *exportBuild) userNames(ids []uuid.UUID) (map[uuid.UUID]string, error) {
	names := map[uuid.UUID]string{}
	if len(ids) == 0 {
		return names, nil
	}
	var rows []struct {
		ID       uuid.UUID
		FullName string
	}
	if err := b.db.Raw(`SELECT id, full_name FROM users WHERE id IN ?`, ids).Scan(&rows).Error; err != nil {
		return nil, err
	}
	for _, r := range rows {
		names[r.ID] = r.FullName
	}
	return names, nil
}

func (s *DataExportService) account(b *exportBuild) (ExportAccount, error) {
	u := b.user
	a := ExportAccount{
		ID: u.ID, EntityID: u.EntityID, Email: u.Email, Username: u.Username, CreatedAt: u.CreatedAt, Status: u.Status,
		LastActiveAt: u.LastActiveAt, ShowActive: u.ShowActive, ShowInSwipe: !u.HiddenFromSwipe,
		SignInMethods: ExportSignInMethods{HasPassword: u.PasswordHash != nil && *u.PasswordHash != "", Providers: []ExportSignInProvider{}},
		Devices:       []ExportDevice{}, NotificationSettings: []ExportNotificationSetting{},
	}
	providers, err := s.users.ListProviders(u.ID)
	if err != nil {
		return a, err
	}
	for _, p := range providers {
		a.SignInMethods.Providers = append(a.SignInMethods.Providers, ExportSignInProvider{Provider: p.Provider, Email: p.Email, LinkedAt: p.CreatedAt})
	}
	devices, err := s.devices.ForUser(b.ctx, u.ID)
	if err != nil {
		return a, err
	}
	for _, d := range devices {
		a.Devices = append(a.Devices, ExportDevice{
			Platform: d.Platform, Name: d.DeviceName, Model: d.DeviceModel, OSVersion: d.OSVersion, AppVersion: d.AppVersion,
			UserAgent: d.UserAgent, LastIP: d.LastIP,
			FirstSeenAt: d.CreatedAt, LastSignInAt: d.LastLoginAt, LastSeenAt: d.LastSeenAt, SignedOutAt: d.SignedOutAt,
		})
	}
	settings, err := s.notifications.GetUserSettingsWithMetadata(b.ctx, u.ID)
	if err != nil {
		return a, err
	}
	for _, st := range settings {
		if st.NotificationSetting == nil {
			continue
		}
		a.NotificationSettings = append(a.NotificationSettings, ExportNotificationSetting{
			Type: st.NotificationSetting.Type, Title: st.NotificationSetting.Title, Enabled: st.IsEnable,
		})
	}
	return a, nil
}

func (s *DataExportService) profile(b *exportBuild) (ExportProfile, error) {
	u := b.user
	p := ExportProfile{
		Name: u.FullName, HeightCM: u.HeightCM, Bio: u.Bio,
		Interests: []string{}, Languages: []string{}, InterestedGenders: []string{},
		Location:     ExportLocation{City: u.LocationCity, Country: u.LocationCountry, Latitude: u.Latitude, Longitude: u.Longitude},
		Verification: ExportVerification{Verified: u.VerifiedAt != nil, VerifiedAt: u.VerifiedAt, Requests: []ExportVerificationRequest{}},
	}
	if !u.DateOfBirth.IsZero() {
		dob := u.DateOfBirth.Format(time.DateOnly)
		p.DateOfBirth = &dob
	}
	if u.Gender != nil {
		p.Gender = &u.Gender.Name
	}
	if u.RelationshipType != nil {
		p.RelationshipType = &u.RelationshipType.Name
	}
	for _, i := range u.Interests {
		p.Interests = append(p.Interests, i.Name)
	}
	for _, l := range u.Languages {
		p.Languages = append(p.Languages, l.Name)
	}
	for _, g := range u.InterestedGenders {
		p.InterestedGenders = append(p.InterestedGenders, g.Name)
	}

	var requests []entities.VerificationRequest
	if err := b.db.Preload("SelfieMedia").Where("user_id = ?", u.ID).Order("created_at").Find(&requests).Error; err != nil {
		return p, err
	}
	for _, r := range requests {
		req := ExportVerificationRequest{
			ID: r.ID, Mode: r.Mode, Status: r.Status, SubmittedAt: r.CreatedAt, DecidedAt: r.ReviewedAt,
			Score: r.Score, ReviewNote: r.ReviewNote, SelfieDeletedAt: r.SelfieDeletedAt,
		}
		if url := s.media.MediaURL(r.SelfieMedia); url != "" {
			req.SelfieURL = &url
		}
		p.Verification.Requests = append(p.Verification.Requests, req)
	}
	return p, nil
}

func (s *DataExportService) photos(u *entities.User) []ExportPhoto {
	photos := make([]ExportPhoto, 0, len(u.Photos))
	for _, p := range u.Photos {
		photos = append(photos, ExportPhoto{ID: p.ID, URL: s.media.MediaURL(p.Media), IsMain: p.IsMain, AddedAt: p.CreatedAt})
	}
	return photos
}

func (s *DataExportService) swipes(b *exportBuild, out *DataExport) error {
	var rows []entities.Swipe
	if err := b.db.Where("swiper_entity_id IN ?", b.sides).Order("created_at").Find(&rows).Error; err != nil {
		return err
	}
	ids := make([]uuid.UUID, 0, 2*len(rows))
	for _, r := range rows {
		ids = append(ids, r.SwiperEntityID, r.SwipedEntityID)
	}
	if err := b.resolve(ids...); err != nil {
		return err
	}
	out.Swipes = make([]ExportSwipe, 0, len(rows))
	for _, r := range rows {
		out.Swipes = append(out.Swipes, ExportSwipe{
			Direction: r.Direction, From: b.party(r.SwiperEntityID), Target: b.party(r.SwipedEntityID), Boosted: r.IsBoosted, At: r.CreatedAt,
		})
	}
	return nil
}

func (s *DataExportService) matches(b *exportBuild, out *DataExport) error {
	type side struct {
		Mine, Other uuid.UUID
		MatchedAt   time.Time
		EndedAt     *time.Time
	}
	var rows []side
	if err := b.db.Raw(`
		SELECT CASE WHEN entity1_id IN ? THEN entity1_id ELSE entity2_id END AS mine,
		       CASE WHEN entity1_id IN ? THEN entity2_id ELSE entity1_id END AS other,
		       created_at AS matched_at, NULL::timestamptz AS ended_at
		FROM matches WHERE entity1_id IN ? OR entity2_id IN ?
		UNION ALL
		SELECT CASE WHEN ended_entity1_id IN ? THEN ended_entity1_id ELSE ended_entity2_id END,
		       CASE WHEN ended_entity1_id IN ? THEN ended_entity2_id ELSE ended_entity1_id END,
		       created_at, deleted_at
		FROM conversations WHERE deleted_at IS NOT NULL AND (ended_entity1_id IN ? OR ended_entity2_id IN ?)
		ORDER BY matched_at`,
		b.sides, b.sides, b.sides, b.sides, b.sides, b.sides, b.sides, b.sides).Scan(&rows).Error; err != nil {
		return err
	}
	ids := make([]uuid.UUID, 0, 2*len(rows))
	for _, r := range rows {
		ids = append(ids, r.Mine, r.Other)
	}
	if err := b.resolve(ids...); err != nil {
		return err
	}
	out.Matches = make([]ExportMatch, 0, len(rows))
	for _, r := range rows {
		out.Matches = append(out.Matches, ExportMatch{
			Via: b.party(r.Mine), With: b.party(r.Other), MatchedAt: r.MatchedAt, Ended: r.EndedAt != nil, EndedAt: r.EndedAt,
		})
	}
	return nil
}

func (s *DataExportService) unmatches(b *exportBuild, out *DataExport) error {
	var rows []entities.EntityUnmatch
	if err := b.db.Where("swiper_entity_id IN ?", b.sides).Order("created_at").Find(&rows).Error; err != nil {
		return err
	}
	ids := make([]uuid.UUID, 0, 2*len(rows))
	for _, r := range rows {
		ids = append(ids, r.SwiperEntityID, r.TargetEntityID)
	}
	if err := b.resolve(ids...); err != nil {
		return err
	}
	out.Unmatches = make([]ExportUnmatch, 0, len(rows))
	for _, r := range rows {
		out.Unmatches = append(out.Unmatches, ExportUnmatch{From: b.party(r.SwiperEntityID), Target: b.party(r.TargetEntityID), At: r.CreatedAt})
	}
	return nil
}

func (s *DataExportService) blocks(b *exportBuild, out *DataExport) error {
	var rows []entities.UserBlock
	if err := b.db.Where("blocker_user_id = ?", b.user.ID).Order("created_at").Find(&rows).Error; err != nil {
		return err
	}
	ids := make([]uuid.UUID, 0, len(rows))
	for _, r := range rows {
		ids = append(ids, r.BlockedEntityID)
	}
	if err := b.resolve(ids...); err != nil {
		return err
	}
	out.Blocks = make([]ExportBlock, 0, len(rows))
	for _, r := range rows {
		out.Blocks = append(out.Blocks, ExportBlock{Target: b.party(r.BlockedEntityID), At: r.CreatedAt})
	}
	return nil
}

// reports are the ones the user filed: what they wrote and where it stands,
// not the evidence copied from chats (others' messages) nor how moderators
// handled it.
func (s *DataExportService) reports(b *exportBuild, out *DataExport) error {
	var rows []entities.UserReport
	if err := b.db.Where("reporter_user_id = ?", b.user.ID).Order("created_at").Find(&rows).Error; err != nil {
		return err
	}
	out.Reports = make([]ExportReport, 0, len(rows))
	for _, r := range rows {
		out.Reports = append(out.Reports, ExportReport{
			ID: r.ID, Reason: r.Reason, Details: r.Details, TargetType: r.TargetType, TargetName: r.TargetName,
			Status: r.Status, EventID: r.EventID, ReportedAt: r.CreatedAt,
		})
	}
	return nil
}

// chats are the conversations the user is in, or was in before an unmatch
// ended them, or wrote in.
func (s *DataExportService) chats(b *exportBuild, out *DataExport) error {
	var convs []entities.Conversation
	if err := b.db.Unscoped().
		Where(`id IN (SELECT conversation_id FROM conversation_participants WHERE user_id = ?)
			OR id IN (SELECT conversation_id FROM messages WHERE sender_id = ?)
			OR ended_entity1_id IN ? OR ended_entity2_id IN ?`, b.user.ID, b.user.ID, b.sides, b.sides).
		Order("created_at").Find(&convs).Error; err != nil {
		return err
	}
	out.Chats = make([]ExportConversation, 0, len(convs))
	if len(convs) == 0 {
		return nil
	}
	convIDs := make([]uuid.UUID, len(convs))
	for i, c := range convs {
		convIDs[i] = c.ID
	}

	var counts []struct {
		ConversationID uuid.UUID
		N              int64
	}
	if err := b.db.Raw(`SELECT conversation_id, count(*) AS n FROM messages WHERE conversation_id IN ? GROUP BY conversation_id`, convIDs).
		Scan(&counts).Error; err != nil {
		return err
	}
	countOf := map[uuid.UUID]int64{}
	for _, c := range counts {
		countOf[c.ConversationID] = c.N
	}

	// Who else is in each chat: the participants, or for an ended chat (its
	// participants are gone) the other side of the match.
	var participants []struct {
		ConversationID uuid.UUID
		FullName       string
	}
	if err := b.db.Raw(`
		SELECT cp.conversation_id, u.full_name FROM conversation_participants cp JOIN users u ON u.id = cp.user_id
		WHERE cp.conversation_id IN ? AND cp.user_id <> ? ORDER BY u.full_name`, convIDs, b.user.ID).
		Scan(&participants).Error; err != nil {
		return err
	}
	with := map[uuid.UUID][]string{}
	for _, p := range participants {
		with[p.ConversationID] = append(with[p.ConversationID], p.FullName)
	}
	mine := map[uuid.UUID]bool{}
	for _, id := range b.sides {
		mine[id] = true
	}
	var ended []uuid.UUID
	for _, c := range convs {
		for _, id := range []*uuid.UUID{c.EndedEntity1ID, c.EndedEntity2ID} {
			if id != nil && !mine[*id] {
				ended = append(ended, *id)
			}
		}
	}
	if err := b.resolve(ended...); err != nil {
		return err
	}

	var messages []entities.Message
	if err := b.db.Unscoped().Preload("Media").Where("conversation_id IN ? AND sender_id = ?", convIDs, b.user.ID).
		Order("created_at").Find(&messages).Error; err != nil {
		return err
	}
	ownByConv := map[uuid.UUID][]ExportMessage{}
	for _, m := range messages {
		msg := ExportMessage{ID: m.ID, Type: m.Type, Text: m.Content, ReplyToID: m.ReplyToID, SentAt: m.CreatedAt}
		if url := s.media.MediaURL(m.Media); url != "" {
			msg.MediaURL = &url
		}
		if m.DeletedAt != nil && m.DeletedAt.Valid {
			msg.RemovedAt = &m.DeletedAt.Time
		}
		ownByConv[m.ConversationID] = append(ownByConv[m.ConversationID], msg)
	}

	for _, c := range convs {
		conv := ExportConversation{
			ID: c.ID, Type: c.Type, With: with[c.ID], StartedAt: c.CreatedAt, EventID: c.EventID,
			MessageCount: countOf[c.ID], YourMessages: ownByConv[c.ID],
		}
		if c.DeletedAt != nil && c.DeletedAt.Valid {
			conv.EndedAt = &c.DeletedAt.Time
		}
		if conv.With == nil {
			conv.With = []string{}
			for _, id := range []*uuid.UUID{c.EndedEntity1ID, c.EndedEntity2ID} {
				if id != nil && !mine[*id] {
					conv.With = append(conv.With, b.party(*id).Name)
				}
			}
		}
		if conv.YourMessages == nil {
			conv.YourMessages = []ExportMessage{}
		}
		out.Chats = append(out.Chats, conv)
	}
	return nil
}

func (s *DataExportService) groups(b *exportBuild, out *DataExport) error {
	var memberships []entities.GroupMember
	if err := b.db.Where("user_id = ?", b.user.ID).Order("created_at").Find(&memberships).Error; err != nil {
		return err
	}
	out.Groups = make([]ExportGroup, 0, len(memberships))
	for _, m := range memberships {
		var g entities.Group
		if err := b.db.First(&g, "id = ?", m.GroupID).Error; err != nil {
			return err
		}
		group := ExportGroup{
			ID: g.ID, EntityID: g.EntityID, Name: g.Name, YouCreated: g.CreatedBy == b.user.ID, YouAreAdmin: m.IsAdmin,
			JoinedAt: m.CreatedAt, OtherMembers: []string{}, InvitesYouCreated: []ExportGroupInvite{},
		}
		if err := b.db.Raw(`SELECT u.full_name FROM group_members gm JOIN users u ON u.id = gm.user_id
			WHERE gm.group_id = ? AND gm.user_id <> ? ORDER BY gm.created_at`, g.ID, b.user.ID).
			Scan(&group.OtherMembers).Error; err != nil {
			return err
		}
		var invites []entities.GroupInvite
		if err := b.db.Where("group_id = ? AND inviter_id = ?", g.ID, b.user.ID).Order("created_at").Find(&invites).Error; err != nil {
			return err
		}
		for _, inv := range invites {
			group.InvitesYouCreated = append(group.InvitesYouCreated, ExportGroupInvite{CreatedAt: inv.CreatedAt, ExpiresAt: inv.ExpiresAt, UsedAt: inv.UsedAt})
		}
		out.Groups = append(out.Groups, group)
	}
	return nil
}

func (s *DataExportService) events(b *exportBuild, out *DataExport) error {
	me, myEntity := b.user.ID, b.user.EntityID
	var (
		joined    []entities.EventParticipant
		results   []entities.EventResult
		organized []entities.EventOrganizer
		sent      []entities.EventInvite
		received  []entities.EventInvite
		requests  []entities.EventJoinRequest
		likes     []entities.EventLike
		matches   []entities.EventMatch
		comments  []entities.EventComment
	)
	queries := []*gorm.DB{
		b.db.Where("entity_id = ?", myEntity).Order("joined_at").Find(&joined),
		b.db.Where("entity_id = ?", myEntity).Find(&results),
		b.db.Where("user_id = ?", me).Order("created_at").Find(&organized),
		b.db.Where("inviter_user_id = ?", me).Order("created_at").Find(&sent),
		b.db.Where("invitee_user_id = ?", me).Order("created_at").Find(&received),
		b.db.Where("user_id = ?", me).Order("created_at").Find(&requests),
		b.db.Where("liker_entity_id = ?", myEntity).Order("created_at").Find(&likes),
		b.db.Where("entity1_id = ? OR entity2_id = ?", myEntity, myEntity).Order("created_at").Find(&matches),
		b.db.Where("author_user_id = ?", me).Order("created_at").Find(&comments),
	}
	for _, q := range queries {
		if q.Error != nil {
			return q.Error
		}
	}

	var eventIDs, entityIDs, userIDs []uuid.UUID
	for _, p := range joined {
		eventIDs = append(eventIDs, p.EventID)
	}
	for _, o := range organized {
		eventIDs = append(eventIDs, o.EventID)
	}
	for _, q := range requests {
		eventIDs = append(eventIDs, q.EventID)
	}
	for _, list := range [][]entities.EventInvite{sent, received} {
		for _, i := range list {
			eventIDs = append(eventIDs, i.EventID)
			for _, id := range []*uuid.UUID{i.InviterUserID, &i.InviteeUserID} {
				if id != nil && *id != me {
					userIDs = append(userIDs, *id)
				}
			}
		}
	}
	for _, l := range likes {
		eventIDs, entityIDs = append(eventIDs, l.EventID), append(entityIDs, l.LikedEntityID)
	}
	for _, m := range matches {
		eventIDs, entityIDs = append(eventIDs, m.EventID), append(entityIDs, m.Entity1ID, m.Entity2ID)
	}
	for _, c := range comments {
		eventIDs, entityIDs = append(eventIDs, c.EventID), append(entityIDs, c.TargetEntityID)
	}
	titles, err := b.eventTitles(eventIDs)
	if err != nil {
		return err
	}
	names, err := b.userNames(userIDs)
	if err != nil {
		return err
	}
	if err := b.resolve(entityIDs...); err != nil {
		return err
	}

	ranked := map[uuid.UUID]entities.EventResult{}
	for _, r := range results {
		ranked[r.EventID] = r
	}
	ev := ExportEvents{
		Joined: []ExportEventParticipation{}, Organized: []ExportEventOrganized{}, InvitesSent: []ExportEventInvite{},
		InvitesReceived: []ExportEventInvite{}, JoinRequests: []ExportEventJoinRequest{}, Likes: []ExportEventLike{}, Matches: []ExportEventMatch{}, Comments: []ExportEventComment{},
	}
	for _, p := range joined {
		row := ExportEventParticipation{EventID: p.EventID, Event: titles[p.EventID], JoinedAt: p.JoinedAt, RemovedAt: p.RemovedAt}
		if r, ok := ranked[p.EventID]; ok {
			row.Rank, row.LikesReceived = &r.Rank, &r.Likes
		}
		ev.Joined = append(ev.Joined, row)
	}
	for _, o := range organized {
		ev.Organized = append(ev.Organized, ExportEventOrganized{EventID: o.EventID, Event: titles[o.EventID], Since: o.CreatedAt})
	}
	nameOf := func(ids ...*uuid.UUID) *string {
		for _, id := range ids {
			if id != nil && *id != me {
				n := names[*id]
				return &n
			}
		}
		return nil
	}
	for _, i := range sent {
		ev.InvitesSent = append(ev.InvitesSent, ExportEventInvite{
			EventID: i.EventID, Event: titles[i.EventID], Other: nameOf(&i.InviteeUserID),
			Status: i.Status, At: i.CreatedAt, RespondedAt: i.RespondedAt,
		})
	}
	for _, i := range received {
		ev.InvitesReceived = append(ev.InvitesReceived, ExportEventInvite{
			EventID: i.EventID, Event: titles[i.EventID], Other: nameOf(i.InviterUserID),
			Status: i.Status, At: i.CreatedAt, RespondedAt: i.RespondedAt,
		})
	}
	for _, q := range requests {
		ev.JoinRequests = append(ev.JoinRequests, ExportEventJoinRequest{
			EventID: q.EventID, Event: titles[q.EventID], Via: q.Via, Status: q.Status, At: q.CreatedAt, DecidedAt: q.DecidedAt,
		})
	}
	for _, l := range likes {
		ev.Likes = append(ev.Likes, ExportEventLike{EventID: l.EventID, Event: titles[l.EventID], Liked: b.party(l.LikedEntityID), At: l.CreatedAt})
	}
	for _, m := range matches {
		other := m.Entity1ID
		if other == myEntity {
			other = m.Entity2ID
		}
		ev.Matches = append(ev.Matches, ExportEventMatch{EventID: m.EventID, Event: titles[m.EventID], With: b.party(other), At: m.CreatedAt})
	}
	for _, c := range comments {
		ev.Comments = append(ev.Comments, ExportEventComment{
			ID: c.ID, EventID: c.EventID, Event: titles[c.EventID], On: b.party(c.TargetEntityID), ReplyToID: c.ParentID,
			Text: c.Body, At: c.CreatedAt, DeletedAt: c.DeletedAt,
		})
	}
	out.Events = ev
	return nil
}

func (s *DataExportService) purchases(b *exportBuild, out *DataExport) error {
	me := b.user.ID
	// Raw scans leave a list nil when nothing matches: start them empty.
	p := ExportPurchases{Subscriptions: []ExportSubscription{}, Balances: []ExportBalance{}, Boosts: []ExportBoost{}}
	if err := b.db.Raw(`
		SELECT COALESCE(sp.name, '') AS plan, us.source, us.started_at, us.expired_at AS expires_at,
		       (us.is_active AND us.deleted_at IS NULL AND us.expired_at > NOW()) AS active
		FROM user_subscriptions us LEFT JOIN subscription_plans sp ON sp.id = us.plan_id
		WHERE us.user_id = ? ORDER BY us.started_at`, me).Scan(&p.Subscriptions).Error; err != nil {
		return err
	}
	if err := b.db.Raw(`SELECT item_type AS item, amount, last_used_at FROM user_consumables WHERE user_id = ? ORDER BY item_type`, me).
		Scan(&p.Balances).Error; err != nil {
		return err
	}

	var orders []entities.Order
	if err := b.db.Preload("Method").Where("user_id = ?", me).Order("created_at").Find(&orders).Error; err != nil {
		return err
	}
	p.Orders = make([]ExportOrder, 0, len(orders))
	for _, o := range orders {
		row := ExportOrder{
			Number: o.Number, Product: o.Product.Name, Kind: o.Product.Kind, Amount: o.Amount, Currency: o.Currency,
			Status: o.Status, Platform: o.Platform, IsRenewal: o.IsRenewal, CreatedAt: o.CreatedAt, PaidAt: o.PaidAt, RefundedAt: o.RefundedAt,
		}
		if o.Method != nil {
			row.Method = o.Method.Name
		}
		p.Orders = append(p.Orders, row)
	}

	var redemptions []struct {
		entities.PromotionRedemption
		PromotionName string
		Code          *string
	}
	if err := b.db.Table("promotion_redemptions pr").
		Select("pr.*, p.name AS promotion_name, pc.code").
		Joins("JOIN promotions p ON p.id = pr.promotion_id").
		Joins("LEFT JOIN promo_codes pc ON pc.id = pr.promo_code_id").
		Where("pr.user_id = ?", me).Order("pr.created_at").Find(&redemptions).Error; err != nil {
		return err
	}
	p.PromotionRedemptions = make([]ExportPromotionRedemption, 0, len(redemptions))
	for _, r := range redemptions {
		p.PromotionRedemptions = append(p.PromotionRedemptions, ExportPromotionRedemption{
			Promotion: r.PromotionName, Code: r.Code, Rewards: r.Rewards, At: r.CreatedAt,
		})
	}

	if err := b.db.Raw(`SELECT started_at, expires_at FROM entity_boosts WHERE entity_id = ? ORDER BY started_at`, b.user.EntityID).
		Scan(&p.Boosts).Error; err != nil {
		return err
	}
	out.Purchases = p
	return nil
}

func (s *DataExportService) announcements(b *exportBuild, out *DataExport) error {
	out.AnnouncementsSeen = []ExportAnnouncementView{}
	return b.db.Raw(`SELECT a.title, v.seen_at FROM announcement_views v JOIN announcements a ON a.id = v.announcement_id
		WHERE v.user_id = ? ORDER BY v.seen_at`, b.user.ID).Scan(&out.AnnouncementsSeen).Error
}
