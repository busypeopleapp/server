package storer

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	s3types "github.com/aws/aws-sdk-go-v2/service/s3/types"
	smithy "github.com/aws/smithy-go"

	"busypeople.tech/server/internal/pkg/db/repository"
)

// defaultS3Region is the placeholder region used when none is configured.
// SigV4 always needs a region string in its credential scope; MinIO and
// most non-AWS providers do not care about the value but cannot accept an
// empty one. AWS S3 itself ignores it for region-less buckets and rejects
// it for region-bound buckets — so AWS users should always set the
// setting explicitly.
const defaultS3Region = "us-east-1"

// S3PartSize is the size of the chunks [S3.Put] buffers and sends. A body
// that fits in one chunk goes up in a single PutObject; a longer one goes
// up as a multipart upload of chunks of this size. It is above S3's 5 MiB
// minimum part size, and with S3's 10,000-part cap it bounds an object at
// about 78 GiB. It is also the memory one in-flight Put holds.
const S3PartSize = 8 << 20

// S3 is a [Driver] backed by an S3-compatible object store. It works
// against AWS S3 out of the box and against generic S3-API providers
// (MinIO, Cloudflare R2, Backblaze B2, ...) by setting the optional
// `endpoint` (and `use_path_style` for MinIO).
type S3 struct {
	client *s3.Client
	bucket string
}

// S3Settings is the S3 driver configuration.
type S3Settings struct {
	Bucket       string `json:"bucket"`
	Region       string `json:"region,omitempty"`
	Endpoint     string `json:"endpoint"`
	AccessKey    string `json:"access_key"`
	SecretKey    string `json:"secret_key"`
	UsePathStyle bool   `json:"use_path_style"`
}

// NewS3 creates an S3 driver from a [DriverConfig]. The config's Type
// must be [repository.StorageTypeS3]; Settings is JSON-decoded into an
// [S3Settings] struct:
//
//	bucket          required, target bucket name.
//	region          optional, defaults to defaultS3Region. AWS proper
//	                wants the actual region; MinIO and most other
//	                providers accept any non-empty string because SigV4
//	                still needs *some* region in the credential scope.
//	endpoint        optional, override the AWS endpoint URL — set this
//	                for MinIO, R2, B2, etc. (e.g. "https://minio.local").
//	access_key      optional, static access key id. When unset, the AWS
//	                SDK's default credential chain is used (env vars,
//	                shared config, IAM role ...).
//	secret_key      optional, paired with access_key.
//	use_path_style  optional JSON bool. Defaults to false (virtual-
//	                hosted-style URLs); set true for MinIO and most
//	                non-AWS providers.
func NewS3(ctx context.Context, cfg DriverConfig) (*S3, error) {
	if cfg.Type != repository.StorageTypeS3 {
		return nil, fmt.Errorf("expected driver type %q, got %q", repository.StorageTypeS3, cfg.Type)
	}
	s, err := parseS3Settings(cfg.Settings)
	if err != nil {
		return nil, fmt.Errorf("parse s3 settings: %w", err)
	}

	awsCfg, err := buildAWSConfig(s)
	if err != nil {
		return nil, fmt.Errorf("build aws config: %w", err)
	}

	client := s3.NewFromConfig(awsCfg, func(o *s3.Options) {
		if s.Endpoint != "" {
			o.BaseEndpoint = aws.String(s.Endpoint)
		}
		o.UsePathStyle = s.UsePathStyle
		// Objects uploaded in parts carry a composite checksum the SDK
		// cannot check on a read: it skips it and would warn on each one.
		// Single-part objects are still checked.
		o.DisableLogOutputChecksumValidationSkipped = true
	})
	inst := &S3{client: client, bucket: s.Bucket}
	if err = inst.startupCheck(ctx); err != nil {
		return nil, fmt.Errorf("startup check: %w", err)
	}
	return inst, nil
}

// Delete implements [Driver]. Removing a missing key is not an error.
func (s *S3) Delete(ctx context.Context, path string) error {
	if path == "" {
		return fmt.Errorf("%w: empty path", ErrUnsafePath)
	}
	if _, err := s.client.DeleteObject(ctx, &s3.DeleteObjectInput{
		Bucket: aws.String(s.bucket),
		Key:    aws.String(path),
	}); err != nil {
		// S3 DeleteObject is already idempotent server-side, but some
		// providers return 404 for missing keys; treat that as success.
		if isS3NotFound(err) {
			return nil
		}
		return fmt.Errorf("delete %q: %w", path, err)
	}
	return nil
}

