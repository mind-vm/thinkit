// Package s3 is a store for ext.StoragePack that speaks S3: RustFS, MinIO, AWS.
// It is a module of its own, so that the core does not depend on a client for
// S3.
package s3

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/url"
	"time"

	"github.com/minio/minio-go/v7"
	"github.com/minio/minio-go/v7/pkg/credentials"

	"github.com/mind-vm/thinkit/ext"
)

const timeout = 15 * time.Second

// Config says where the store is. Region may be empty.
type Config struct{ Endpoint, Bucket, AccessKey, SecretKey, Region string }

// Store is one bucket.
type Store struct {
	c      *minio.Client
	bucket string
}

var _ ext.ObjectStore = (*Store)(nil)

// New prepares a store and asks nothing yet: a program starts without it. Use
// Check to find a wrong address or key.
func New(cfg Config) (*Store, error) {
	u, err := url.Parse(cfg.Endpoint)
	if err != nil || u.Host == "" || u.Scheme != "http" && u.Scheme != "https" {
		return nil, errors.New("s3: the endpoint must be http(s)://host:port")
	}
	if cfg.Bucket == "" || cfg.AccessKey == "" || cfg.SecretKey == "" {
		return nil, errors.New("s3: the bucket or the keys are missing")
	}
	c, err := minio.New(u.Host, &minio.Options{Creds: credentials.NewStaticV4(cfg.AccessKey, cfg.SecretKey, ""), Secure: u.Scheme == "https",
		Region: cfg.Region, BucketLookup: minio.BucketLookupPath, MaxRetries: 3})
	if err != nil {
		return nil, err
	}
	return &Store{c, cfg.Bucket}, nil
}

// Check says whether the bucket can be reached. It is never created: a name
// with a typo would become an empty store.
func (s *Store) Check(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	ok, err := s.c.BucketExists(ctx, s.bucket)
	if err == nil && !ok {
		return fmt.Errorf("s3: there is no bucket %q", s.bucket)
	}
	return plain(err)
}

// plain leaves out the address: the message reaches a model. A missing object
// is fs.ErrNotExist.
func plain(err error) error {
	if err == nil || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return err
	}
	r := minio.ToErrorResponse(err)
	switch {
	case r.Code == minio.NoSuchKey:
		return fs.ErrNotExist
	case r.Code == minio.NoSuchBucket:
		return errors.New("the bucket of the storage does not exist")
	case r.Code == minio.AccessDenied || r.StatusCode == 403:
		return errors.New("the storage refuses the access")
	case r.StatusCode != 0:
		return fmt.Errorf("the storage answered %s", r.Code)
	}
	return errors.New("the storage does not answer")
}

func (s *Store) List(ctx context.Context, prefix string, limit int) ([]ext.ObjectInfo, bool, error) {
	ctx, cancel := context.WithTimeout(ctx, timeout) // also ends the listing after the limit
	defer cancel()
	var out []ext.ObjectInfo
	for o := range s.c.ListObjects(ctx, s.bucket, minio.ListObjectsOptions{Prefix: prefix, Recursive: true, MaxKeys: min(limit+1, 1000)}) {
		if o.Err != nil {
			return nil, false, plain(o.Err)
		}
		if len(out) == limit {
			return out, true, nil
		}
		out = append(out, ext.ObjectInfo{Key: o.Key, Size: o.Size, Modified: o.LastModified})
	}
	return out, false, nil
}

func (s *Store) Get(ctx context.Context, key string, limit int64) ([]byte, error) {
	o, err := s.c.GetObject(ctx, s.bucket, key, minio.GetObjectOptions{})
	if err != nil {
		return nil, plain(err)
	}
	defer o.Close()
	i, err := o.Stat() // before this nothing was asked
	if err != nil {
		return nil, plain(err)
	}
	if i.Size > limit {
		return nil, fmt.Errorf("the object has %d bytes, more than %d", i.Size, limit)
	}
	b, err := io.ReadAll(io.LimitReader(o, limit))
	return b, plain(err)
}

func (s *Store) Put(ctx context.Context, key string, data []byte) error {
	_, err := s.c.PutObject(ctx, s.bucket, key, bytes.NewReader(data), int64(len(data)), minio.PutObjectOptions{ContentType: "application/octet-stream"})
	return plain(err)
}

func (s *Store) Delete(ctx context.Context, key string) error {
	return plain(s.c.RemoveObject(ctx, s.bucket, key, minio.RemoveObjectOptions{}))
}
