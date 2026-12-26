package s3

import (
	"context"
	"fmt"
	"io"
	"net/url"
	"time"

	"github.com/FlameInTheDark/folio/internal/storage"
	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/feature/s3/transfermanager"
	"github.com/aws/aws-sdk-go-v2/service/s3"

	"github.com/pkg/errors"
)

const (
	presignTimeout     = 30 * time.Minute
	maxSingleCopyBytes = 5 * 1024 * 1024 * 1024
)

type S3Storage struct {
	client   *s3.Client
	presign  *s3.PresignClient
	uploader *transfermanager.Client

	bucket string
}

type S3Auth struct {
	Endpoint  string
	AccessKey string
	SecretKey string
	Bucket    string
	Region    string
}

func NewS3Storage(ctx context.Context, auth S3Auth) (*S3Storage, error) {
	cfg, err := config.LoadDefaultConfig(
		ctx,
		config.WithRegion(auth.Region),
		config.WithCredentialsProvider(
			credentials.NewStaticCredentialsProvider(
				auth.AccessKey,
				auth.SecretKey,
				"",
			),
		),
	)
	if err != nil {
		return nil, errors.Wrap(err, "unable to load S3 credentials")
	}

	client := s3.NewFromConfig(
		cfg,
		func(o *s3.Options) {
			o.BaseEndpoint = aws.String(auth.Endpoint)
			o.UsePathStyle = true
			o.RequestChecksumCalculation = aws.RequestChecksumCalculationWhenRequired
			o.ResponseChecksumValidation = aws.ResponseChecksumValidationWhenRequired
		},
	)

	// Check if the configured bucket is reachable. HeadBucket requires only
	// bucket-scoped permissions, unlike ListBuckets which needs account-wide
	// access and is often unavailable with external S3 providers.
	ctxPing, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	_, err = client.HeadBucket(ctxPing, &s3.HeadBucketInput{Bucket: aws.String(auth.Bucket)})
	if err != nil {
		return nil, errors.Wrap(err, "s3 bucket is unreachable")
	}

	presign := s3.NewPresignClient(client)

	return &S3Storage{
		client:   client,
		presign:  presign,
		uploader: transfermanager.New(client),
		bucket:   auth.Bucket,
	}, nil
}

func (s *S3Storage) Put(ctx context.Context, object string, reader io.Reader) error {
	if seeker, ok := reader.(io.ReadSeeker); ok {
		_, err := s.client.PutObject(ctx, &s3.PutObjectInput{
			Bucket: aws.String(s.bucket),
			Key:    aws.String(object),
			Body:   seeker,
		})
		return err
	}
	_, err := s.uploader.UploadObject(ctx, &transfermanager.UploadObjectInput{
		Bucket: aws.String(s.bucket),
		Key:    aws.String(object),
		Body:   reader,
	})
	return err
}

func (s *S3Storage) Get(ctx context.Context, object string) ([]byte, error) {
	out, err := s.client.GetObject(ctx, &s3.GetObjectInput{
		Bucket: aws.String(s.bucket),
		Key:    aws.String(object),
	})
	if err != nil {
		return nil, errors.Wrap(err, "unable to get object")
	}

	defer func() { _ = out.Body.Close() }()

	data, err := io.ReadAll(out.Body)
	if err != nil {
		return nil, errors.Wrap(err, "unable to read object data")
	}
	return data, nil
}

func (s *S3Storage) OpenRange(ctx context.Context, object string, offset, length int64) (io.ReadCloser, error) {
	if length == 0 {
		return io.NopCloser(io.LimitReader(nilReader{}, 0)), nil
	}
	input := &s3.GetObjectInput{
		Bucket: aws.String(s.bucket),
		Key:    aws.String(object),
	}
	if offset > 0 || length > 0 {
		r := fmt.Sprintf("bytes=%d-", offset)
		if length > 0 {
			r = fmt.Sprintf("bytes=%d-%d", offset, offset+length-1)
		}
		input.Range = aws.String(r)
	}
	out, err := s.client.GetObject(ctx, input)
	if err != nil {
		return nil, errors.Wrap(err, "unable to open object range")
	}
	return out.Body, nil
}

type nilReader struct{}

func (nilReader) Read([]byte) (int, error) { return 0, io.EOF }

