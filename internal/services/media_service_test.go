package services

import (
	"bytes"
	"context"
	"errors"
	"image"
	pngenc "image/png"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/pipigendut/dating-backend/internal/entities"
	"github.com/pipigendut/dating-backend/internal/providers/storage"
	"gorm.io/gorm"
)

// fakeMediaRepo is an in-memory MediaRepository.
type fakeMediaRepo struct {
	rows map[uuid.UUID]*entities.Media
	// referenced marks media a message still points at.
	referenced map[uuid.UUID]bool
}

func newFakeMediaRepo() *fakeMediaRepo {
	return &fakeMediaRepo{rows: map[uuid.UUID]*entities.Media{}, referenced: map[uuid.UUID]bool{}}
}

func (r *fakeMediaRepo) Create(_ context.Context, m *entities.Media) error {
	if m.ID == uuid.Nil {
		m.ID = uuid.New()
	}
	if m.CreatedAt.IsZero() {
		m.CreatedAt = time.Now()
	}
	cp := *m
	r.rows[m.ID] = &cp
	return nil
}

func (r *fakeMediaRepo) GetByID(_ context.Context, id uuid.UUID) (*entities.Media, error) {
	m, ok := r.rows[id]
	if !ok {
		return nil, gorm.ErrRecordNotFound
	}
	cp := *m
	return &cp, nil
}

func (r *fakeMediaRepo) SetBlurredPreview(_ context.Context, id uuid.UUID, preview string) error {
	if row, ok := r.rows[id]; ok {
		row.BlurredPreview = preview
	}
	return nil
}

func (r *fakeMediaRepo) Update(_ context.Context, m *entities.Media) error {
	cp := *m
	r.rows[m.ID] = &cp
	return nil
}

func (r *fakeMediaRepo) Delete(_ context.Context, id uuid.UUID) error {
	delete(r.rows, id)
	return nil
}

func (r *fakeMediaRepo) ListUnattachedBefore(_ context.Context, cutoff time.Time, _ int) ([]entities.Media, error) {
	var out []entities.Media
	for _, m := range r.rows {
		if m.AttachedAt == nil && m.CreatedAt.Before(cutoff) {
			out = append(out, *m)
		}
	}
	return out, nil
}

func (r *fakeMediaRepo) ListOrphanedChatAttachments(_ context.Context, cutoff time.Time, _ int) ([]entities.Media, error) {
	var out []entities.Media
	for _, m := range r.rows {
		if m.Purpose == entities.MediaPurposeChatAttachment && m.AttachedAt != nil && m.AttachedAt.Before(cutoff) && !r.referenced[m.ID] {
			out = append(out, *m)
		}
	}
	return out, nil
}

type fakeObject struct {
	data        []byte
	contentType string
}

// fakeDriver is an in-memory storage.Driver. Uploading is simulated with put.
type fakeDriver struct {
	name    string
	objects map[string]fakeObject
	lastPut storage.PutRequest
}

func newFakeDriver(name string) *fakeDriver {
	return &fakeDriver{name: name, objects: map[string]fakeObject{}}
}

func (d *fakeDriver) put(key, contentType string, data []byte) {
	d.objects[key] = fakeObject{data: data, contentType: contentType}
}

func (d *fakeDriver) PresignPut(_ context.Context, req storage.PutRequest) (*storage.SignedRequest, error) {
	d.lastPut = req
	return &storage.SignedRequest{
		URL:     "https://" + d.name + ".test/upload/" + req.Key,
		Method:  "PUT",
		Headers: map[string]string{"Content-Type": req.ContentType},
	}, nil
}

func (d *fakeDriver) PresignGet(_ context.Context, key string, _ time.Duration) (string, error) {
	return "https://" + d.name + ".test/signed/" + key + "?sig=x", nil
}

func (d *fakeDriver) Stat(_ context.Context, key string) (storage.ObjectInfo, error) {
	o, ok := d.objects[key]
	if !ok {
		return storage.ObjectInfo{}, storage.ErrObjectNotFound
	}
	return storage.ObjectInfo{Size: int64(len(o.data)), ContentType: o.contentType}, nil
}

func (d *fakeDriver) Open(_ context.Context, key string) (io.ReadCloser, error) {
	o, ok := d.objects[key]
	if !ok {
		return nil, storage.ErrObjectNotFound
	}
	return io.NopCloser(bytes.NewReader(o.data)), nil
}

