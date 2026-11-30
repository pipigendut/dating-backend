package services

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/pipigendut/dating-backend/internal/entities"
	"github.com/pipigendut/dating-backend/internal/imagepreview"
	"github.com/pipigendut/dating-backend/internal/providers/storage"
	"github.com/pipigendut/dating-backend/internal/repository"
	"gorm.io/gorm"
)

// MediaPolicy is the upload rule set of one purpose.
type MediaPolicy struct {
	Visibility entities.MediaVisibility
	MaxBytes   int64
	MimeTypes  []string
	// AllowAnonymous lets a client that is not logged in yet upload for this
	// purpose (registration photos). The media stays ownerless until a user
	// claims it.
	AllowAnonymous bool
	// AdminOnly purposes are uploaded from the admin dashboard and never by
	// app users. Their media has no owner.
	AdminOnly bool
}

var imageMimeTypes = []string{"image/jpeg", "image/png", "image/webp"}

const megabyte = 1 << 20

// mediaPolicies is the one place that decides what each feature may upload.
// Supporting a new kind of media for a feature means adding or editing an entry
// here; nothing else in the upload path is feature-specific.
var mediaPolicies = map[entities.MediaPurpose]MediaPolicy{
	entities.MediaPurposeProfilePhoto: {
		Visibility:     entities.MediaVisibilityPublic,
		MaxBytes:       10 * megabyte,
		MimeTypes:      []string{"image/jpeg", "image/png", "image/webp"},
		AllowAnonymous: true,
	},
	entities.MediaPurposeVerificationSelfie: {
		// Only the user and admins reviewing the request may see it.
		Visibility: entities.MediaVisibilityPrivate,
		MaxBytes:   10 * megabyte,
		MimeTypes:  imageMimeTypes,
	},
	entities.MediaPurposeAnnouncementImage: {
		Visibility: entities.MediaVisibilityPublic,
		MaxBytes:   5 * megabyte,
		MimeTypes:  append(append([]string{}, imageMimeTypes...), "image/gif"),
		AdminOnly:  true,
	},
	entities.MediaPurposeEventCover: {
		Visibility: entities.MediaVisibilityPublic,
		MaxBytes:   5 * megabyte,
		MimeTypes:  imageMimeTypes,
		AdminOnly:  true,
	},
	entities.MediaPurposePaymentMethodIcon: {
		Visibility: entities.MediaVisibilityPublic,
		MaxBytes:   megabyte,
		MimeTypes:  imageMimeTypes,
		AdminOnly:  true,
	},
	entities.MediaPurposeChatAttachment: {
		Visibility: entities.MediaVisibilityPrivate,
		MaxBytes:   50 * megabyte,
		MimeTypes: []string{
			"image/jpeg", "image/png", "image/webp", "image/gif",
			"video/mp4", "video/quicktime", "video/webm",
		},
	},
}

// mimeExtensions gives stored objects a file extension matching their type.
var mimeExtensions = map[string]string{
	"image/jpeg":      ".jpg",
	"image/png":       ".png",
	"image/webp":      ".webp",
	"image/gif":       ".gif",
	"video/mp4":       ".mp4",
	"video/quicktime": ".mov",
	"video/webm":      ".webm",
}

// App configs that choose the storages new uploads go to. Each names a
// storage provider configured on the server (s3, gcs, oracle); admins switch them from the
// dashboard. A file stays in the storage it was written to, and is read from
// there, so switching moves only new uploads.
const (
	ConfigMediaPublicStorage  = "media_public_storage"
	ConfigMediaPrivateStorage = "media_private_storage"
)

// StorageChoice reads the app configs that choose where new uploads go.
type StorageChoice interface {
	String(key string) string
}

// MediaConfig selects where new uploads go and how long signed URLs live.
type MediaConfig struct {
	// Storages answers ConfigMediaPublicStorage and ConfigMediaPrivateStorage.
	Storages     StorageChoice
	UploadTTL    time.Duration
	SignedURLTTL time.Duration
}

