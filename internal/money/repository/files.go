package repository

import (
	"bytes"
	"context"
	"fmt"
	"io"

	"github.com/samber/mo"

	"google.golang.org/api/googleapi"
	storage "google.golang.org/api/storage/v1"

	"github.com/feriosch/nando-server/internal/money/model"
)

// NewBucket signs in as Cloud Run's default service account.
func NewBucket(ctx context.Context, bucket string) mo.Result[model.FileStore] {
	service, err := storage.NewService(ctx)
	if err != nil {
		return mo.Err[model.FileStore](err)
	}
	return mo.Ok[model.FileStore](gcsBucket{objects: service.Objects, bucket: bucket})
}

type gcsBucket struct {
	objects *storage.ObjectsService
	bucket  string
}

func (b gcsBucket) Put(ctx context.Context, name string, data []byte, contentType string) mo.Result[bool] {
	// ifGenerationMatch=0: only create, never overwrite, whatever the account may do.
	_, err := b.objects.Insert(b.bucket, &storage.Object{Name: name, ContentType: contentType}).
		IfGenerationMatch(0).Media(bytes.NewReader(data), googleapi.ContentType(contentType)).Context(ctx).Do()
	if err != nil {
		return mo.Err[bool](fmt.Errorf("keeping %s in the bucket: %w", name, err))
	}
	return mo.Ok(true)
}

func (b gcsBucket) Get(ctx context.Context, name string) mo.Result[[]byte] {
	resp, err := b.objects.Get(b.bucket, name).Context(ctx).Download()
	if err != nil {
		return mo.Err[[]byte](fmt.Errorf("reading %s from the bucket: %w", name, err))
	}
	defer resp.Body.Close()
	return mo.TupleToResult(io.ReadAll(resp.Body))
}