// Exists implements [Driver]. Uses HeadObject so the body is not fetched.
func (s *S3) Exists(ctx context.Context, path string) (bool, error) {
	if path == "" {
		return false, fmt.Errorf("%w: empty path", ErrUnsafePath)
	}
	if _, err := s.client.HeadObject(ctx, &s3.HeadObjectInput{
		Bucket: aws.String(s.bucket),
		Key:    aws.String(path),
	}); err != nil {
		if isS3NotFound(err) {
			return false, nil
		}
		return false, fmt.Errorf("head %q: %w", path, err)
	}
	return true, nil
}

// Get implements [Driver]. Returns the object body; the caller must Close it.
func (s *S3) Get(ctx context.Context, path string) (io.ReadCloser, error) {
	if path == "" {
		return nil, fmt.Errorf("%w: empty path", ErrUnsafePath)
	}
	out, err := s.client.GetObject(ctx, &s3.GetObjectInput{
		Bucket: aws.String(s.bucket),
		Key:    aws.String(path),
	})
	if err != nil {
		return nil, fmt.Errorf("get %q: %w", path, err)
	}
	return out.Body, nil
}

// Put implements [Driver]. Overwrites any object already at the given key.
//
// The content is buffered [S3PartSize] bytes at a time rather than handed
// to the SDK as is. Callers stream request bodies, which are unseekable and
// of unknown length, and the SDK can only send such a body over TLS with a
// trailing checksum. Against a plain-HTTP endpoint (a local MinIO, for
// instance) it must hash the body before sending, which needs a seekable
// one. Each buffered chunk is a seekable reader of known length, so this
// works over HTTP and HTTPS alike, with memory bounded to one chunk.
func (s *S3) Put(ctx context.Context, path string, content io.Reader) error {
	if path == "" {
		return fmt.Errorf("%w: empty path", ErrUnsafePath)
	}

	buf := make([]byte, S3PartSize)
	n, full, err := readPart(content, buf)
	if err != nil {
		return fmt.Errorf("put %q: read content: %w", path, err)
	}
	if !full {
		if _, err = s.client.PutObject(ctx, &s3.PutObjectInput{
			Bucket:        aws.String(s.bucket),
			Key:           aws.String(path),
			Body:          bytes.NewReader(buf[:n]),
			ContentLength: aws.Int64(int64(n)),
		}); err != nil {
			return fmt.Errorf("put %q: %w", path, err)
		}
		return nil
	}

	if err = s.putMultipart(ctx, path, content, buf); err != nil {
		return fmt.Errorf("put %q: %w", path, err)
	}
	return nil
}

// putMultipart uploads `content` as a multipart upload. `buf` already holds
// the first part, full; later parts are read into it in turn. Any failure
// aborts the upload so the provider does not keep billing for orphan parts.
func (s *S3) putMultipart(ctx context.Context, path string, content io.Reader, buf []byte) error {
	created, err := s.client.CreateMultipartUpload(ctx, &s3.CreateMultipartUploadInput{
		Bucket:            aws.String(s.bucket),
		Key:               aws.String(path),
		ChecksumAlgorithm: s3types.ChecksumAlgorithmCrc32,
	})
	if err != nil {
		return fmt.Errorf("create multipart upload: %w", err)
	}

	completed, err := s.uploadParts(ctx, path, created.UploadId, content, buf)
	if err == nil {
		_, err = s.client.CompleteMultipartUpload(ctx, &s3.CompleteMultipartUploadInput{
			Bucket:          aws.String(s.bucket),
			Key:             aws.String(path),
			UploadId:        created.UploadId,
			MultipartUpload: &s3types.CompletedMultipartUpload{Parts: completed},
		})
		if err != nil {
			err = fmt.Errorf("complete multipart upload: %w", err)
		}
	}
	if err != nil {
		// The caller's context may be what failed the upload; the abort
		// must still go out.
		if _, abortErr := s.client.AbortMultipartUpload(context.WithoutCancel(ctx), &s3.AbortMultipartUploadInput{
			Bucket:   aws.String(s.bucket),
			Key:      aws.String(path),
			UploadId: created.UploadId,
		}); abortErr != nil {
			return errors.Join(err, fmt.Errorf("abort multipart upload: %w", abortErr))
		}
		return err
	}
	return nil
}