func (d *fakeDriver) Delete(_ context.Context, key string) error {
	delete(d.objects, key)
	return nil
}

// Minimal byte sequences the content sniffer recognises.
var (
	jpegBytes = append([]byte{0xFF, 0xD8, 0xFF, 0xE0}, bytes.Repeat([]byte{0}, 64)...)
	gifBytes  = append([]byte("GIF89a"), bytes.Repeat([]byte{0}, 64)...)
	htmlBytes = []byte("<html><body>not an image</body></html>")
)

type mediaFixture struct {
	svc     *MediaService
	repo    *fakeMediaRepo
	public  *fakeDriver
	private *fakeDriver
}

// newMediaFixture wires a service with a public storage that has a public URL
// and a private storage that does not.
func newMediaFixture() mediaFixture {
	f := mediaFixture{
		repo:    newFakeMediaRepo(),
		public:  newFakeDriver("pub"),
		private: newFakeDriver("priv"),
	}
	registry := storage.NewRegistry(
		&storage.Storage{Name: "pub", Bucket: "pub-bucket", PublicBaseURL: "https://cdn.test/", Driver: f.public},
		&storage.Storage{Name: "priv", Bucket: "priv-bucket", Driver: f.private},
	)
	f.svc = NewMediaService(f.repo, registry, MediaConfig{Storages: storagesFor("pub", "priv")})
	return f
}

// upload runs create -> simulated PUT -> complete for the given owner.
func (f mediaFixture) upload(t *testing.T, owner *uuid.UUID, purpose entities.MediaPurpose, mime string, data []byte) *entities.Media {
	t.Helper()
	ctx := context.Background()
	ticket, err := f.svc.CreateUpload(ctx, owner, CreateUploadInput{Purpose: purpose, MimeType: mime, SizeBytes: int64(len(data))})
	if err != nil {
		t.Fatalf("CreateUpload: %v", err)
	}
	f.driverFor(ticket.Media).put(ticket.Media.ObjectKey, mime, data)
	media, err := f.svc.CompleteUpload(ctx, owner, ticket.Media.ID, MediaMeta{})
	if err != nil {
		t.Fatalf("CompleteUpload: %v", err)
	}
	return media
}

func (f mediaFixture) driverFor(m *entities.Media) *fakeDriver {
	if m.Storage == "priv" {
		return f.private
	}
	return f.public
}

func TestCreateUploadAppliesPolicy(t *testing.T) {
	ctx := context.Background()
	user := uuid.New()

	cases := []struct {
		name    string
		owner   *uuid.UUID
		in      CreateUploadInput
		wantErr error
	}{
		{"profile photo jpeg", &user, CreateUploadInput{entities.MediaPurposeProfilePhoto, "image/jpeg", 1000}, nil},
		{"mime parameters and case are normalised", &user, CreateUploadInput{entities.MediaPurposeProfilePhoto, "Image/JPEG; charset=binary", 1000}, nil},
		{"anonymous profile photo is allowed", nil, CreateUploadInput{entities.MediaPurposeProfilePhoto, "image/png", 1000}, nil},
		{"chat photo", &user, CreateUploadInput{entities.MediaPurposeChatAttachment, "image/jpeg", 5 * megabyte}, nil},
		{"chat video is refused", &user, CreateUploadInput{entities.MediaPurposeChatAttachment, "video/mp4", 1000}, ErrUnsupportedMediaType},
		{"chat attachment over 10 MB", &user, CreateUploadInput{entities.MediaPurposeChatAttachment, "image/jpeg", 10*megabyte + 1}, ErrMediaTooLarge},
		{"chat gif", &user, CreateUploadInput{entities.MediaPurposeChatAttachment, "image/gif", 1000}, nil},
		{"video is not a profile photo", &user, CreateUploadInput{entities.MediaPurposeProfilePhoto, "video/mp4", 1000}, ErrUnsupportedMediaType},
		{"executable is rejected", &user, CreateUploadInput{entities.MediaPurposeChatAttachment, "application/x-msdownload", 1000}, ErrUnsupportedMediaType},
		{"over the size limit", &user, CreateUploadInput{entities.MediaPurposeProfilePhoto, "image/jpeg", 10*megabyte + 1}, ErrMediaTooLarge},
		{"size is required", &user, CreateUploadInput{entities.MediaPurposeProfilePhoto, "image/jpeg", 0}, ErrInvalidMedia},
		{"unknown purpose", &user, CreateUploadInput{"wallpaper", "image/jpeg", 1000}, ErrUnknownMediaPurpose},
		{"anonymous chat upload is forbidden", nil, CreateUploadInput{entities.MediaPurposeChatAttachment, "image/jpeg", 1000}, ErrMediaForbidden},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newMediaFixture()
			ticket, err := f.svc.CreateUpload(ctx, tc.owner, tc.in)
			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("err = %v, want %v", err, tc.wantErr)
			}
			if tc.wantErr != nil {
				if len(f.repo.rows) != 0 {
					t.Fatalf("a rejected request left %d media row(s)", len(f.repo.rows))
				}
				return
			}
			if ticket.Media.Status != entities.MediaStatusPending {
				t.Fatalf("status = %s, want pending", ticket.Media.Status)
			}
			if ticket.UploadURL == "" || ticket.Method != "PUT" || ticket.Headers["Content-Type"] == "" {
				t.Fatalf("incomplete ticket: %+v", ticket)
			}
		})
	}
}

