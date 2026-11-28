package services

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/hibiken/asynq"
	"github.com/pipigendut/dating-backend/internal/background"
	"github.com/pipigendut/dating-backend/internal/background/jobs"
	"github.com/pipigendut/dating-backend/internal/entities"
	"github.com/pipigendut/dating-backend/internal/infra/errors"
	"github.com/pipigendut/dating-backend/internal/repository"
)

type WsDisconnecter interface {
	DisconnectUser(userID uuid.UUID)
}

type UpdateProfileRequest struct {
	FullName         *string
	DateOfBirth      *string // YYYY-MM-DD
	Status           *entities.UserStatus
	Gender           *string
	HeightCM         *int
	Bio              *string
	InterestedIn     *string
	RelationshipType *string
	LocationCity     *string
	LocationCountry  *string
	Latitude         *float64
	Longitude        *float64
	Interests        *[]string
	Languages        *[]string
	Photos           *[]PhotoDTO
}

type UserService struct {
	repo           repository.UserRepository
	jobRepo        repository.JobRepository
	asynqClient    *asynq.Client
	mediaService   *MediaService
	wsDisconnecter WsDisconnecter
	organizing     ongoingOrganizing
}

// ongoingOrganizing tells which running events a user organizes.
type ongoingOrganizing interface {
	OngoingOrganizedTitles(ctx context.Context, userID uuid.UUID) ([]string, error)
}

func NewUserService(
	repo repository.UserRepository,
	jobRepo repository.JobRepository,
	asynqClient *asynq.Client,
	mediaService *MediaService,
	wsDisconnecter WsDisconnecter,
	organizing ongoingOrganizing,
) *UserService {
	return &UserService{
		repo:           repo,
		jobRepo:        jobRepo,
		asynqClient:    asynqClient,
		mediaService:   mediaService,
		wsDisconnecter: wsDisconnecter,
		organizing:     organizing,
	}
}

func (u *UserService) GetProfile(id string) (*entities.User, error) {
	uid, err := uuid.Parse(id)
	if err != nil {
		return nil, errors.NewBadRequest("invalid user id format")
	}

	user, err := u.repo.GetWithRelations(uid)
	if err != nil {
		return nil, errors.NewNotFound("user not found")
	}

	return user, nil
}

// GetByID is the user's row, without relations.
func (u *UserService) GetByID(id uuid.UUID) (*entities.User, error) {
	return u.repo.GetByID(id)
}

