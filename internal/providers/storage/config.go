package storage

import (
	"fmt"
	"strings"
)

// Options is the provider-independent configuration of one storage.
type Options struct {
	Bucket    string
	Region    string
	Endpoint  string
	AccessKey string
	SecretKey string
	PublicURL string
}

// DriverFactory builds a Driver from Options.
type DriverFactory func(opts Options) (Driver, error)

// drivers maps a STORAGE_<NAME>_DRIVER value to its factory. To support a new
// provider family, implement Driver and register it here.
var drivers = map[string]DriverFactory{
	// "s3" speaks the S3 API, which covers AWS S3, Oracle Object Storage,
	// Cloudflare R2, MinIO and Google Cloud Storage (interoperability mode with
	// HMAC keys and endpoint https://storage.googleapis.com).
	"s3": newS3Driver,
}

// LoadFromEnv builds the Registry from environment variables:
//
//	STORAGES=main,archive            names of the storages to configure
//	STORAGE_MAIN_DRIVER=s3
//	STORAGE_MAIN_BUCKET=...
//	STORAGE_MAIN_REGION=...
//	STORAGE_MAIN_ENDPOINT=...        empty for AWS S3
//	STORAGE_MAIN_ACCESS_KEY=...
//	STORAGE_MAIN_SECRET_KEY=...
//	STORAGE_MAIN_PUBLIC_URL=...      empty when the bucket is not public
//
// An empty STORAGES yields an empty registry: the app still starts, and media
// uploads fail with a clear "not configured" error.
func LoadFromEnv(getenv func(string) string) (*Registry, error) {
	var storages []*Storage
	for _, raw := range strings.Split(getenv("STORAGES"), ",") {
		name := strings.ToLower(strings.TrimSpace(raw))
		if name == "" {
			continue
		}
		prefix := "STORAGE_" + envName(name) + "_"
		get := func(key string) string { return strings.TrimSpace(getenv(prefix + key)) }

		driverName := strings.ToLower(get("DRIVER"))
		if driverName == "" {
			driverName = "s3"
		}
		factory, ok := drivers[driverName]
		if !ok {
			return nil, fmt.Errorf("storage %q: unknown driver %q", name, driverName)
		}

		opts := Options{
			Bucket:    get("BUCKET"),
			Region:    get("REGION"),
			Endpoint:  get("ENDPOINT"),
			AccessKey: get("ACCESS_KEY"),
			SecretKey: get("SECRET_KEY"),
			PublicURL: get("PUBLIC_URL"),
		}
		if opts.Bucket == "" {
			return nil, fmt.Errorf("storage %q: %sBUCKET is required", name, prefix)
		}

		driver, err := factory(opts)
		if err != nil {
			return nil, fmt.Errorf("storage %q: %w", name, err)
		}
		storages = append(storages, &Storage{
			Name:          name,
			Bucket:        opts.Bucket,
			PublicBaseURL: opts.PublicURL,
			Driver:        driver,
		})
	}
	return NewRegistry(storages...), nil
}

// envName turns a storage name into its environment variable segment:
// "user-media" -> "USER_MEDIA".
func envName(name string) string {
	return strings.ToUpper(strings.NewReplacer("-", "_", ".", "_").Replace(name))
}