func TestUploadRoutesByVisibility(t *testing.T) {
	f := newMediaFixture()
	user := uuid.New()

	photo := f.upload(t, &user, entities.MediaPurposeProfilePhoto, "image/jpeg", jpegBytes)
	if photo.Storage != "pub" || photo.Bucket != "pub-bucket" || photo.Visibility != entities.MediaVisibilityPublic {
		t.Fatalf("profile photo stored as %s/%s (%s), want the public storage", photo.Storage, photo.Bucket, photo.Visibility)
	}
	if photo.Kind != entities.MediaKindImage || !strings.HasSuffix(photo.ObjectKey, ".jpg") || !strings.HasPrefix(photo.ObjectKey, "public/profile_photo/") {
		t.Fatalf("unexpected kind/key: %s %s", photo.Kind, photo.ObjectKey)
	}
	if got, want := f.svc.MediaURL(photo), "https://cdn.test/"+photo.ObjectKey; got != want {
		t.Fatalf("public URL = %q, want %q", got, want)
	}

	attachment := f.upload(t, &user, entities.MediaPurposeChatAttachment, "image/gif", gifBytes)
	if attachment.Storage != "priv" || attachment.Visibility != entities.MediaVisibilityPrivate || attachment.Kind != entities.MediaKindGIF {
		t.Fatalf("chat attachment stored as %s (%s, %s), want the private storage", attachment.Storage, attachment.Visibility, attachment.Kind)
	}
	if !strings.HasPrefix(attachment.ObjectKey, "private/chat_attachment/") || !strings.HasSuffix(attachment.ObjectKey, ".gif") {
		t.Fatalf("chat attachment key = %s, want it under private/, as a .gif", attachment.ObjectKey)
	}
	if url := f.svc.MediaURL(attachment); !strings.Contains(url, "/signed/") {
		t.Fatalf("private media URL = %q, want a signed URL", url)
	}
}

// Every file sits under its visibility, so opening public/ to the world
// (an Oracle pre-authenticated request, an S3 bucket policy) never exposes a
// private file.
func TestObjectKeysStartWithVisibility(t *testing.T) {
	f := newMediaFixture()
	user := uuid.New()
	for purpose, policy := range mediaPolicies {
		in := CreateUploadInput{Purpose: purpose, MimeType: policy.MimeTypes[0], SizeBytes: 100}
		var ticket *UploadTicket
		var err error
		if policy.AdminOnly {
			ticket, err = f.svc.CreateAdminUpload(context.Background(), in)
		} else {
			ticket, err = f.svc.CreateUpload(context.Background(), &user, in)
		}
		if err != nil {
			t.Fatalf("%s: %v", purpose, err)
		}
		if want := string(policy.Visibility) + "/" + string(purpose) + "/"; !strings.HasPrefix(ticket.Media.ObjectKey, want) {
			t.Fatalf("%s key = %s, want it under %s", purpose, ticket.Media.ObjectKey, want)
		}
	}
}

