// Package rbac defines the permissions of the admin dashboard.
//
// Permissions are fixed in code: each one guards specific endpoints, so adding
// one only makes sense together with the code it protects. Which roles hold
// which permissions is data (the role_permissions table) and is edited from the
// dashboard. A role flagged is_super holds every permission, including ones
// added later, without listing them.
package rbac

// Permission is a dot-separated "<resource>.<action>" key.
type Permission string

const (
	DashboardView Permission = "dashboard.view"

	UsersView   Permission = "users.view"
	UsersManage Permission = "users.manage" // ban and unban, sign out a device
	UsersGrant  Permission = "users.grant"  // give subscriptions, boosts and crushes

	VerificationsView   Permission = "verifications.view"
	VerificationsReview Permission = "verifications.review"

	ReportsView   Permission = "reports.view"
	ReportsManage Permission = "reports.manage" // dismiss reports, or act on them (banning also needs users.manage)

	MediaView   Permission = "media.view"
	MediaDelete Permission = "media.delete"

	ConfigsView   Permission = "configs.view"
	ConfigsManage Permission = "configs.manage"

	SubscriptionsView   Permission = "subscriptions.view"
	SubscriptionsManage Permission = "subscriptions.manage" // plans and the products that sell them

	PaymentsView   Permission = "payments.view"
	PaymentsManage Permission = "payments.manage" // switch providers and payment methods

	PromotionsView   Permission = "promotions.view"
	PromotionsManage Permission = "promotions.manage" // create and edit promotions and their codes

	EventsView   Permission = "events.view"
	EventsManage Permission = "events.manage" // create and run events, assign organizers

	AnnouncementsView   Permission = "announcements.view"
	AnnouncementsManage Permission = "announcements.manage" // create, edit and delete announcements

	AdminsView   Permission = "admins.view"
	AdminsManage Permission = "admins.manage"

	RolesView   Permission = "roles.view"
	RolesManage Permission = "roles.manage"

	AuditView Permission = "audit.view"
)

// Definition describes a permission for the role editor in the dashboard.
type Definition struct {
	Key         Permission `json:"key"`
	Group       string     `json:"group"`
	Description string     `json:"description"`
}

// Catalog lists every permission, grouped for display.
var Catalog = []Definition{
	{DashboardView, "Dashboard", "View the overview statistics"},

	{UsersView, "Users", "List and view users"},
	{UsersManage, "Users", "Ban and unban users, sign them out on a device"},
	{UsersGrant, "Users", "Give users subscriptions, boosts and crushes"},

	{VerificationsView, "Verifications", "View face verification requests"},
	{VerificationsReview, "Verifications", "Approve or reject face verification requests"},

	{ReportsView, "Reports", "View reports users filed about other users and groups"},
	{ReportsManage, "Reports", "Dismiss reports or act on them (banning also needs \"Ban and unban users\")"},

	{MediaView, "Media", "Browse uploaded photos and attachments"},
	{MediaDelete, "Media", "Delete uploaded photos and attachments"},

	{ConfigsView, "App configs", "View app configuration"},
	{ConfigsManage, "App configs", "Change, reload and reset app configuration"},

	{SubscriptionsView, "Subscriptions", "View plans, products and user subscriptions"},
	{SubscriptionsManage, "Subscriptions", "Create and edit plans and products and their prices"},

	{PaymentsView, "Payments", "View payment providers and methods, orders and the sales report"},
	{PaymentsManage, "Payments", "Switch payment providers on and off, and choose the provider of each payment method"},

	{PromotionsView, "Promotions", "View promotions, their codes and who redeemed them"},
	{PromotionsManage, "Promotions", "Create, edit and pause promotions, add and turn off their codes"},

	{EventsView, "Events", "View events, their organizers, participants and invites"},
	{EventsManage, "Events", "Create and edit events, assign organizers, start, end or cancel them"},

	{AnnouncementsView, "Announcements", "View announcements and how many users saw them"},
	{AnnouncementsManage, "Announcements", "Create, edit and delete announcements"},

	{AdminsView, "Admins", "List admin accounts"},
	{AdminsManage, "Admins", "Create, edit and deactivate admin accounts"},

	{RolesView, "Roles", "View roles and their permissions"},
	{RolesManage, "Roles", "Create, edit and delete roles"},

	{AuditView, "Audit log", "View the log of admin actions"},
}

var known = func() map[Permission]bool {
	m := make(map[Permission]bool, len(Catalog))
	for _, d := range Catalog {
		m[d.Key] = true
	}
	return m
}()

// IsKnown reports whether p is a permission defined in code.
func IsKnown(p Permission) bool { return known[p] }

// Set is the effective permissions of an admin.
type Set struct {
	super bool
	perms map[Permission]bool
}

// NewSet builds the permissions of a role. A super role holds everything.
func NewSet(super bool, perms []Permission) Set {
	s := Set{super: super, perms: make(map[Permission]bool, len(perms))}
	for _, p := range perms {
		s.perms[p] = true
	}
	return s
}

// Has reports whether the set grants p.
func (s Set) Has(p Permission) bool { return s.super || s.perms[p] }

// IsSuper reports whether the set comes from a super role.
func (s Set) IsSuper() bool { return s.super }

// List returns the granted permissions in catalog order; for a super role that
// is the whole catalog.
func (s Set) List() []Permission {
	out := make([]Permission, 0, len(Catalog))
	for _, d := range Catalog {
		if s.Has(d.Key) {
			out = append(out, d.Key)
		}
	}
	return out
}
