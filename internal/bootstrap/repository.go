package bootstrap

import (
	"github.com/pipigendut/dating-backend/internal/providers/identity"
	"github.com/pipigendut/dating-backend/internal/repository"
	"github.com/pipigendut/dating-backend/internal/repository/impl"
)

// Repositories holds all repository instances
type Repositories struct {
	User         repository.UserRepository
	Session      repository.SessionRepository
	EmailCode    repository.EmailCodeRepository
	Master       repository.MasterRepository
	Job          repository.JobRepository
	Swipe        repository.SwipeRepository
	Subscription repository.SubscriptionRepository
	Redis        repository.RedisRepository
	// SignInNonce keeps the nonces Sign in with Apple requests carry.
	SignInNonce  identity.NonceStore
	Entity       repository.EntityRepository
	Group        repository.GroupRepository
	Device       repository.DeviceRepository
	Notification repository.NotificationRepository
	Announcement repository.AnnouncementRepository
	Config       repository.ConfigRepository
	Chat         repository.ChatRepository
	Presence     repository.PresenceRepository
	Media        repository.MediaRepository
	Verification repository.VerificationRepository
	Block        repository.BlockRepository
	Report       repository.ReportRepository
	Event        repository.EventRepository

	// Admin dashboard
	Admin      repository.AdminRepository
	Role       repository.RoleRepository
	Audit      repository.AuditRepository
	Backoffice repository.BackofficeRepository
	Catalog    repository.CatalogRepository
	Promotion  repository.PromotionRepository
}

// initRepositories initializes all repository implementations
func initRepositories(infra *Infrastructure) *Repositories {
	return &Repositories{
		User:         impl.NewUserRepo(infra.DB),
		Session:      impl.NewSessionRepo(infra.DB),
		EmailCode:    impl.NewEmailCodeRepository(infra.DB),
		Master:       impl.NewMasterRepository(infra.DB),
		Job:          impl.NewJobRepository(infra.DB),
		Swipe:        impl.NewSwipeRepository(infra.DB),
		Subscription: impl.NewSubscriptionRepository(infra.DB),
		Redis:        impl.NewRedisRepository(infra.Redis),
		SignInNonce:  impl.NewNonceRepository(infra.Redis),
		Entity:       impl.NewEntityRepository(infra.DB),
		Block:        impl.NewBlockRepository(infra.DB),
		Report:       impl.NewReportRepository(infra.DB),
		Event:        impl.NewEventRepository(infra.DB),
		Group:        impl.NewGroupRepository(infra.DB),
		Device:       impl.NewDeviceRepository(infra.DB),
		Notification: impl.NewNotificationRepository(infra.DB),
		Announcement: impl.NewAnnouncementRepository(infra.DB),
		Config:       impl.NewConfigRepository(infra.DB),
		Chat:         impl.NewChatRepository(infra.DB),
		Presence:     impl.NewPresenceRepository(infra.DB),
		Media:        impl.NewMediaRepository(infra.DB),
		Verification: impl.NewVerificationRepository(infra.DB),
		Admin:        impl.NewAdminRepository(infra.DB),
		Role:         impl.NewRoleRepository(infra.DB),
		Audit:        impl.NewAuditRepository(infra.DB),
		Backoffice:   impl.NewBackofficeRepository(infra.DB),
		Catalog:      impl.NewCatalogRepository(infra.DB),
		Promotion:    impl.NewPromotionRepository(infra.DB),
	}
}