func TestPublicMediaFallsBackToSignedURLWithoutPublicBase(t *testing.T) {
	repo, driver := newFakeMediaRepo(), newFakeDriver("solo")
	svc := NewMediaService(repo, storage.NewRegistry(&storage.Storage{Name: "solo", Bucket: "b", Driver: driver}),
		MediaConfig{Storages: storagesFor("solo", "solo")})
	f := mediaFixture{svc: svc, repo: repo, public: driver, private: driver}

	user := uuid.New()
	photo := f.upload(t, &user, entities.MediaPurposeProfilePhoto, "image/jpeg", jpegBytes)
	if url := svc.MediaURL(photo); !strings.Contains(url, "/signed/") {
		t.Fatalf("URL = %q, want a signed URL because the storage has no public base URL", url)
	}
}

func TestPresignIsBoundToDeclaredTypeAndSize(t *testing.T) {
	f := newMediaFixture()
	user := uuid.New()
	if _, err := f.svc.CreateUpload(context.Background(), &user, CreateUploadInput{entities.MediaPurposeProfilePhoto, "image/png", 4321}); err != nil {
		t.Fatal(err)
	}
	if f.public.lastPut.ContentType != "image/png" || f.public.lastPut.Size != 4321 {
		t.Fatalf("presign request = %+v, want the declared type and size", f.public.lastPut)
	}
}

func TestCompleteUpload(t *testing.T) {
	ctx := context.Background()
	user, other := uuid.New(), uuid.New()

	t.Run("fails until the file is uploaded", func(t *testing.T) {
		f := newMediaFixture()
		ticket, _ := f.svc.CreateUpload(ctx, &user, CreateUploadInput{entities.MediaPurposeProfilePhoto, "image/jpeg", 100})
		if _, err := f.svc.CompleteUpload(ctx, &user, ticket.Media.ID, MediaMeta{}); !errors.Is(err, ErrUploadIncomplete) {
			t.Fatalf("err = %v, want ErrUploadIncomplete", err)
		}
	})

	t.Run("records the real size and metadata", func(t *testing.T) {
		f := newMediaFixture()
		ticket, _ := f.svc.CreateUpload(ctx, &user, CreateUploadInput{entities.MediaPurposeProfilePhoto, "image/jpeg", int64(len(jpegBytes))})
		f.public.put(ticket.Media.ObjectKey, "image/jpeg", jpegBytes)
		w, h := 800, 600
		media, err := f.svc.CompleteUpload(ctx, &user, ticket.Media.ID, MediaMeta{Width: &w, Height: &h})
		if err != nil {
			t.Fatal(err)
		}
		if media.Status != entities.MediaStatusReady || media.SizeBytes != int64(len(jpegBytes)) || *media.Width != 800 || *media.Height != 600 {
			t.Fatalf("unexpected media after completion: %+v", media)
		}
	})

	t.Run("another user cannot complete it", func(t *testing.T) {
		f := newMediaFixture()
		ticket, _ := f.svc.CreateUpload(ctx, &user, CreateUploadInput{entities.MediaPurposeProfilePhoto, "image/jpeg", 100})
		f.public.put(ticket.Media.ObjectKey, "image/jpeg", jpegBytes)
		if _, err := f.svc.CompleteUpload(ctx, &other, ticket.Media.ID, MediaMeta{}); !errors.Is(err, ErrMediaForbidden) {
			t.Fatalf("err = %v, want ErrMediaForbidden", err)
		}
		if _, err := f.svc.CompleteUpload(ctx, nil, ticket.Media.ID, MediaMeta{}); !errors.Is(err, ErrMediaForbidden) {
			t.Fatalf("anonymous err = %v, want ErrMediaForbidden", err)
		}
	})

	rejected := []struct {
		name        string
		contentType string
		data        []byte
	}{
		{"content that is not an image", "image/jpeg", htmlBytes},
		{"a different content type than declared", "image/png", jpegBytes},
		{"an empty file", "image/jpeg", nil},
		{"a file over the limit", "image/jpeg", append(append([]byte{}, jpegBytes...), make([]byte, 10*megabyte)...)},
	}
	for _, tc := range rejected {
		t.Run("rejects and deletes "+tc.name, func(t *testing.T) {
			f := newMediaFixture()
			ticket, _ := f.svc.CreateUpload(ctx, &user, CreateUploadInput{entities.MediaPurposeProfilePhoto, "image/jpeg", 100})
			f.public.put(ticket.Media.ObjectKey, tc.contentType, tc.data)

			if _, err := f.svc.CompleteUpload(ctx, &user, ticket.Media.ID, MediaMeta{}); !errors.Is(err, ErrInvalidMedia) {
				t.Fatalf("err = %v, want ErrInvalidMedia", err)
			}
			if len(f.public.objects) != 0 || len(f.repo.rows) != 0 {
				t.Fatalf("rejected upload left %d object(s) and %d row(s)", len(f.public.objects), len(f.repo.rows))
			}
		})
	}
}

