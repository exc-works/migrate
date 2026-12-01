package s3

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"strconv"
	"strings"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	sdk "github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/aws-sdk-go-v2/service/s3/types"
	"github.com/exc-works/migrate/internal/snapshot"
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

type truncatedListing struct {
	pages
	token    func(int) string
	calls    int
	maxCalls int
}

func (c *truncatedListing) ListObjectsV2(_ context.Context, _ *sdk.ListObjectsV2Input, _ ...func(*sdk.Options)) (*sdk.ListObjectsV2Output, error) {
	c.calls++
	if c.calls > c.maxCalls {
		return nil, errors.New("unexpected extra listing request")
	}
	return &sdk.ListObjectsV2Output{IsTruncated: aws.Bool(true), NextContinuationToken: aws.String(c.token(c.calls))}, nil
}

func TestPaginationErrors(t *testing.T) {
	for _, tc := range []struct {
		name    string
		token   func(int) string
		calls   int
		message string
	}{
		{"page limit", strconv.Itoa, snapshot.DefaultMaxEntries + 1, fmt.Sprintf("S3 migration listing still has more results after %d pages; use a more specific migration prefix or raise MaxEntries", snapshot.DefaultMaxEntries+1)},
		{"missing token", func(int) string { return "" }, 1, "S3 reported more migration objects but omitted the continuation token"},
		{"repeated token", func(int) string { return "opaque" }, 2, "S3 repeated a continuation token while listing migration objects"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := &truncatedListing{token: tc.token, maxCalls: tc.calls}
			src, err := Open(context.Background(), c, Location{Bucket: "bucket", Prefix: "release"})
			if err == nil || err.Error() != tc.message || c.calls != tc.calls || src.FS != nil {
				t.Fatalf("got error %v after %d calls, want %q after %d calls", err, c.calls, tc.message, tc.calls)
			}
		})
	}
}

// Return one small migration per page so both file count and pagination cross
// the previous 10,000-entry limit without relying on an external bucket.
type largeListing struct {
	pages
	total int
}

func (c *largeListing) ListObjectsV2(_ context.Context, in *sdk.ListObjectsV2Input, _ ...func(*sdk.Options)) (*sdk.ListObjectsV2Output, error) {
	index := c.gets
	if index >= c.total || (index > 0 && aws.ToString(in.ContinuationToken) != strconv.Itoa(index)) {
		return nil, errors.New("unexpected continuation")
	}
	page := &sdk.ListObjectsV2Output{Contents: []types.Object{{Key: aws.String(fmt.Sprintf("release/V%d__init.sql", index+1)), ETag: aws.String("etag")}}}
	if index+1 < c.total {
		page.IsTruncated = aws.Bool(true)
		page.NextContinuationToken = aws.String(strconv.Itoa(index + 1))
	}
	return page, nil
}

func TestLargeMigrationListing(t *testing.T) {
	c := &largeListing{total: 10002}
	src, err := Open(context.Background(), c, Location{Bucket: "bucket", Prefix: "release", MaxEntries: int64(c.total)})
	if err != nil {
		t.Fatal(err)
	}
	files, err := src.LoadMigrations()
	if err != nil || len(files) != c.total {
		t.Fatalf("loaded %d migrations, want %d: %v", len(files), c.total, err)
	}
}
