package services

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/pipigendut/dating-backend/internal/entities"
	"github.com/pipigendut/dating-backend/internal/repository"
	"gorm.io/gorm"
)

// BlockService lets users block other users or groups.
//
// A block hides both sides from each other: discovery, likes and profiles
// leave them out, a swipe between them is refused, and a chat between them is
// kept but locked. Blocking a user also covers the groups that user is in.
// The rule itself lives in the entities_blocked SQL function so every query
// applies the same one.
type BlockService struct {
	blocks   repository.BlockRepository
	entities repository.EntityRepository
	notify   blockNotifier // may be nil
}

// blockNotifier tells participants of affected chats about a block change.
type blockNotifier interface {
	NotifyBlockChange(ctx context.Context, userID, entityID uuid.UUID)
}

func NewBlockService(blocks repository.BlockRepository, entityRepo repository.EntityRepository, notify blockNotifier) *BlockService {
	return &BlockService{blocks: blocks, entities: entityRepo, notify: notify}
}

func (s *BlockService) changed(ctx context.Context, userID, entityID uuid.UUID) {
	if s.notify != nil {
		s.notify.NotifyBlockChange(ctx, userID, entityID)
	}
}

// Block blocks an entity (a user or a group) for userID.
func (s *BlockService) Block(ctx context.Context, userID, entityID uuid.UUID) error {
	if _, err := s.entities.GetByID(ctx, entityID); err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return ErrEntityNotFound
		}
		return err
	}
	own, err := s.entities.IsOwnedBy(ctx, entityID, userID)
	if err != nil {
		return err
	}
	if own {
		return ErrCannotBlockSelf
	}
	if err := s.blocks.Create(ctx, userID, entityID); err != nil {
		return err
	}
	s.changed(ctx, userID, entityID)
	return nil
}

// Unblock lifts a block userID made. Matches and chats come back as they
// were; swipes passed or deleted in the meantime do not.
func (s *BlockService) Unblock(ctx context.Context, userID, entityID uuid.UUID) error {
	removed, err := s.blocks.Delete(ctx, userID, entityID)
	if err != nil {
		return err
	}
	if !removed {
		return ErrBlockNotFound
	}
	s.changed(ctx, userID, entityID)
	return nil
}

// List returns what userID blocked, newest first.
func (s *BlockService) List(ctx context.Context, userID uuid.UUID) ([]entities.UserBlock, error) {
	return s.blocks.List(ctx, userID)
}

// Between reports whether entities a and b are blocked from each other.
func (s *BlockService) Between(ctx context.Context, a, b uuid.UUID) (bool, error) {
	return s.blocks.Between(ctx, a, b)
}

// HiddenFrom reports whether entityID must not be shown to userID.
func (s *BlockService) HiddenFrom(ctx context.Context, userID, entityID uuid.UUID) (bool, error) {
	return s.blocks.HiddenFrom(ctx, userID, entityID)
}

// BlockedByUser reports whether userID personally blocked entityID, so a
// locked chat can offer them "Unblock".
func (s *BlockService) BlockedByUser(ctx context.Context, userID, entityID uuid.UUID) (bool, error) {
	return s.blocks.Exists(ctx, userID, entityID)
}