func TestAttach(t *testing.T) {
	ctx := context.Background()
	user, other := uuid.New(), uuid.New()

	t.Run("owner attaches ready media", func(t *testing.T) {
		f := newMediaFixture()
		media := f.upload(t, &user, entities.MediaPurposeProfilePhoto, "image/jpeg", jpegBytes)
		got, err := f.svc.Attach(ctx, media.ID, user, entities.MediaPurposeProfilePhoto)
		if err != nil || got.AttachedAt == nil {
			t.Fatalf("Attach: media = %+v, err = %v", got, err)
		}
	})

	t.Run("anonymous upload is claimed by the registering user", func(t *testing.T) {
		f := newMediaFixture()
		media := f.upload(t, nil, entities.MediaPurposeProfilePhoto, "image/jpeg", jpegBytes)
		got, err := f.svc.Attach(ctx, media.ID, user, entities.MediaPurposeProfilePhoto)
		if err != nil || got.OwnerID == nil || *got.OwnerID != user {
			t.Fatalf("Attach: media = %+v, err = %v", got, err)
		}
		// Once claimed, nobody else can take it.
		if _, err := f.svc.Attach(ctx, media.ID, other, entities.MediaPurposeProfilePhoto); !errors.Is(err, ErrMediaForbidden) {
			t.Fatalf("second claim err = %v, want ErrMediaForbidden", err)
		}
	})

	t.Run("someone else's media is refused", func(t *testing.T) {
		f := newMediaFixture()
		media := f.upload(t, &user, entities.MediaPurposeProfilePhoto, "image/jpeg", jpegBytes)
		if _, err := f.svc.Attach(ctx, media.ID, other, entities.MediaPurposeProfilePhoto); !errors.Is(err, ErrMediaForbidden) {
			t.Fatalf("err = %v, want ErrMediaForbidden", err)
		}
	})

	t.Run("media uploaded for another purpose is refused", func(t *testing.T) {
		f := newMediaFixture()
		media := f.upload(t, &user, entities.MediaPurposeChatAttachment, "image/jpeg", jpegBytes)
		if _, err := f.svc.Attach(ctx, media.ID, user, entities.MediaPurposeProfilePhoto); !errors.Is(err, ErrInvalidMedia) {
			t.Fatalf("err = %v, want ErrInvalidMedia", err)
		}
	})

	t.Run("an unfinished upload is refused", func(t *testing.T) {
		f := newMediaFixture()
		ticket, _ := f.svc.CreateUpload(ctx, &user, CreateUploadInput{entities.MediaPurposeProfilePhoto, "image/jpeg", 100})
		if _, err := f.svc.Attach(ctx, ticket.Media.ID, user, entities.MediaPurposeProfilePhoto); !errors.Is(err, ErrMediaNotReady) {
			t.Fatalf("err = %v, want ErrMediaNotReady", err)
		}
	})

	t.Run("unknown media", func(t *testing.T) {
		f := newMediaFixture()
		if _, err := f.svc.Attach(ctx, uuid.New(), user, entities.MediaPurposeProfilePhoto); !errors.Is(err, ErrMediaNotFound) {
			t.Fatalf("err = %v, want ErrMediaNotFound", err)
		}
	})
}

