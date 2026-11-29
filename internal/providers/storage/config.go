package storage

import (
	"fmt"
	"strings"
)

// Provider codes. A storage is named after its provider, and every media row
// records that name, so a file is always read from the provider it was
// uploaded to.
const (
	S3     = "s3"
	GCS    = "gcs"
	Oracle = "oracle"
)

// Providers lists every provider this server knows, configured or not.
var Providers = []string{S3, GCS, Oracle}

// Options is the provider-independent configuration of one storage.
type Options struct {
	Bucket    string
	Region    string
	Endpoint  string
	AccessKey string
	SecretKey string
	PublicURL string
}

// provider reads one provider's settings from its <PREFIX>_* variables.
type provider struct {
	code    string
	prefix  string
	options func(get func(string) string) (Options, error)
}

// Every provider speaks the S3 API: AWS natively, Google Cloud Storage in its
// interoperability mode (HMAC keys) and Oracle Object Storage through its
// Amazon S3 Compatibility API (Customer Secret Keys).
var providers = []provider{
	{code: S3, prefix: "S3_", options: func(get func(string) string) (Options, error) {
		// S3_ENDPOINT is empty for AWS, or another S3-compatible service
		// (MinIO, R2). Empty keys use the host's AWS credentials.
		return Options{Region: get("REGION"), Endpoint: get("ENDPOINT"), AccessKey: get("ACCESS_KEY"), SecretKey: get("SECRET_KEY")}, nil
	}},
	{code: GCS, prefix: "GCS_", options: func(get func(string) string) (Options, error) {
		if err := require(get, "GCS_", "ACCESS_KEY", "SECRET_KEY"); err != nil {
			return Options{}, err
		}
		return Options{Region: "auto", Endpoint: "https://storage.googleapis.com", AccessKey: get("ACCESS_KEY"), SecretKey: get("SECRET_KEY")}, nil
	}},
	{code: Oracle, prefix: "ORACLE_", options: func(get func(string) string) (Options, error) {
		if err := require(get, "ORACLE_", "NAMESPACE", "REGION", "ACCESS_KEY", "SECRET_KEY"); err != nil {
			return Options{}, err
		}
		endpoint := fmt.Sprintf("https://%s.compat.objectstorage.%s.oraclecloud.com", get("NAMESPACE"), get("REGION"))
		return Options{Region: get("REGION"), Endpoint: endpoint, AccessKey: get("ACCESS_KEY"), SecretKey: get("SECRET_KEY")}, nil
	}},
}

func require(get func(string) string, prefix string, keys ...string) error {
	var missing []string
	for _, k := range keys {
		if get(k) == "" {
			missing = append(missing, prefix+k)
		}
	}
	if len(missing) > 0 {
		return fmt.Errorf("%s is required", strings.Join(missing, ", "))
	}
	return nil
}

// LoadFromEnv sets up each provider whose bucket is set:
//
//	S3_BUCKET, S3_REGION, S3_ENDPOINT (empty for AWS), S3_ACCESS_KEY,
//	S3_SECRET_KEY, S3_PUBLIC_URL
//	GCS_BUCKET, GCS_ACCESS_KEY, GCS_SECRET_KEY (HMAC), GCS_PUBLIC_URL
//	ORACLE_BUCKET, ORACLE_NAMESPACE, ORACLE_REGION, ORACLE_ACCESS_KEY,
//	ORACLE_SECRET_KEY (Customer Secret Key), ORACLE_PUBLIC_URL
//
// <PREFIX>PUBLIC_URL is the base URL under which the bucket's objects are
// publicly readable (its public URL or a CDN); empty serves every file through
// signed URLs. With no bucket set the registry is empty: the app still starts,
// and media uploads fail with a clear "not configured" error.
func LoadFromEnv(getenv func(string) string) (*Registry, error) {
	var storages []*Storage
	for _, p := range providers {
		get := func(key string) string { return strings.TrimSpace(getenv(p.prefix + key)) }
		bucket := get("BUCKET")
		if bucket == "" {
			continue
		}
		opts, err := p.options(get)
		if err != nil {
			return nil, fmt.Errorf("storage %q: %w", p.code, err)
		}
		opts.Bucket, opts.PublicURL = bucket, get("PUBLIC_URL")
		driver, err := newS3Driver(opts)
		if err != nil {
			return nil, fmt.Errorf("storage %q: %w", p.code, err)
		}
		storages = append(storages, &Storage{Name: p.code, Bucket: bucket, PublicBaseURL: opts.PublicURL, Driver: driver})
	}
	return NewRegistry(storages...), nil
}