func (c MediaConfig) withDefaults() MediaConfig {
	if c.UploadTTL <= 0 {
		c.UploadTTL = 10 * time.Minute
	}
	if c.SignedURLTTL <= 0 {
		c.SignedURLTTL = time.Hour
	}
	return c
}

type CreateUploadInput struct {
	Purpose   entities.MediaPurpose
	MimeType  string
	SizeBytes int64
}

// UploadTicket tells the client how to upload the file straight to storage.
type UploadTicket struct {
	Media     *entities.Media
	UploadURL string
	Method    string
	Headers   map[string]string
	ExpiresAt time.Time
}

// MediaMeta is descriptive metadata reported by the client after uploading.
type MediaMeta struct {
	Width      *int
	Height     *int
	DurationMs *int
}

// MediaService owns the lifecycle of every media file: issuing upload URLs,
// confirming uploads, resolving URLs, and deleting files.
type MediaService struct {
	repo     repository.MediaRepository
	storages *storage.Registry
	cfg      MediaConfig
	now      func() time.Time
}

func NewMediaService(repo repository.MediaRepository, storages *storage.Registry, cfg MediaConfig) *MediaService {
	return &MediaService{repo: repo, storages: storages, cfg: cfg.withDefaults(), now: time.Now}
}

// CreateUpload validates the request against the purpose's policy, records a
// pending media row and returns a signed URL for a direct upload. ownerID is
// nil for anonymous (pre-registration) uploads.
func (s *MediaService) CreateUpload(ctx context.Context, ownerID *uuid.UUID, in CreateUploadInput) (*UploadTicket, error) {
	policy, ok := mediaPolicies[in.Purpose]
	if !ok {
		return nil, fmt.Errorf("%w: %q", ErrUnknownMediaPurpose, in.Purpose)
	}
	if policy.AdminOnly {
		return nil, ErrMediaForbidden
	}
	if ownerID == nil && !policy.AllowAnonymous {
		return nil, ErrMediaForbidden
	}
	return s.createUpload(ctx, ownerID, in, policy)
}

// CreateAdminUpload issues an upload URL for an admin-only purpose. The media
// has no owner; the admin feature that uses it attaches it.
func (s *MediaService) CreateAdminUpload(ctx context.Context, in CreateUploadInput) (*UploadTicket, error) {
	policy, ok := mediaPolicies[in.Purpose]
	if !ok {
		return nil, fmt.Errorf("%w: %q", ErrUnknownMediaPurpose, in.Purpose)
	}
	if !policy.AdminOnly {
		return nil, ErrMediaForbidden
	}
	return s.createUpload(ctx, nil, in, policy)
}

// CompleteAdminUpload confirms an upload started with CreateAdminUpload.
func (s *MediaService) CompleteAdminUpload(ctx context.Context, mediaID uuid.UUID, meta MediaMeta) (*entities.Media, error) {
	return s.completeUpload(ctx, nil, mediaID, meta, true)
}

