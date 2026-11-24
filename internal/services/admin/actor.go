package adminsvc

import (
	"github.com/google/uuid"
	"github.com/pipigendut/dating-backend/internal/entities"
	"github.com/pipigendut/dating-backend/internal/rbac"
)

// Principal is a signed-in admin with their effective permissions.
type Principal struct {
	Admin       *entities.Admin
	Permissions rbac.Set
	// SessionID is the sign-in session of the request's token.
	SessionID uuid.UUID
}

// Can reports whether the admin holds p.
func (p *Principal) Can(perm rbac.Permission) bool { return p != nil && p.Permissions.Has(perm) }

// Actor is who performs an action, for permission rules and the audit log.
type Actor struct {
	Principal *Principal
	IP        string
}

func (a Actor) adminID() *uuid.UUID {
	if a.Principal == nil || a.Principal.Admin == nil {
		return nil
	}
	id := a.Principal.Admin.ID
	return &id
}

func (a Actor) isSuper() bool {
	return a.Principal != nil && a.Principal.Permissions.IsSuper()
}

// principalOf builds the principal of an admin loaded with role and permissions.
func principalOf(admin *entities.Admin) *Principal {
	var (
		super bool
		perms []rbac.Permission
	)
	if admin.Role != nil {
		super = admin.Role.IsSuper
		for _, rp := range admin.Role.Permissions {
			perms = append(perms, rbac.Permission(rp.Permission))
		}
	}
	return &Principal{Admin: admin, Permissions: rbac.NewSet(super, perms)}
}
