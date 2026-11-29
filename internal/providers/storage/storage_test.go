package storage

import (
	"context"
	"net/url"
	"strings"
	"testing"
	"time"
)

func envFrom(vars map[string]string) func(string) string {
	return func(key string) string { return vars[key] }
}

func TestLoadFromEnv(t *testing.T) {
	t.Run("no bucket set yields an empty registry", func(t *testing.T) {
		reg, err := LoadFromEnv(envFrom(nil))
		if err != nil || len(reg.Names()) != 0 {
			t.Fatalf("names = %v, err = %v", reg.Names(), err)
		}
		if _, err := reg.Get(Oracle); err == nil {
			t.Fatal("Get on an empty registry succeeded")
		}
	})

	t.Run("each provider with a bucket is a storage named after it", func(t *testing.T) {
		reg, err := LoadFromEnv(envFrom(map[string]string{
			"S3_BUCKET":         "bucket-a",
			"S3_PUBLIC_URL":     "https://cdn.example.com",
			"ORACLE_BUCKET":     "bucket-b",
			"ORACLE_NAMESPACE":  "ns",
			"ORACLE_REGION":     "ap-singapore-1",
			"ORACLE_ACCESS_KEY": "k",
			"ORACLE_SECRET_KEY": "s",
		}))
		if err != nil {
			t.Fatal(err)
		}
		if got := strings.Join(reg.Names(), ","); got != "oracle,s3" {
			t.Fatalf("names = %q", got)
		}
		s3, _ := reg.Get(S3)
		if s3.Bucket != "bucket-a" {
			t.Fatalf("s3 bucket = %q", s3.Bucket)
		}
		if u, ok := s3.PublicURL("/profile_photo/a.jpg"); !ok || u != "https://cdn.example.com/profile_photo/a.jpg" {
			t.Fatalf("public URL = %q, %v", u, ok)
		}
		oracle, _ := reg.Get(Oracle)
		if _, ok := oracle.PublicURL("a.jpg"); ok {
			t.Fatal("a storage without PUBLIC_URL reported a public URL")
		}
	})

	t.Run("Oracle's S3 endpoint comes from its namespace and region", func(t *testing.T) {
		reg, err := LoadFromEnv(envFrom(map[string]string{
			"ORACLE_BUCKET": "media", "ORACLE_NAMESPACE": "axnamespace", "ORACLE_REGION": "ap-singapore-1",
			"ORACLE_ACCESS_KEY": "k", "ORACLE_SECRET_KEY": "s",
		}))
		if err != nil {
			t.Fatal(err)
		}
		oracle, _ := reg.Get(Oracle)
		signed, err := oracle.PresignGet(context.Background(), "a.jpg", time.Minute)
		if err != nil {
			t.Fatal(err)
		}
		if want := "https://axnamespace.compat.objectstorage.ap-singapore-1.oraclecloud.com/media/a.jpg"; !strings.HasPrefix(signed, want) {
			t.Fatalf("signed URL = %q, want it to start with %q", signed, want)
		}
	})

	t.Run("a provider's missing settings are named", func(t *testing.T) {
		_, err := LoadFromEnv(envFrom(map[string]string{"ORACLE_BUCKET": "media", "ORACLE_REGION": "ap-singapore-1"}))
		if err == nil || !strings.Contains(err.Error(), "ORACLE_NAMESPACE") || !strings.Contains(err.Error(), "ORACLE_SECRET_KEY") {
			t.Fatalf("err = %v, want it to name the missing settings", err)
		}
		_, err = LoadFromEnv(envFrom(map[string]string{"GCS_BUCKET": "media"}))
		if err == nil || !strings.Contains(err.Error(), "GCS_ACCESS_KEY") {
			t.Fatalf("err = %v, want it to name GCS_ACCESS_KEY", err)
		}
	})
}

// Signing happens locally, so the shape of the URLs can be checked without a
// network or real credentials.
func TestS3PresignedURLs(t *testing.T) {
	ctx := context.Background()
	cases := []struct {
		name     string
		opts     Options
		wantHost string
		wantPath string
	}{
		{
			name:     "AWS addresses the bucket in the hostname",
			opts:     Options{Bucket: "my-bucket", Region: "ap-southeast-1", AccessKey: "ak", SecretKey: "sk"},
			wantHost: "my-bucket.s3.ap-southeast-1.amazonaws.com",
			wantPath: "/profile_photo/a.jpg",
		},
		{
			name:     "a custom endpoint keeps its hostname and puts the bucket in the path",
			opts:     Options{Bucket: "my-bucket", Region: "ap-singapore-1", Endpoint: "https://ns.compat.objectstorage.ap-singapore-1.oraclecloud.com", AccessKey: "ak", SecretKey: "sk"},
			wantHost: "ns.compat.objectstorage.ap-singapore-1.oraclecloud.com",
			wantPath: "/my-bucket/profile_photo/a.jpg",
		},
		{
			name:     "Google Cloud Storage interoperability endpoint",
			opts:     Options{Bucket: "my-bucket", Region: "auto", Endpoint: "https://storage.googleapis.com", AccessKey: "GOOG1E", SecretKey: "sk"},
			wantHost: "storage.googleapis.com",
			wantPath: "/my-bucket/profile_photo/a.jpg",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			driver, err := newS3Driver(tc.opts)
			if err != nil {
				t.Fatal(err)
			}

			put, err := driver.PresignPut(ctx, PutRequest{Key: "profile_photo/a.jpg", ContentType: "image/jpeg", Size: 1234, Expires: 10 * time.Minute})
			if err != nil {
				t.Fatal(err)
			}
			u, err := url.Parse(put.URL)
			if err != nil {
				t.Fatal(err)
			}
			if u.Host != tc.wantHost || u.Path != tc.wantPath {
				t.Fatalf("upload URL = %s%s, want %s%s", u.Host, u.Path, tc.wantHost, tc.wantPath)
			}
			if put.Method != "PUT" || put.Headers["Content-Type"] != "image/jpeg" {
				t.Fatalf("method/headers = %s %v", put.Method, put.Headers)
			}
			// The declared type and size are part of the signature, so the
			// provider refuses an upload of any other type or length.
			signed := u.Query().Get("X-Amz-SignedHeaders")
			for _, header := range []string{"content-type", "content-length"} {
				if !strings.Contains(signed, header) {
					t.Fatalf("signed headers = %q, want %s included", signed, header)
				}
			}
			if got := u.Query().Get("X-Amz-Expires"); got != "600" {
				t.Fatalf("expiry = %q, want 600 seconds", got)
			}

			get, err := driver.PresignGet(ctx, "profile_photo/a.jpg", time.Hour)
			if err != nil {
				t.Fatal(err)
			}
			g, _ := url.Parse(get)
			if g.Host != tc.wantHost || g.Path != tc.wantPath || g.Query().Get("X-Amz-Signature") == "" {
				t.Fatalf("download URL = %s", get)
			}
		})
	}
}