func (s *MediaService) createUpload(ctx context.Context, ownerID *uuid.UUID, in CreateUploadInput, policy MediaPolicy) (*UploadTicket, error) {

	mimeType := normalizeMime(in.MimeType)
	if !containsString(policy.MimeTypes, mimeType) {
		return nil, fmt.Errorf("%w: %q is not allowed for %s", ErrUnsupportedMediaType, mimeType, in.Purpose)
	}
	if in.SizeBytes <= 0 {
		return nil, fmt.Errorf("%w: size_bytes is required", ErrInvalidMedia)
	}
	if in.SizeBytes > policy.MaxBytes {
		return nil, fmt.Errorf("%w: limit for %s is %d bytes", ErrMediaTooLarge, in.Purpose, policy.MaxBytes)
	}

	store, err := s.storageFor(policy.Visibility)
	if err != nil {
		return nil, err
	}

	now := s.now()
	media := &entities.Media{
		OwnerID:    ownerID,
		Purpose:    in.Purpose,
		Kind:       mediaKindOf(mimeType),
		Visibility: policy.Visibility,
		Status:     entities.MediaStatusPending,
		Storage:    store.Name,
		Bucket:     store.Bucket,
		MimeType:   mimeType,
		SizeBytes:  in.SizeBytes,
	}
	media.ID = uuid.New()
	// <visibility>/<purpose>/<year>/<month>/<id><ext>: every public file is
	// under public/, so a storage can open that prefix alone to the world (an
	// Oracle pre-authenticated request, an S3 bucket policy) and keep private/
	// behind signed URLs.
	media.ObjectKey = fmt.Sprintf("%s/%s/%s/%s%s", policy.Visibility, in.Purpose, now.UTC().Format("2006/01"), media.ID, mimeExtensions[mimeType])

	signed, err := store.PresignPut(ctx, storage.PutRequest{
		Key:         media.ObjectKey,
		ContentType: mimeType,
		Size:        in.SizeBytes,
		Expires:     s.cfg.UploadTTL,
	})
	if err != nil {
		return nil, err
	}
	if err := s.repo.Create(ctx, media); err != nil {
		return nil, err
	}

	return &UploadTicket{
		Media:     media,
		UploadURL: signed.URL,
		Method:    signed.Method,
		Headers:   signed.Headers,
		ExpiresAt: now.Add(s.cfg.UploadTTL),
	}, nil
}

// CompleteUpload confirms that the object really is in storage and matches what
// was declared, then marks the media ready. A file that breaks the policy is
// deleted.
func (s *MediaService) CompleteUpload(ctx context.Context, ownerID *uuid.UUID, mediaID uuid.UUID, meta MediaMeta) (*entities.Media, error) {
	return s.completeUpload(ctx, ownerID, mediaID, meta, false)
}

func (s *MediaService) completeUpload(ctx context.Context, ownerID *uuid.UUID, mediaID uuid.UUID, meta MediaMeta, asAdmin bool) (*entities.Media, error) {
	media, err := s.get(ctx, mediaID)
	if err != nil {
		return nil, err
	}
	// Admin-only uploads are ownerless like anonymous ones, so the purpose is
	// what keeps app clients from completing them and vice versa.
	if mediaPolicies[media.Purpose].AdminOnly != asAdmin {
		return nil, ErrMediaForbidden
	}
	if !sameOwner(media.OwnerID, ownerID) {
		return nil, ErrMediaForbidden
	}
	if media.Status == entities.MediaStatusReady {
		return media, nil
	}

	store, err := s.storages.Get(media.Storage)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrStorageNotConfigured, err)
	}

	info, err := store.Stat(ctx, media.ObjectKey)
	if errors.Is(err, storage.ErrObjectNotFound) {
		return nil, ErrUploadIncomplete
	}
	if err != nil {
		return nil, err
	}

	policy := mediaPolicies[media.Purpose]
	if reason := s.validateStored(ctx, store, media, policy, info); reason != "" {
		s.discard(ctx, store, media)
		return nil, fmt.Errorf("%w: %s", ErrInvalidMedia, reason)
	}

	media.SizeBytes = info.Size
	media.Width, media.Height, media.DurationMs = meta.Width, meta.Height, meta.DurationMs
	media.Status = entities.MediaStatusReady
	if err := s.repo.Update(ctx, media); err != nil {
		return nil, err
	}
	return media, nil
}

