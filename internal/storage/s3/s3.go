package s3

import (
	"context"
	"io"
	"time"

	"github.com/FlameInTheDark/filo/internal/storage"
	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/s3"

	"github.com/pkg/errors"
)

type S3Storage struct {
	client *s3.Client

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
		},
	)

	// Check if S3 is reachable
	ctxPing, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	_, err = client.ListBuckets(ctxPing, &s3.ListBucketsInput{})
	if err != nil {
		return nil, errors.Wrap(err, "s3 storage is unreachable")
	}

	return &S3Storage{
		client: client,
		bucket: auth.Bucket,
	}, nil
}

func (s *S3Storage) Put(ctx context.Context, object string, reader io.Reader) error {
	_, err := s.client.PutObject(ctx, &s3.PutObjectInput{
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

	defer out.Body.Close()

	data, err := io.ReadAll(out.Body)
	if err != nil {
		return nil, errors.Wrap(err, "unable to read object data")
	}
	return data, nil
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

func (s *S3Storage) ListObjects(ctx context.Context, prefix string) ([]storage.ObjectMeta, error) {
	out, err := s.client.ListObjects(ctx, &s3.ListObjectsInput{
		Bucket: aws.String(s.bucket),
		Prefix: aws.String(prefix),
	})
	if err != nil {
		return nil, errors.Wrap(err, "unable to list objects")
	}

	list := make([]storage.ObjectMeta, len(out.Contents))

	for i, o := range out.Contents {
		list[i] = storage.ObjectMeta{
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