func (s *S3Storage) Copy(ctx context.Context, from, to string) error {
	if from == to {
		return nil
	}
	head, err := s.Head(ctx, from)
	if err != nil {
		return errors.Wrap(err, "unable to inspect object for copy")
	}
	if head.Size <= maxSingleCopyBytes {
		source := (&url.URL{Path: "/" + s.bucket + "/" + from}).EscapedPath()
		_, err = s.client.CopyObject(ctx, &s3.CopyObjectInput{
			Bucket:     aws.String(s.bucket),
			CopySource: aws.String(source),
			Key:        aws.String(to),
		})
		if err == nil {
			return nil
		}
	}
	reader, err := s.OpenRange(ctx, from, 0, -1)
	if err != nil {
		return err
	}
	defer func() { _ = reader.Close() }()
	return s.Put(ctx, to, reader)
}

func (s *S3Storage) Delete(ctx context.Context, object string) error {
	_, err := s.client.DeleteObject(ctx, &s3.DeleteObjectInput{
		Bucket: aws.String(s.bucket),
		Key:    aws.String(object),
	})
	if err != nil {
		return errors.Wrap(err, "unable to delete object")
	}
	return nil
}

func (s *S3Storage) ListObjects(ctx context.Context, prefix string) ([]storage.ObjectItem, error) {
	out, err := s.client.ListObjects(ctx, &s3.ListObjectsInput{
		Bucket: aws.String(s.bucket),
		Prefix: aws.String(prefix),
	})
	if err != nil {
		return nil, errors.Wrap(err, "unable to list objects")
	}

	list := make([]storage.ObjectItem, len(out.Contents))

	for i, o := range out.Contents {
		list[i] = storage.ObjectItem{
			Key:  *o.Key,
			Size: *o.Size,
		}
	}
	return list, nil
}

func (s *S3Storage) MoveObject(ctx context.Context, from, to string) error {
	_, err := s.client.CopyObject(ctx, &s3.CopyObjectInput{
		Bucket:     aws.String(s.bucket),
		CopySource: aws.String(from),
		Key:        aws.String(to),
	})
	if err != nil {
		return errors.Wrap(err, "unable to copy object during the move")
	}
	_, err = s.client.DeleteObject(ctx, &s3.DeleteObjectInput{
		Bucket: aws.String(s.bucket),
		Key:    aws.String(from),
	})
	if err != nil {
		return errors.Wrap(err, "unable to delete old object during the move")
	}
	return nil
}

func (s *S3Storage) PresignPut(ctx context.Context, key, contentType, checksumBas64 string, size int64) (string, map[string][]string, error) {
	res, err := s.presign.PresignPutObject(
		ctx,
		&s3.PutObjectInput{
			Bucket:         aws.String(s.bucket),
			Key:            aws.String(key),
			ContentType:    aws.String(contentType),
			ChecksumSHA256: aws.String(checksumBas64),
			ContentLength:  aws.Int64(size),
		},
		s3.WithPresignExpires(presignTimeout),
	)
	if err != nil {
		return "", nil, errors.Wrap(err, "unable to create presigned put")
	}
	return res.URL, res.SignedHeader, nil
}

func (s *S3Storage) PresignGet(ctx context.Context, key, mimeType string, inline bool) (string, error) {
	param := &s3.GetObjectInput{
		Bucket:              aws.String(s.bucket),
		Key:                 aws.String(key),
		ResponseContentType: aws.String(mimeType),
	}
	if inline {
		param.ResponseContentDisposition = aws.String("inline")
	}
	res, err := s.presign.PresignGetObject(
		ctx,
		param,
		s3.WithPresignExpires(presignTimeout),
	)
	if err != nil {
		return "", errors.Wrap(err, "unable to create presigned get")
	}
	return res.URL, nil
}

func (s *S3Storage) Head(ctx context.Context, key string) (*storage.ObjectMeta, error) {
	obj, err := s.client.HeadObject(ctx, &s3.HeadObjectInput{
		Bucket: aws.String(s.bucket),
		Key:    aws.String(key),
	})
	if err != nil {
		return nil, err
	}
	meta := &storage.ObjectMeta{
		Key:  key,
		Size: *obj.ContentLength,
	}
	if obj.ContentType != nil {
		meta.MimeType = *obj.ContentType
	}
	if obj.ChecksumSHA256 != nil {
		meta.SHA256 = *obj.ChecksumSHA256
	}
	return meta, nil
}
