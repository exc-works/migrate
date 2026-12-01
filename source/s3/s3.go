// Package s3 loads a migration directory from an Amazon S3 prefix.
package s3

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/aws/aws-sdk-go-v2/aws"
	sdk "github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/exc-works/migrate"
	"github.com/exc-works/migrate/internal/snapshot"
)

type Location struct {
	Bucket string
	Prefix string

	// MaxTotalBytes limits the combined size of the files. Zero uses 64 MiB.
	MaxTotalBytes int64
	// MaxEntries limits files and directories in the snapshot. Zero uses 10,000.
	MaxEntries int64
}

type Client interface {
	ListObjectsV2(context.Context, *sdk.ListObjectsV2Input, ...func(*sdk.Options)) (*sdk.ListObjectsV2Output, error)
	GetObject(context.Context, *sdk.GetObjectInput, ...func(*sdk.Options)) (*sdk.GetObjectOutput, error)
}

// Open reads every object before returning. Publish complete directories to immutable prefixes.
func Open(ctx context.Context, c Client, loc Location) (migrate.FSSource, error) {
	var empty migrate.FSSource
	prefix := strings.TrimSuffix(loc.Prefix, "/")
	if c == nil || loc.Bucket == "" || strings.ContainsAny(loc.Bucket, "/:@") || !snapshot.ValidPath(prefix) {
		return empty, errors.New("invalid S3 migration location")
	}
	b, err := snapshot.New(loc.MaxTotalBytes, loc.MaxEntries)
	if err != nil {
		return empty, err
	}
	prefix += "/"
	input := &sdk.ListObjectsV2Input{
		Bucket: aws.String(loc.Bucket),
		Prefix: aws.String(prefix),
	}

	seen := map[string]bool{}
	for {
		page, err := c.ListObjectsV2(ctx, input)
		if err != nil {
			return empty, requestError(ctx, "unable to list migration objects")
		}
		for _, obj := range page.Contents {
			key := aws.ToString(obj.Key)
			if !strings.HasPrefix(key, prefix) {
				return empty, errors.New("unexpected object outside migration prefix")
			}
			if strings.HasSuffix(key, "/") {
				continue
			}
			name := strings.TrimPrefix(key, prefix)
			if !snapshot.ValidPath(name) || aws.ToString(obj.ETag) == "" {
				return empty, errors.New("invalid migration object metadata")
			}
			result, err := c.GetObject(ctx, &sdk.GetObjectInput{
				Bucket:  input.Bucket,
				Key:     obj.Key,
				IfMatch: obj.ETag,
			})
			if err != nil {
				return empty, requestError(ctx, "unable to read migration object at listed ETag")
			}
			err = b.Add(name, result.Body)
			closeErr := result.Body.Close()
			if err != nil {
				return empty, err
			}
			if closeErr != nil {
				return empty, errors.New("closing migration object failed")
			}
		}
		if !aws.ToBool(page.IsTruncated) {
			break
		}
		token := aws.ToString(page.NextContinuationToken)
		switch {
		case token == "":
			return empty, errors.New("S3 reported more migration objects but omitted the continuation token")
		case seen[token]:
			return empty, errors.New("S3 repeated a continuation token while listing migration objects")
		case int64(len(seen)) >= max(b.MaxEntries(), snapshot.DefaultMaxEntries):
			// The first page is fetched without a continuation token.
			return empty, fmt.Errorf("S3 migration listing still has more results after %d pages; use a more specific migration prefix or raise MaxEntries", len(seen)+1)
		}
		seen[token] = true
		input.ContinuationToken = page.NextContinuationToken
	}
	if err := ctx.Err(); err != nil {
		return empty, err
	}
	return b.Finish()
}

func requestError(ctx context.Context, message string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	return errors.New(message)
}