func (u *UserService) UpdateProfile(userID uuid.UUID, data UpdateProfileRequest) error {
	user, err := u.repo.GetWithRelations(userID)
	if err != nil {
		return errors.NewNotFound("user not found")
	}

	if data.Status != nil {
		if user.Status == entities.UserStatusBanned ||
			(*data.Status != entities.UserStatusOnboarding && *data.Status != entities.UserStatusActive) {
			return errors.NewBadRequest("invalid status")
		}
		user.Status = *data.Status
	}

	if data.Gender != nil {
		if *data.Gender == "" {
			user.GenderID = nil
		} else {
			uid, err := uuid.Parse(*data.Gender)
			if err != nil {
				return errors.NewBadRequest("invalid gender id format")
			}
			user.GenderID = &uid
		}
	}

	if data.RelationshipType != nil {
		if *data.RelationshipType == "" {
			user.RelationshipTypeID = nil
		} else {
			uid, err := uuid.Parse(*data.RelationshipType)
			if err != nil {
				return errors.NewBadRequest("invalid relationship type id format")
			}
			user.RelationshipTypeID = &uid
		}
	}

	if data.InterestedIn != nil {
		if *data.InterestedIn == "" {
			user.InterestedGenders = nil
		} else {
			parts := strings.Split(*data.InterestedIn, ",")
			var newGenders []entities.MasterGender
			for _, p := range parts {
				p = strings.TrimSpace(p)
				if uid, err := uuid.Parse(p); err == nil {
					m := entities.MasterGender{}
					m.ID = uid
					newGenders = append(newGenders, m)
				}
			}
			user.InterestedGenders = newGenders
		}
	}

	if data.FullName != nil {
		user.FullName = *data.FullName
	}
	if data.DateOfBirth != nil {
		dob, err := time.Parse("2006-01-02", *data.DateOfBirth)
		if err != nil {
			return ErrInvalidDateOfBirth
		}
		if err := checkDateOfBirth(dob, time.Now()); err != nil {
			return err
		}
		user.DateOfBirth = dob
	}
	if data.HeightCM != nil {
		user.HeightCM = *data.HeightCM
	}
	if data.Bio != nil {
		user.Bio = *data.Bio
	}
	if data.LocationCity != nil {
		user.LocationCity = *data.LocationCity
	}
	if data.LocationCountry != nil {
		user.LocationCountry = *data.LocationCountry
	}
	if data.Latitude != nil {
		user.Latitude = data.Latitude
	}
	if data.Longitude != nil {
		user.Longitude = data.Longitude
	}

	if data.Interests != nil {
		var newInterests []entities.MasterInterest
		for _, rawID := range *data.Interests {
			uid, err := uuid.Parse(rawID)
			if err == nil {
				m := entities.MasterInterest{}
				m.ID = uid
				newInterests = append(newInterests, m)
			}
		}
		user.Interests = newInterests
	}

	if data.Languages != nil {
		var newLanguages []entities.MasterLanguage
		for _, rawID := range *data.Languages {
			uid, err := uuid.Parse(rawID)
			if err == nil {
				m := entities.MasterLanguage{}
				m.ID = uid
				newLanguages = append(newLanguages, m)
			}
		}
		user.Languages = newLanguages
	}

	// Media of photos the user removed; deleted only after the update succeeds.
	var removedMediaIDs []uuid.UUID
	ctx := context.Background()

	if data.Photos != nil {
		existing := make(map[uuid.UUID]entities.Photo, len(user.Photos))
		for _, photo := range user.Photos {
			existing[photo.ID] = photo
		}

		newPhotos := make([]entities.Photo, 0, len(*data.Photos))
		kept := make(map[uuid.UUID]bool)
		for i, p := range *data.Photos {
			// If frontend says destroy, leave it out so it is removed below
			if p.Destroy != nil && *p.Destroy {
				continue
			}

			// An existing photo keeps its media; only its order and main flag change.
			if p.ID != nil && *p.ID != "" {
				if pid, err := uuid.Parse(*p.ID); err == nil {
					if photo, ok := existing[pid]; ok {
						photo.IsMain = p.IsMain
						photo.SortOrder = i
						newPhotos = append(newPhotos, photo)
						kept[pid] = true
						continue
					}
				}
			}

			// A new photo must reference media from the upload flow.
			if p.MediaID == nil || *p.MediaID == "" {
				return errors.NewBadRequest("media_id is required for a new photo")
			}
			mediaID, err := uuid.Parse(*p.MediaID)
			if err != nil {
				return errors.NewBadRequest("invalid media_id")
			}
			media, err := u.mediaService.Attach(ctx, mediaID, userID, entities.MediaPurposeProfilePhoto)
			if err != nil {
				return errors.NewBadRequest("photo rejected: " + err.Error())
			}
			photo := entities.Photo{
				UserID:    userID,
				MediaID:   media.ID,
				Media:     media,
				IsMain:    p.IsMain,
				SortOrder: i,
			}
			photo.ID = uuid.New()
			newPhotos = append(newPhotos, photo)
		}

		for id, photo := range existing {
			if !kept[id] {
				removedMediaIDs = append(removedMediaIDs, photo.MediaID)
			}
		}

		user.Photos = newPhotos
	}

	// The repository removes photo rows that are no longer in the list.
	if err := u.repo.Update(user); err != nil {
		return err
	}

	for _, mediaID := range removedMediaIDs {
		if err := u.mediaService.DeleteByID(ctx, mediaID); err != nil {
			log.Printf("[UserService] Failed to delete media %s of a removed photo: %v", mediaID, err)
		}
	}
	return nil
}

// DeleteAccount anonymizes the account at once (repository Anonymize) and
// deletes its profile photos' files; a background job then ends its matches,
// chats, groups and plan. The same email can register again, as a new
// account.
func (u *UserService) DeleteAccount(userID uuid.UUID) error {
	ctx := context.Background()

	// An event that is running needs its organizers: they end it.
	if u.organizing != nil {
		titles, err := u.organizing.OngoingOrganizedTitles(ctx, userID)
		if err != nil {
			return err
		}
		if len(titles) > 0 {
			return fmt.Errorf("%w: %s", ErrOrganizesOngoingEvent, strings.Join(titles, ", "))
		}
	}

	photoMedia, err := u.repo.Anonymize(userID)
	if err != nil {
		return err
	}
	if u.wsDisconnecter != nil {
		u.wsDisconnecter.DisconnectUser(userID)
	}
	for _, mediaID := range photoMedia {
		if err := u.mediaService.DeleteByID(ctx, mediaID); err != nil {
			log.Printf("[UserService] Failed to delete media %s of deleted user %s: %v", mediaID, userID, err)
		}
	}

	// The background job that ends the rest.
	jobID := uuid.New()
	basePayload := map[string]interface{}{"job_id": jobID.String(), "user_id": userID.String()}
	payloadBytes, _ := json.Marshal(basePayload)

	job := &entities.Job{
		BaseModel:     entities.BaseModel{ID: jobID},
		Type:          jobs.TaskUserCleanup,
		Status:        entities.JobStatusPending,
		Payload:       payloadBytes,
		ReferenceID:   &userID,
		ReferenceType: "user",
		Source:        "user_service",
	}

	if err := u.jobRepo.CreateJob(ctx, job); err != nil {
		return fmt.Errorf("failed to create job: %v", err)
	}

	// Enqueue it with the same payload.
	if u.asynqClient != nil {
		taskJSON, _ := json.Marshal(jobs.UserCleanupPayload{
			BaseJobPayload: background.BaseJobPayload{JobID: jobID.String()},
			UserID:         userID,
		}) // Use struct mapping directly from background module

		task := asynq.NewTask(jobs.TaskUserCleanup, taskJSON)
		if _, err := u.asynqClient.Enqueue(task); err != nil {
			return fmt.Errorf("failed to enqueue background job: %v", err)
		}
	}

	return nil
}