func TestExternalMedia(t *testing.T) {
	ctx := context.Background()
	f := newMediaFixture()
	user := uuid.New()

	const picture = "https://lh3.googleusercontent.com/a/abc"
	media, err := f.svc.CreateExternal(ctx, &user, entities.MediaPurposeProfilePhoto, picture)
	if err != nil {
		t.Fatal(err)
	}
	if got := f.svc.MediaURL(media); got != picture {
		t.Fatalf("URL = %q, want the external URL unchanged", got)
	}
	if _, err := f.svc.Open(ctx, media); !errors.Is(err, ErrInvalidMedia) {
		t.Fatalf("Open err = %v, want ErrInvalidMedia", err)
	}
	// Deleting it removes the row and touches no storage.
	if err := f.svc.Delete(ctx, media); err != nil || len(f.repo.rows) != 0 {
		t.Fatalf("Delete err = %v, rows = %d", err, len(f.repo.rows))
	}

	if _, err := f.svc.CreateExternal(ctx, &user, entities.MediaPurposeProfilePhoto, "users/1/a.jpg"); !errors.Is(err, ErrInvalidMedia) {
		t.Fatalf("relative URL err = %v, want ErrInvalidMedia", err)
	}
}

func TestDeleteRemovesRowAndObject(t *testing.T) {
	f := newMediaFixture()
	user := uuid.New()
	media := f.upload(t, &user, entities.MediaPurposeProfilePhoto, "image/jpeg", jpegBytes)

	if err := f.svc.DeleteByID(context.Background(), media.ID); err != nil {
		t.Fatal(err)
	}
	if len(f.repo.rows) != 0 || len(f.public.objects) != 0 {
		t.Fatalf("left %d row(s) and %d object(s)", len(f.repo.rows), len(f.public.objects))
	}
	// Deleting again is not an error.
	if err := f.svc.DeleteByID(context.Background(), media.ID); err != nil {
		t.Fatalf("second delete: %v", err)
	}
}

// storageChoice stands in for the app configs that choose the storages.
type storageChoice map[string]string

func (c storageChoice) String(key string) string { return c[key] }

func storagesFor(public, private string) storageChoice {
	return storageChoice{ConfigMediaPublicStorage: public, ConfigMediaPrivateStorage: private}
}

// A file written to one storage stays readable after an admin points new
// uploads at another: the media row remembers where it lives.
func TestSwitchingDefaultStorageKeepsOldMediaReadable(t *testing.T) {
	repo := newFakeMediaRepo()
	oldDriver, newDriver := newFakeDriver("old"), newFakeDriver("new")
	registry := storage.NewRegistry(
		&storage.Storage{Name: "old", Bucket: "old-bucket", PublicBaseURL: "https://old.test", Driver: oldDriver},
		&storage.Storage{Name: "new", Bucket: "new-bucket", PublicBaseURL: "https://new.test", Driver: newDriver},
	)
	user := uuid.New()

	choice := storagesFor("old", "old")
	svc := NewMediaService(repo, registry, MediaConfig{Storages: choice})
	before := mediaFixture{svc: svc, repo: repo, public: oldDriver, private: oldDriver}
	first := before.upload(t, &user, entities.MediaPurposeProfilePhoto, "image/jpeg", jpegBytes)

	// The admin switches; the same running service follows.
	choice[ConfigMediaPublicStorage], choice[ConfigMediaPrivateStorage] = "new", "new"
	after := mediaFixture{svc: svc, repo: repo, public: newDriver, private: newDriver}
	second := after.upload(t, &user, entities.MediaPurposeProfilePhoto, "image/jpeg", jpegBytes)

	if got := after.svc.MediaURL(first); !strings.HasPrefix(got, "https://old.test/") {
		t.Fatalf("old media URL = %q, want it served from the old storage", got)
	}
	if got := after.svc.MediaURL(second); !strings.HasPrefix(got, "https://new.test/") {
		t.Fatalf("new media URL = %q, want it served from the new storage", got)
	}
	if body, err := after.svc.Open(context.Background(), first); err != nil {
		t.Fatalf("old media not readable: %v", err)
	} else {
		_ = body.Close()
	}
}

func TestUploadFailsClearlyWithoutStorage(t *testing.T) {
	svc := NewMediaService(newFakeMediaRepo(), storage.NewRegistry(), MediaConfig{})
	user := uuid.New()
	_, err := svc.CreateUpload(context.Background(), &user, CreateUploadInput{entities.MediaPurposeProfilePhoto, "image/jpeg", 100})
	if !errors.Is(err, ErrStorageNotConfigured) {
		t.Fatalf("err = %v, want ErrStorageNotConfigured", err)
	}
}

