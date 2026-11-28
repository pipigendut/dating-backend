package mapper

import (
	"strings"

	"github.com/google/uuid"
	dtov1 "github.com/pipigendut/dating-backend/internal/delivery/http/dto/mobile/v1"
	"github.com/pipigendut/dating-backend/internal/entities"
)

func ToMessageResponse(m *entities.Message, currentUserID uuid.UUID, storage StorageURLProvider) dtov1.MessageResponse {
	isRead := m.Status == entities.MessageStatusRead
	resp := dtov1.MessageResponse{
		ID:             m.ID,
		ConversationID: m.ConversationID,
		SenderID:       m.SenderID,
		Type:           m.Type,
		Content:        m.Content,
		Metadata:       m.Metadata,
		CreatedAt:      m.CreatedAt,
		IsRead:         isRead,
	}

	if m.Media != nil && storage != nil {
		resp.Media = &dtov1.MediaResponse{
			ID:         m.Media.ID,
			Kind:       string(m.Media.Kind),
			MimeType:   m.Media.MimeType,
			SizeBytes:  m.Media.SizeBytes,
			URL:        storage.MediaURL(m.Media),
			Width:      m.Media.Width,
			Height:     m.Media.Height,
			DurationMs: m.Media.DurationMs,
		}
	}

	if m.Sender != nil {
		resp.SenderName = m.Sender.FullName
		if mainPhoto := m.Sender.GetMainPhotoProfile(); mainPhoto != nil {
			resp.SenderPhotoURL = photoURL(mainPhoto, storage)
		}
	}

	return resp
}

func ToConversationResponse(c *entities.Conversation, currentUserID uuid.UUID, viewer Viewer, unreadCount int, isTyping bool, storage StorageURLProvider) dtov1.ConversationResponse {
	resp := dtov1.ConversationResponse{
		ID:          c.ID,
		Type:        string(c.Type),
		UnreadCount: unreadCount,
		IsTyping:    isTyping,
		CreatedAt:   c.CreatedAt,
		IsBlocked:   c.Block.Blocked,
		BlockedByMe: c.Block.ByMe,
	}

	var swiperEntityID uuid.UUID
	var otherEntityID uuid.UUID
	var otherEntity *entities.Entity

	// 1. Identify which entity the current user belongs to
	if c.Match != nil {
		// Identify if currentUserID is in Entity1
		isUserInE1 := false
		if c.Match.Entity1 != nil {
			if c.Match.Entity1.Type == entities.EntityTypeUser && c.Match.Entity1.User != nil && c.Match.Entity1.User.ID == currentUserID {
				isUserInE1 = true
			} else if c.Match.Entity1.Type == entities.EntityTypeGroup && c.Match.Entity1.Group != nil {
				for _, m := range c.Match.Entity1.Group.Members {
					if m.UserID == currentUserID {
						isUserInE1 = true
						break
					}
				}
			}
		}

		if isUserInE1 {
			swiperEntityID = c.Match.Entity1ID
			otherEntityID = c.Match.Entity2ID
			otherEntity = c.Match.Entity2
		} else {
			swiperEntityID = c.Match.Entity2ID
			otherEntityID = c.Match.Entity1ID
			otherEntity = c.Match.Entity1
		}
	}
	resp.SwiperEntityID = swiperEntityID

	// 2. Identify participants belonging to the OTHER side
	var targetParticipants []entities.ConversationParticipant
	for _, p := range c.Participants {
		if p.UserID == currentUserID || p.User == nil {
			continue
		}

		// In a squad match, we only want members of the other entity
		if otherEntity != nil {
			isTarget := false
			if otherEntity.Type == entities.EntityTypeUser && otherEntity.User != nil && otherEntity.User.ID == p.UserID {
				isTarget = true
			} else if otherEntity.Type == entities.EntityTypeGroup && otherEntity.Group != nil {
				for _, m := range otherEntity.Group.Members {
					if m.UserID == p.UserID {
						isTarget = true
						break
					}
				}
			}
			if isTarget {
				targetParticipants = append(targetParticipants, p)
			}
		} else {
			// An event chat has no match: everyone else is the other side.
			targetParticipants = append(targetParticipants, p)
		}
	}

	// 3. Populate metadata (Title, Photos) from targetParticipants and otherEntity
	if c.Type == entities.ConversationTypeDirect && len(targetParticipants) > 0 {
		p := targetParticipants[0]
		resp.Title = p.User.FullName
		if mainPhoto := p.User.GetMainPhotoProfile(); mainPhoto != nil {
			resp.AvatarURL = photoURL(mainPhoto, storage)
		}
	} else if c.Type == entities.ConversationTypeGroup {
		// Group chat title prioritizes Group Name
		if otherEntity != nil && otherEntity.Type == entities.EntityTypeGroup && otherEntity.Group != nil {
			resp.Title = otherEntity.Group.Name
		}

		var names []string
		for _, p := range targetParticipants {
			names = append(names, strings.Split(p.User.FullName, " ")[0])
			if mainPhoto := p.User.GetMainPhotoProfile(); mainPhoto != nil {
				resp.AvatarURLs = append(resp.AvatarURLs, photoURL(mainPhoto, storage))
			}
		}

		if resp.Title == "" {
			if len(names) > 0 {
				resp.Title = strings.Join(names, ", ")
			} else {
				resp.Title = "Squad Chat"
			}
		}
	}

	// 4. Set Entity object for UI (unmatch/reporting)
	if otherEntityID != uuid.Nil {
		resp.Entity = &dtov1.EntityResponse{
			ID: otherEntityID,
		}
		if otherEntity != nil {
			resp.Entity.Type = string(otherEntity.Type)
			if otherEntity.Type == entities.EntityTypeUser && otherEntity.User != nil {
				ur := ToPublicProfileLiteResponse(otherEntity.User, viewer, storage)
				resp.Entity.User = &ur
			} else if otherEntity.Type == entities.EntityTypeGroup && otherEntity.Group != nil {
				gr := ToGroupResponse(otherEntity.Group, viewer, storage)
				resp.Entity.Group = &gr
			}
		} else {
			// Fallback type if entity not preloaded
			if c.Type == entities.ConversationTypeGroup {
				resp.Entity.Type = string(entities.EntityTypeGroup)
			} else {
				resp.Entity.Type = string(entities.EntityTypeUser)
			}
		}
	}

	if len(c.Messages) > 0 {
		m := ToMessageResponse(&c.Messages[0], currentUserID, storage)
		resp.LastMessage = &m
	}

	return resp
}
