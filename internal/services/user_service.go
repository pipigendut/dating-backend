package services

import (
	"context"
	"encoding/json"
	stderrors "errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/hibiken/asynq"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/pipigendut/dating-backend/internal/background"
	"github.com/pipigendut/dating-backend/internal/background/jobs"
	"github.com/pipigendut/dating-backend/internal/entities"
	"github.com/pipigendut/dating-backend/internal/infra/errors"
	"github.com/pipigendut/dating-backend/internal/logging"
	"github.com/pipigendut/dating-backend/internal/repository"
	"github.com/pipigendut/dating-backend/internal/username"
)

var usersLogger = logging.Component("users")

type WsDisconnecter interface {
	DisconnectUser(userID uuid.UUID)
}

type UpdateProfileRequest struct {
	FullName *string
	// Username is the user choosing their username (see package username).
	Username         *string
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
	ShowInSwipe      *bool
}

// ErrUsernameTaken: another account has that username.
var ErrUsernameTaken = stderrors.New("that username is taken")

// UsernameTooSoonError: the username was changed less than
// username.ChangeEvery ago; the next change is allowed at Next.
type UsernameTooSoonError struct{ Next time.Time }

func (e *UsernameTooSoonError) Error() string {
	return "the username can be changed again on " + e.Next.Format("2 Jan 2006")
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
	nameBefore := user.FullName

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
	if err := u.applyUsername(user, nameBefore, data.Username, time.Now()); err != nil {
		return err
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
	if data.ShowInSwipe != nil {
		user.HiddenFromSwipe = !*data.ShowInSwipe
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
		if isUsernameTaken(err) {
			return ErrUsernameTaken // taken in the meantime
		}
		return err
	}

	for _, mediaID := range removedMediaIDs {
		if err := u.mediaService.DeleteByID(ctx, mediaID); err != nil {
			usersLogger.Error("media of a removed photo not deleted", "media_id", mediaID, "error", err)
		}
	}
	return nil
}

// applyUsername sets user's username: the one they chose (chosen), or, for
// an account named for the first time (an email sign-up finishing
// onboarding) whose username is still the one made for it, one made from
// the new name.
func (u *UserService) applyUsername(user *entities.User, nameBefore string, chosen *string, now time.Time) error {
	if chosen == nil {
		if nameBefore == "" && user.FullName != "" && user.UsernameChangedAt == nil {
			name, err := username.Generate(user.FullName, u.repo.UsernameTaken)
			if err != nil {
				return err
			}
			user.Username = name
		}
		return nil
	}

	name := username.Normalize(*chosen)
	if name == user.Username {
		return nil
	}
	if err := username.Validate(name); err != nil {
		return err
	}
	if user.UsernameChangedAt != nil {
		if next := user.UsernameChangedAt.Add(username.ChangeEvery); now.Before(next) {
			return &UsernameTooSoonError{Next: next}
		}
	}
	taken, err := u.repo.UsernameTaken(name)
	if err != nil {
		return err
	}
	if taken {
		return ErrUsernameTaken
	}
	user.Username = name
	user.UsernameChangedAt = &now
	return nil
}

// isUsernameTaken: err is the unique index on usernames refusing a write.
func isUsernameTaken(err error) bool {
	var pg *pgconn.PgError
	return stderrors.As(err, &pg) && pg.Code == "23505" && pg.ConstraintName == "idx_users_username"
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
			usersLogger.Error("media of a deleted user not deleted", "media_id", mediaID, "user_id", userID, "error", err)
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

		task := logging.NewTask(ctx, jobs.TaskUserCleanup, taskJSON)
		if _, err := u.asynqClient.Enqueue(task); err != nil {
			return fmt.Errorf("failed to enqueue background job: %v", err)
		}
	}

	return nil
}