func TestPurgeUnused(t *testing.T) {
	ctx := context.Background()
	f := newMediaFixture()
	user := uuid.New()

	attached := f.upload(t, &user, entities.MediaPurposeProfilePhoto, "image/jpeg", jpegBytes)
	if _, err := f.svc.Attach(ctx, attached.ID, user, entities.MediaPurposeProfilePhoto); err != nil {
		t.Fatal(err)
	}
	abandoned := f.upload(t, &user, entities.MediaPurposeProfilePhoto, "image/jpeg", jpegBytes)
	neverUploaded, _ := f.svc.CreateUpload(ctx, nil, CreateUploadInput{entities.MediaPurposeProfilePhoto, "image/jpeg", 100})
	recent := f.upload(t, &user, entities.MediaPurposeProfilePhoto, "image/jpeg", jpegBytes)

	// Age everything except the recent upload.
	old := time.Now().Add(-48 * time.Hour)
	for _, id := range []uuid.UUID{attached.ID, abandoned.ID, neverUploaded.Media.ID} {
		f.repo.rows[id].CreatedAt = old
	}

	// Two chat attachments attached long ago: one whose message still exists,
	// one whose message was deleted with its conversation.
	longAgo := time.Now().Add(-72 * time.Hour)
	inMessage := f.upload(t, &user, entities.MediaPurposeChatAttachment, "image/jpeg", jpegBytes)
	orphaned := f.upload(t, &user, entities.MediaPurposeChatAttachment, "image/gif", gifBytes)
	for _, id := range []uuid.UUID{inMessage.ID, orphaned.ID} {
		f.repo.rows[id].AttachedAt = &longAgo
		f.repo.rows[id].CreatedAt = old
	}
	f.repo.referenced[inMessage.ID] = true

	removed, err := f.svc.PurgeUnused(ctx, 24*time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if removed != 3 {
		t.Fatalf("removed = %d, want 3 (abandoned, never-uploaded, orphaned attachment)", removed)
	}
	if _, ok := f.repo.rows[inMessage.ID]; !ok {
		t.Fatal("an attachment still used by a message was purged")
	}
	if _, ok := f.private.objects[orphaned.ObjectKey]; ok {
		t.Fatal("the orphaned attachment's object was left in storage")
	}
	if _, ok := f.repo.rows[attached.ID]; !ok {
		t.Fatal("media in use was purged")
	}
	if _, ok := f.repo.rows[recent.ID]; !ok {
		t.Fatal("a recent upload was purged before its grace period")
	}
	if _, ok := f.public.objects[abandoned.ObjectKey]; ok {
		t.Fatal("the abandoned upload's object was left in storage")
	}
}

// A blurred preview is made from the file once, then read from the row.
func TestBlurredPreviewIsMadeOnceAndKept(t *testing.T) {
	ctx := context.Background()
	f := newMediaFixture()
	owner := uuid.New()
	var png bytes.Buffer
	img := image.NewRGBA(image.Rect(0, 0, 40, 50))
	for i := range img.Pix {
		img.Pix[i] = 0x80
	}
	if err := pngenc.Encode(&png, img); err != nil {
		t.Fatal(err)
	}
	media := f.upload(t, &owner, entities.MediaPurposeProfilePhoto, "image/png", png.Bytes())

	first, err := f.svc.BlurredPreview(ctx, media)
	if err != nil || !strings.HasPrefix(first, "data:image/jpeg;base64,") {
		t.Fatalf("preview %q, %v", first, err)
	}
	stored := f.repo.rows[media.ID]
	if stored.BlurredPreview != first {
		t.Fatal("the preview was not stored")
	}

	// The file is gone: the stored preview still answers.
	if err := f.driverFor(media).Delete(ctx, media.ObjectKey); err != nil {
		t.Fatal(err)
	}
	again, err := f.svc.BlurredPreview(ctx, stored)
	if err != nil || again != first {
		t.Fatalf("second call: %q, %v; want the stored preview", again, err)
	}

	if p, err := f.svc.BlurredPreview(ctx, &entities.Media{Kind: entities.MediaKindGIF, Status: entities.MediaStatusReady}); p != "" || err != nil {
		t.Fatalf("a GIF got a preview: %q, %v", p, err)
	}
}
