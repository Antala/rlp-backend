package blob

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/url"
	"slices"

	"github.com/minio/minio-go/v7"
	"github.com/minio/minio-go/v7/pkg/credentials"
)

// S3Config names a bucket on an S3-compatible service, such as Scaleway Object Storage or MinIO.
type S3Config struct {
	// Endpoint is the service's origin, such as https://s3.fr-par.scw.cloud; http:// only for a local MinIO.
	Endpoint string
	// Region signs requests; empty asks the service.
	Region    string
	Bucket    string
	AccessKey string
	SecretKey string
}

// S3 keeps blobs as objects in one bucket, which must exist.
type S3 struct {
	client *minio.Client
	bucket string
}

// Objects of unknown length go up in parts of this size, the least S3 allows, which bounds the memory a Put holds.
const partSize = 5 << 20

func NewS3(config S3Config) (*S3, error) {
	endpoint, err := url.Parse(config.Endpoint)
	if err != nil || (endpoint.Scheme != "https" && endpoint.Scheme != "http") || endpoint.Host == "" || (endpoint.Path != "" && endpoint.Path != "/") {
		return nil, errors.New("blob: the S3 endpoint must be an origin such as https://s3.fr-par.scw.cloud")
	}
	if config.Bucket == "" || config.AccessKey == "" || config.SecretKey == "" {
		return nil, errors.New("blob: S3 needs a bucket, an access key and a secret key")
	}
	client, err := minio.New(endpoint.Host, &minio.Options{
		Creds:  credentials.NewStaticV4(config.AccessKey, config.SecretKey, ""),
		Secure: endpoint.Scheme == "https",
		Region: config.Region,
	})
	if err != nil {
		return nil, err
	}
	return &S3{client: client, bucket: config.Bucket}, nil
}

func (store *S3) Put(ctx context.Context, key string, content io.Reader) error {
	if err := checkKey(key); err != nil {
		return err
	}
	size, err := length(content)
	if err != nil {
		return err
	}
	_, err = store.client.PutObject(ctx, store.bucket, key, content, size, minio.PutObjectOptions{PartSize: partSize})
	return err
}

// length is how many bytes remain in content, or -1 when it cannot seek.
func length(content io.Reader) (int64, error) {
	seeker, ok := content.(io.Seeker)
	if !ok {
		return -1, nil
	}
	start, err := seeker.Seek(0, io.SeekCurrent)
	if err != nil {
		return 0, err
	}
	end, err := seeker.Seek(0, io.SeekEnd)
	if err != nil {
		return 0, err
	}
	if _, err := seeker.Seek(start, io.SeekStart); err != nil {
		return 0, err
	}
	return end - start, nil
}

func (store *S3) Open(ctx context.Context, key string) (io.ReadCloser, error) {
	if err := checkKey(key); err != nil {
		return nil, err
	}
	object, err := store.client.GetObject(ctx, store.bucket, key, minio.GetObjectOptions{})
	if err != nil {
		return nil, notFound(err)
	}
	// GetObject sends nothing until the object is read or stat'ed, so a missing key shows here.
	if _, err := object.Stat(); err != nil {
		object.Close()
		return nil, notFound(err)
	}
	return object, nil
}

func notFound(err error) error {
	if minio.ToErrorResponse(err).Code == minio.NoSuchKey {
		return ErrNotFound
	}
	return err
}

func (store *S3) Delete(ctx context.Context, key string) error {
	if err := checkKey(key); err != nil {
		return err
	}
	return store.client.RemoveObject(ctx, store.bucket, key, minio.RemoveObjectOptions{})
}

func (store *S3) List(ctx context.Context, prefix string) ([]string, error) {
	if err := checkPrefix(prefix); err != nil {
		return nil, err
	}
	keys := []string{}
	for object := range store.client.ListObjects(ctx, store.bucket, minio.ListObjectsOptions{Prefix: prefix, Recursive: true}) {
		if object.Err != nil {
			return nil, fmt.Errorf("blob: listing %s: %w", prefix, object.Err)
		}
		keys = append(keys, object.Key)
	}
	slices.Sort(keys)
	return keys, nil
}