// validateStored checks the uploaded object against the policy and returns a
// reason when it must be rejected.
func (s *MediaService) validateStored(ctx context.Context, store *storage.Storage, media *entities.Media, policy MediaPolicy, info storage.ObjectInfo) string {
	if info.Size <= 0 {
		return "uploaded file is empty"
	}
	if policy.MaxBytes > 0 && info.Size > policy.MaxBytes {
		return "uploaded file exceeds the size limit"
	}
	if info.ContentType != "" && normalizeMime(info.ContentType) != media.MimeType {
		return "uploaded content type does not match the declared type"
	}

	// The declared type is client-controlled, so look at the actual bytes.
	body, err := store.Open(ctx, media.ObjectKey)
	if err != nil {
		return "uploaded file could not be read"
	}
	defer func() { _ = body.Close() }()

	head := make([]byte, 512)
	n, _ := io.ReadFull(body, head)
	sniffed := normalizeMime(http.DetectContentType(head[:n]))

	switch media.Kind {
	case entities.MediaKindImage, entities.MediaKindGIF:
		if !strings.HasPrefix(sniffed, "image/") {
			return "uploaded file is not an image"
		}
	case entities.MediaKindVideo:
		// Some containers (QuickTime) are not recognised by the sniffer and come
		// back as generic binary; anything clearly of another type is rejected.
		if !strings.HasPrefix(sniffed, "video/") && sniffed != "application/octet-stream" {
			return "uploaded file is not a video"
		}
	}
	return ""
}

// Validate checks that media can be attached for purpose by ownerID without
// changing anything. Ownerless media (uploaded before registration) is allowed.
func (s *MediaService) Validate(ctx context.Context, mediaID uuid.UUID, ownerID uuid.UUID, purpose entities.MediaPurpose) (*entities.Media, error) {
	media, err := s.get(ctx, mediaID)
	if err != nil {
		return nil, err
	}
	if media.OwnerID != nil && *media.OwnerID != ownerID {
		return nil, ErrMediaForbidden
	}
	if media.Purpose != purpose {
		return nil, fmt.Errorf("%w: media was uploaded for %s, not %s", ErrInvalidMedia, media.Purpose, purpose)
	}
	if media.Status != entities.MediaStatusReady {
		return nil, ErrMediaNotReady
	}
	return media, nil
}

// Attach validates media and marks it as owned by ownerID and in use by a
// feature, so it is no longer treated as an abandoned upload.
func (s *MediaService) Attach(ctx context.Context, mediaID uuid.UUID, ownerID uuid.UUID, purpose entities.MediaPurpose) (*entities.Media, error) {
	media, err := s.Validate(ctx, mediaID, ownerID, purpose)
	if err != nil {
		return nil, err
	}
	now := s.now()
	media.OwnerID = &ownerID
	media.AttachedAt = &now
	if err := s.repo.Update(ctx, media); err != nil {
		return nil, err
	}
	return media, nil
}

// AttachForAdmin marks admin-uploaded media as in use by purpose.
func (s *MediaService) AttachForAdmin(ctx context.Context, mediaID uuid.UUID, purpose entities.MediaPurpose) (*entities.Media, error) {
	media, err := s.get(ctx, mediaID)
	if err != nil {
		return nil, err
	}
	if media.Purpose != purpose || !mediaPolicies[purpose].AdminOnly {
		return nil, fmt.Errorf("%w: media was uploaded for %s, not %s", ErrInvalidMedia, media.Purpose, purpose)
	}
	if media.Status != entities.MediaStatusReady {
		return nil, ErrMediaNotReady
	}
	if media.AttachedAt == nil {
		now := s.now()
		media.AttachedAt = &now
		if err := s.repo.Update(ctx, media); err != nil {
			return nil, err
		}
	}
	return media, nil
}

// Get returns a media row.
func (s *MediaService) Get(ctx context.Context, id uuid.UUID) (*entities.Media, error) {
	return s.get(ctx, id)
}

