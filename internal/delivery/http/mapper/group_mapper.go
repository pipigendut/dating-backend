package mapper

import (
	dtov1 "github.com/pipigendut/dating-backend/internal/delivery/http/dto/mobile/v1"
	"github.com/pipigendut/dating-backend/internal/entities"
)

// ToGroupResponse maps a group with its members as viewer sees them.
func ToGroupResponse(g *entities.Group, viewer Viewer, storage StorageURLProvider) dtov1.GroupResponse {
	resp := dtov1.GroupResponse{
		ID:         g.ID,
		EntityID:   g.EntityID,
		Name:       g.Name,
		CreatedBy:  g.CreatedBy,
		Members:    make([]dtov1.PublicProfileResponse, 0, len(g.Members)),
		MainPhotos: make([]string, 0, len(g.Members)),
	}
	for _, m := range g.Members {
		if m.User == nil {
			continue
		}
		member := ToPublicProfileResponse(m.User, viewer, storage)
		resp.Members = append(resp.Members, member)
		if member.MainPhoto != "" {
			resp.MainPhotos = append(resp.MainPhotos, member.MainPhoto)
		}
	}
	return resp
}
