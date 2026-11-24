package mapper

import "github.com/pipigendut/dating-backend/internal/entities"

// StorageURLProvider resolves the URL a client can load a media file from.
type StorageURLProvider interface {
	MediaURL(media *entities.Media) string
}

// photoURL returns the URL of a profile photo, or "" when it cannot be resolved.
func photoURL(p *entities.Photo, storage StorageURLProvider) string {
	if p == nil || storage == nil {
		return ""
	}
	return storage.MediaURL(p.Media)
}