// CreateExternal records a file hosted elsewhere (for example a Google account
// picture) so features can reference it like any other media.
func (s *MediaService) CreateExternal(ctx context.Context, ownerID *uuid.UUID, purpose entities.MediaPurpose, url string) (*entities.Media, error) {
	if !strings.HasPrefix(url, "https://") && !strings.HasPrefix(url, "http://") {
		return nil, fmt.Errorf("%w: external media needs an absolute URL", ErrInvalidMedia)
	}
	media := &entities.Media{
		OwnerID:    ownerID,
		Purpose:    purpose,
		Kind:       entities.MediaKindImage,
		Visibility: entities.MediaVisibilityPublic,
		Status:     entities.MediaStatusReady,
		Storage:    entities.MediaStorageExternal,
		ObjectKey:  url,
	}
	if err := s.repo.Create(ctx, media); err != nil {
		return nil, err
	}
	return media, nil
}

// MediaURL returns the URL a client can load the file from: the public URL for
// public media on a storage that has one, otherwise a short-lived signed URL.
// It returns "" when the media is missing, not ready, or its storage is gone.
func (s *MediaService) MediaURL(media *entities.Media) string {
	if media == nil || media.Status != entities.MediaStatusReady {
		return ""
	}
	if media.IsExternal() {
		return media.ObjectKey
	}
	store, err := s.storages.Get(media.Storage)
	if err != nil {
		return ""
	}
	if media.Visibility == entities.MediaVisibilityPublic {
		if url, ok := store.PublicURL(media.ObjectKey); ok {
			return url
		}
	}
	url, err := store.PresignGet(context.Background(), media.ObjectKey, s.cfg.SignedURLTTL)
	if err != nil {
		log.Printf("[MediaService] Failed to sign URL for media %s: %v", media.ID, err)
		return ""
	}
	return url
}

// BlurredPreview returns the image's blurred stand-in (see imagepreview): the
// stored one, or one made from the file and stored. "" for media that is not
// a ready image in our storage.
func (s *MediaService) BlurredPreview(ctx context.Context, media *entities.Media) (string, error) {
	if media == nil || media.Kind != entities.MediaKindImage || media.Status != entities.MediaStatusReady || media.IsExternal() {
		return "", nil
	}
	if media.BlurredPreview != "" {
		return media.BlurredPreview, nil
	}
	file, err := s.Open(ctx, media)
	if err != nil {
		return "", err
	}
	defer file.Close()
	preview, err := imagepreview.Blurred(file)
	if err != nil {
		return "", fmt.Errorf("media %s: %w", media.ID, err)
	}
	if err := s.repo.SetBlurredPreview(ctx, media.ID, preview); err != nil {
		return "", err
	}
	media.BlurredPreview = preview
	return preview, nil
}

// Open streams the file's content from storage.
func (s *MediaService) Open(ctx context.Context, media *entities.Media) (io.ReadCloser, error) {
	if media == nil {
		return nil, ErrMediaNotFound
	}
	if media.IsExternal() {
		return nil, fmt.Errorf("%w: file is hosted externally", ErrInvalidMedia)
	}
	store, err := s.storages.Get(media.Storage)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrStorageNotConfigured, err)
	}
	return store.Open(ctx, media.ObjectKey)
}

// Delete removes the media row and its stored object.
func (s *MediaService) Delete(ctx context.Context, media *entities.Media) error {
	if media == nil {
		return nil
	}
	if err := s.repo.Delete(ctx, media.ID); err != nil {
		return err
	}
	s.DeleteObject(ctx, media)
	return nil
}

