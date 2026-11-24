package bootstrap

import (
	handlerv1 "github.com/pipigendut/dating-backend/internal/delivery/http/handler/mobile/v1"
	v1 "github.com/pipigendut/dating-backend/router/mobile/v1"
)

// initHandlersV1 initializes all version 1 HTTP handlers
func initHandlersV1(infra *Infrastructure, repos *Repositories, svcs *Services) *v1.Handlers {
	return &v1.Handlers{
		User:         handlerv1.NewUserHandler(svcs.User, svcs.Media, svcs.Verify, svcs.Entity),
		Auth:         handlerv1.NewAuthHandler(svcs.Auth, svcs.Media),
		Master:       handlerv1.NewMasterHandler(svcs.Master, svcs.Ad),
		Monetization: handlerv1.NewMonetizationHandler(svcs.Subscription, repos.User, svcs.Media),
		Swipe:        handlerv1.NewSwipeHandler(svcs.Swipe, svcs.Media),
		Chat:         handlerv1.NewChatHandler(svcs.Chat, svcs.Swipe, svcs.Media),
		Gif:          handlerv1.NewGifHandler(svcs.Gif, svcs.Chat),
		Admin:        handlerv1.NewAdminHandler(infra.DB, svcs.Config, svcs.Admin, repos.User, svcs.Media),
		Entity:       handlerv1.NewEntityHandler(svcs.Entity, svcs.Media),
		Group:        handlerv1.NewGroupHandler(svcs.Group, svcs.Media),
		Device:       handlerv1.NewDeviceHandler(repos.Device, repos.Notification),
		Media:        handlerv1.NewMediaHandler(svcs.Media),
		Notification: handlerv1.NewNotificationHandler(svcs.NotificationConfig),
	}
}