// uploadParts sends the part already in `buf`, then keeps reading parts of
// `content` into `buf` and sending them until the content is exhausted.
func (s *S3) uploadParts(
	ctx context.Context,
	path string,
	uploadID *string,
	content io.Reader,
	buf []byte,
) ([]s3types.CompletedPart, error) {
	var completed []s3types.CompletedPart
	n, full := len(buf), true
	for partNumber := int32(1); n > 0; partNumber++ {
		out, err := s.client.UploadPart(ctx, &s3.UploadPartInput{
			Bucket:            aws.String(s.bucket),
			Key:               aws.String(path),
			UploadId:          uploadID,
			PartNumber:        aws.Int32(partNumber),
			Body:              bytes.NewReader(buf[:n]),
			ContentLength:     aws.Int64(int64(n)),
			ChecksumAlgorithm: s3types.ChecksumAlgorithmCrc32,
		})
		if err != nil {
			return nil, fmt.Errorf("upload part %d: %w", partNumber, err)
		}
		completed = append(completed, s3types.CompletedPart{
			ETag:          out.ETag,
			PartNumber:    aws.Int32(partNumber),
			ChecksumCRC32: out.ChecksumCRC32,
		})

		if !full {
			break
		}
		if n, full, err = readPart(content, buf); err != nil {
			return nil, fmt.Errorf("read content: %w", err)
		}
	}
	return completed, nil
}

// readPart fills `buf` from `r`. It returns how many bytes were read and
// whether `buf` was filled, meaning more content may follow. Reaching the
// end of `r` early is not an error.
func readPart(r io.Reader, buf []byte) (int, bool, error) {
	n, err := io.ReadFull(r, buf)
	switch {
	case err == nil:
		return n, true, nil
	case errors.Is(err, io.EOF), errors.Is(err, io.ErrUnexpectedEOF):
		return n, false, nil
	default:
		return n, false, err
	}
}

// isS3NotFound returns true when err corresponds to "object not found" in
// S3, across the various typed errors providers return: typed *NotFound /
// *NoSuchKey from the SDK, or any [smithy.APIError] whose code matches.
func isS3NotFound(err error) bool {
	if _, ok := errors.AsType[*s3types.NotFound](err); ok {
		return true
	}
	if _, ok := errors.AsType[*s3types.NoSuchKey](err); ok {
		return true
	}
	if apiErr, ok := errors.AsType[smithy.APIError](err); ok {
		switch apiErr.ErrorCode() {
		case "NotFound", "NoSuchKey", "404":
			return true
		}
	}
	return false
}

// startupCheck performs a small put-then-delete round-trip to surface
// configuration mistakes (typo'd bucket, wrong region, expired keys,
// network unreachable) at construction time rather than on the first
// real Put/Get call. Errors from either step are wrapped and returned.
func (s *S3) startupCheck(ctx context.Context) error {
	key, err := startupCheckKey()
	if err != nil {
		return fmt.Errorf("generate probe key: %w", err)
	}
	if err = s.Put(ctx, key, strings.NewReader("ok")); err != nil {
		return fmt.Errorf("put: %w", err)
	}
	if err = s.Delete(ctx, key); err != nil {
		return fmt.Errorf("delete: %w", err)
	}
	return nil
}

// parseS3Settings decodes the JSON Settings blob carried by
// [DriverConfig] into an [S3Settings] struct, applies defaults and
// validates required fields. An empty or nil blob is treated as "no
// settings" — required-field validation then surfaces the missing
// bucket. use_path_style is read as a JSON bool.
func parseS3Settings(raw []byte) (S3Settings, error) {
	s := S3Settings{}
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &s); err != nil {
			return s, fmt.Errorf("decode settings: %w", err)
		}
	}

	s.Bucket = strings.TrimSpace(s.Bucket)
	if s.Bucket == "" {
		return s, errors.New("bucket is required")
	}
	s.Region = strings.TrimSpace(s.Region)
	if s.Region == "" {
		s.Region = defaultS3Region
	}
	s.Endpoint = strings.TrimSpace(s.Endpoint)
	s.AccessKey = strings.TrimSpace(s.AccessKey)
	s.SecretKey = strings.TrimSpace(s.SecretKey)
	return s, nil
}

// buildAWSConfig produces an [aws.Config] from the parsed settings. When
// no static credentials are supplied, the SDK's default chain (env vars,
// shared config, IAM role ...) is used.
func buildAWSConfig(s S3Settings) (aws.Config, error) {
	opts := []func(*config.LoadOptions) error{
		config.WithRegion(s.Region),
	}
	if s.AccessKey != "" {
		opts = append(opts, config.WithCredentialsProvider(
			credentials.NewStaticCredentialsProvider(s.AccessKey, s.SecretKey, ""),
		))
	}
	return config.LoadDefaultConfig(context.Background(), opts...)
}