// DeleteByID removes a media row and its stored object. A media that is already
// gone is not an error.
func (s *MediaService) DeleteByID(ctx context.Context, id uuid.UUID) error {
	media, err := s.get(ctx, id)
	if errors.Is(err, ErrMediaNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	return s.Delete(ctx, media)
}

// DeleteObject removes only the stored object, for callers that delete the row
// themselves inside a transaction. A failure is logged: the row is already
// gone, so there is nothing left to retry against.
func (s *MediaService) DeleteObject(ctx context.Context, media *entities.Media) {
	if media == nil || media.IsExternal() || media.ObjectKey == "" {
		return
	}
	store, err := s.storages.Get(media.Storage)
	if err != nil {
		log.Printf("[MediaService] Cannot delete object of media %s: %v", media.ID, err)
		return
	}
	if err := store.Delete(ctx, media.ObjectKey); err != nil {
		log.Printf("[MediaService] Failed to delete object of media %s: %v", media.ID, err)
	}
}

// PurgeUnused deletes media nothing refers to and that is older than olderThan:
// uploads that were never finished or never used, and chat attachments whose
// message was deleted. It returns how many were removed.
func (s *MediaService) PurgeUnused(ctx context.Context, olderThan time.Duration) (int, error) {
	const batch = 200
	cutoff := s.now().Add(-olderThan)

	stale, err := s.repo.ListUnattachedBefore(ctx, cutoff, batch)
	if err != nil {
		return 0, err
	}
	orphaned, err := s.repo.ListOrphanedChatAttachments(ctx, cutoff, batch)
	if err != nil {
		return 0, err
	}

	removed := 0
	for _, list := range [][]entities.Media{stale, orphaned} {
		for i := range list {
			if err := s.Delete(ctx, &list[i]); err != nil {
				log.Printf("[MediaService] Failed to purge media %s: %v", list[i].ID, err)
				continue
			}
			removed++
		}
	}
	return removed, nil
}

func (s *MediaService) discard(ctx context.Context, store *storage.Storage, media *entities.Media) {
	if err := store.Delete(ctx, media.ObjectKey); err != nil {
		log.Printf("[MediaService] Failed to delete rejected upload %s: %v", media.ID, err)
	}
	if err := s.repo.Delete(ctx, media.ID); err != nil {
		log.Printf("[MediaService] Failed to delete rejected media row %s: %v", media.ID, err)
	}
}

func (s *MediaService) get(ctx context.Context, id uuid.UUID) (*entities.Media, error) {
	media, err := s.repo.GetByID(ctx, id)
	if errors.Is(err, gorm.ErrRecordNotFound) || (err == nil && media == nil) {
		return nil, ErrMediaNotFound
	}
	return media, err
}

// StorageNames lists the storages configured on the server, which the
// dashboard offers for the storage configs.
func (s *MediaService) StorageNames() []string { return s.storages.Names() }

func (s *MediaService) storageFor(visibility entities.MediaVisibility) (*storage.Storage, error) {
	key := ConfigMediaPublicStorage
	if visibility == entities.MediaVisibilityPrivate {
		key = ConfigMediaPrivateStorage
	}
	var name string
	if s.cfg.Storages != nil {
		name = strings.TrimSpace(s.cfg.Storages.String(key))
	}
	if name == "" {
		return nil, fmt.Errorf("%w: no storage selected for %s media", ErrStorageNotConfigured, visibility)
	}
	store, err := s.storages.Get(name)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrStorageNotConfigured, err)
	}
	return store, nil
}

func sameOwner(a, b *uuid.UUID) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return *a == *b
}

// normalizeMime lowercases a MIME type and drops parameters such as charset.
func normalizeMime(mimeType string) string {
	if i := strings.Index(mimeType, ";"); i >= 0 {
		mimeType = mimeType[:i]
	}
	return strings.ToLower(strings.TrimSpace(mimeType))
}

func mediaKindOf(mimeType string) entities.MediaKind {
	switch {
	case mimeType == "image/gif":
		return entities.MediaKindGIF
	case strings.HasPrefix(mimeType, "image/"):
		return entities.MediaKindImage
	case strings.HasPrefix(mimeType, "video/"):
		return entities.MediaKindVideo
	case strings.HasPrefix(mimeType, "audio/"):
		return entities.MediaKindAudio
	}
	return entities.MediaKindFile
}

func containsString(list []string, v string) bool {
	for _, item := range list {
		if item == v {
			return true
		}
	}
	return false
}
