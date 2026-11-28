package storage

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/aws-sdk-go-v2/service/s3/types"
	"github.com/aws/smithy-go"
)

// s3Driver talks to any S3-compatible service.
type s3Driver struct {
	client    *s3.Client
	presigner *s3.PresignClient
	bucket    string
}

func newS3Driver(opts Options) (Driver, error) {
	region := opts.Region
	if region == "" {
		region = "us-east-1"
	}

	loadOpts := []func(*config.LoadOptions) error{config.WithRegion(region)}
	if opts.AccessKey != "" || opts.SecretKey != "" {
		loadOpts = append(loadOpts, config.WithCredentialsProvider(
			credentials.NewStaticCredentialsProvider(opts.AccessKey, opts.SecretKey, "")))
	}

	cfg, err := config.LoadDefaultConfig(context.Background(), loadOpts...)
	if err != nil {
		return nil, fmt.Errorf("load S3 config: %w", err)
	}

	client := s3.NewFromConfig(cfg, func(o *s3.Options) {
		if opts.Endpoint != "" {
			// Custom endpoint (Oracle, R2, MinIO, GCS): keep the hostname as
			// given and address the bucket in the path.
			o.BaseEndpoint = aws.String(opts.Endpoint)
			o.UsePathStyle = true
		}
	})

	return &s3Driver{
		client:    client,
		presigner: s3.NewPresignClient(client),
		bucket:    opts.Bucket,
	}, nil
}

func (d *s3Driver) PresignPut(ctx context.Context, req PutRequest) (*SignedRequest, error) {
	input := &s3.PutObjectInput{
		Bucket:      aws.String(d.bucket),
		Key:         aws.String(req.Key),
		ContentType: aws.String(req.ContentType),
	}
	if req.Size > 0 {
		// Signed into the URL: the provider rejects a body of any other length.
		input.ContentLength = aws.Int64(req.Size)
	}

	signed, err := d.presigner.PresignPutObject(ctx, input, s3.WithPresignExpires(req.Expires))
	if err != nil {
		return nil, fmt.Errorf("presign upload: %w", err)
	}
	return &SignedRequest{
		URL:     signed.URL,
		Method:  http.MethodPut,
		Headers: map[string]string{"Content-Type": req.ContentType},
	}, nil
}

func (d *s3Driver) PresignGet(ctx context.Context, key string, expires time.Duration) (string, error) {
	signed, err := d.presigner.PresignGetObject(ctx, &s3.GetObjectInput{
		Bucket: aws.String(d.bucket),
		Key:    aws.String(key),
	}, s3.WithPresignExpires(expires))
	if err != nil {
		return "", fmt.Errorf("presign download: %w", err)
	}
	return signed.URL, nil
}

func (d *s3Driver) Stat(ctx context.Context, key string) (ObjectInfo, error) {
	out, err := d.client.HeadObject(ctx, &s3.HeadObjectInput{
		Bucket: aws.String(d.bucket),
		Key:    aws.String(key),
	})
	if err != nil {
		if isNotFound(err) {
			return ObjectInfo{}, ErrObjectNotFound
		}
		return ObjectInfo{}, fmt.Errorf("stat object: %w", err)
	}
	return ObjectInfo{
		Size:        aws.ToInt64(out.ContentLength),
		ContentType: aws.ToString(out.ContentType),
	}, nil
}

func (d *s3Driver) Open(ctx context.Context, key string) (io.ReadCloser, error) {
	out, err := d.client.GetObject(ctx, &s3.GetObjectInput{
		Bucket: aws.String(d.bucket),
		Key:    aws.String(key),
	})
	if err != nil {
		if isNotFound(err) {
			return nil, ErrObjectNotFound
		}
		return nil, fmt.Errorf("open object: %w", err)
	}
	return out.Body, nil
}

func (d *s3Driver) Delete(ctx context.Context, key string) error {
	_, err := d.client.DeleteObject(ctx, &s3.DeleteObjectInput{
		Bucket: aws.String(d.bucket),
		Key:    aws.String(key),
	})
	if err != nil {
		return fmt.Errorf("delete object: %w", err)
	}
	return nil
}

func isNotFound(err error) bool {
	var noKey *types.NoSuchKey
	var notFound *types.NotFound
	if errors.As(err, &noKey) || errors.As(err, &notFound) {
		return true
	}
	var apiErr smithy.APIError
	if errors.As(err, &apiErr) {
		switch apiErr.ErrorCode() {
		case "NotFound", "NoSuchKey", "404":
			return true
		}
	}
	return false
}

func (d *s3Driver) CORS(ctx context.Context) ([]CORSRule, error) {
	out, err := d.client.GetBucketCors(ctx, &s3.GetBucketCorsInput{Bucket: aws.String(d.bucket)})
	if err != nil {
		var apiErr smithy.APIError
		if errors.As(err, &apiErr) && apiErr.ErrorCode() == "NoSuchCORSConfiguration" {
			return nil, nil
		}
		return nil, fmt.Errorf("read bucket CORS: %w", err)
	}
	rules := make([]CORSRule, 0, len(out.CORSRules))
	for _, r := range out.CORSRules {
		rules = append(rules, CORSRule{
			Origins: r.AllowedOrigins,
			Methods: r.AllowedMethods,
			Headers: r.AllowedHeaders,
			Expose:  r.ExposeHeaders,
			MaxAge:  time.Duration(aws.ToInt32(r.MaxAgeSeconds)) * time.Second,
		})
	}
	return rules, nil
}

func (d *s3Driver) SetCORS(ctx context.Context, rules []CORSRule) error {
	s3Rules := make([]types.CORSRule, 0, len(rules))
	for _, r := range rules {
		s3Rules = append(s3Rules, types.CORSRule{
			AllowedOrigins: r.Origins,
			AllowedMethods: r.Methods,
			AllowedHeaders: r.Headers,
			ExposeHeaders:  r.Expose,
			MaxAgeSeconds:  aws.Int32(int32(r.MaxAge / time.Second)),
		})
	}
	_, err := d.client.PutBucketCors(ctx, &s3.PutBucketCorsInput{
		Bucket:            aws.String(d.bucket),
		CORSConfiguration: &types.CORSConfiguration{CORSRules: s3Rules},
	})
	if err != nil {
		return fmt.Errorf("write bucket CORS: %w", err)
	}
	return nil
}
