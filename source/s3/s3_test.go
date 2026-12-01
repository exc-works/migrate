package s3

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"strings"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	sdk "github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/aws-sdk-go-v2/service/s3/types"
)

type pages struct {
	fail bool
	gets int
}

func (c *pages) ListObjectsV2(_ context.Context, in *sdk.ListObjectsV2Input, _ ...func(*sdk.Options)) (*sdk.ListObjectsV2Output, error) {
	if aws.ToString(in.Prefix) != "release/" {
		return nil, errors.New("unexpected prefix")
	}
	first := in.ContinuationToken == nil
	key := "release/lib/helper.ts"
	if first {
		key = "release/V1__init.ts"
	}
	return &sdk.ListObjectsV2Output{Contents: []types.Object{{Key: aws.String(key), ETag: aws.String("etag")}}, IsTruncated: aws.Bool(first), NextContinuationToken: aws.String("next")}, nil
}

func (c *pages) GetObject(_ context.Context, in *sdk.GetObjectInput, _ ...func(*sdk.Options)) (*sdk.GetObjectOutput, error) {
	c.gets++
	if aws.ToString(in.IfMatch) != "etag" || c.fail && c.gets == 2 {
		return nil, errors.New("precondition failed")
	}
	return &sdk.GetObjectOutput{Body: io.NopCloser(strings.NewReader("file"))}, nil
}

func TestOpenPrefix(t *testing.T) {
	c := &pages{}
	loc := Location{Bucket: "bucket", Prefix: "release"}
	src, err := Open(context.Background(), c, loc)
	if err != nil {
		t.Fatal(err)
	}
	got, err := fs.ReadFile(src.FS, "lib/helper.ts")
	if err != nil || string(got) != "file" || c.gets != 2 {
		t.Fatal(c.gets, string(got), err)
	}
	c = &pages{fail: true}
	if partial, err := Open(context.Background(), c, loc); err == nil || partial.FS != nil {
		t.Fatal("returned incomplete snapshot")
	}
}
