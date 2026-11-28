package bootstrap

import (
	handlerv1 "github.com/pipigendut/dating-backend/internal/delivery/http/handler/mobile/v1"
	v1 "github.com/pipigendut/dating-backend/router/mobile/v1"
)

// initHandlersV1 initializes all version 1 HTTP handlers
func initHandlersV1(infra *Infrastructure, repos *Repositories, svcs *Services) *v1.Handlers {
	return &v1.Handlers{
		User:         handlerv1.NewUserHandler(svcs.User, svcs.Media, svcs.Verify, svcs.Entity, svcs.Block),
		Auth:         handlerv1.NewAuthHandler(svcs.Auth, svcs.Media),
		Master:       handlerv1.NewMasterHandler(svcs.Master),
		Monetization: handlerv1.NewMonetizationHandler(svcs.Subscription),
		Payment:      handlerv1.NewPaymentHandler(svcs.Payments, svcs.Media),
		Swipe:        handlerv1.NewSwipeHandler(svcs.Swipe, svcs.Media),
		Chat:         handlerv1.NewChatHandler(svcs.Chat, svcs.Presence, svcs.Swipe, svcs.Media),
		Gif:          handlerv1.NewGifHandler(svcs.Gif, svcs.Chat),
		Entity:       handlerv1.NewEntityHandler(svcs.Entity, svcs.Media, svcs.Block),
		Group:        handlerv1.NewGroupHandler(svcs.Group, svcs.Media),
		Device:       handlerv1.NewDeviceHandler(repos.Device),
		Media:        handlerv1.NewMediaHandler(svcs.Media),
		Notification: handlerv1.NewNotificationHandler(svcs.NotificationConfig),
		Presence:     handlerv1.NewPresenceHandler(svcs.Presence),
		Promotion:    handlerv1.NewPromotionHandler(svcs.Promotion),
		Announcement: handlerv1.NewAnnouncementHandler(svcs.Announcement, svcs.Media),
		Block:        handlerv1.NewBlockHandler(svcs.Block, svcs.Media),
		Report:       handlerv1.NewReportHandler(svcs.Report, svcs.Media),
		Event:        handlerv1.NewEventHandler(svcs.Event, svcs.Media),
		Page:         handlerv1.NewPageHandler(svcs.Config),
	}
}
