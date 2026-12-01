package main

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	awsconfig "github.com/aws/aws-sdk-go-v2/config"
	awss3 "github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/exc-works/migrate/internal/config"
	"github.com/exc-works/migrate/internal/source"
	githubsource "github.com/exc-works/migrate/source/github"
	s3source "github.com/exc-works/migrate/source/s3"
)

var sourceURLPattern = regexp.MustCompile(`^[a-zA-Z][a-zA-Z0-9+.-]*://`)

func sourceURL(value string) (*url.URL, error) {
	if !sourceURLPattern.MatchString(value) || (len(value) > 1 && value[1] == ':') {
		return nil, nil
	}
	u, err := url.Parse(value)
	if err != nil || u.Host == "" || u.User != nil || u.Host != u.Hostname() || u.RawQuery != "" || u.ForceQuery {
		return nil, errors.New("invalid migration source URL; use runtime credentials")
	}
	switch u.Scheme {
	case "github", "s3":
		return u, nil
	default:
		return nil, errors.New("unsupported migration source scheme")
	}
}

type githubAuth string

func (token githubAuth) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.URL.Scheme != "https" || r.URL.Host != "api.github.com" {
		return nil, errors.New("unexpected GitHub API host")
	}
	req := r.Clone(r.Context())
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+string(token))
	}
	return http.DefaultTransport.RoundTrip(req)
}

func prepareSource(ctx context.Context, c *config.FileConfig) (source.MigrationSource, error) {
	u, err := sourceURL(c.MigrationSource)
	if err != nil {
		return nil, err
	}
	if u == nil {
		return source.DirectorySource{Directory: filepath.Join(c.WorkingDirectory, c.MigrationSource)}, nil
	}
	maxTotal := c.MigrationSourceMaxTotalBytes
	if raw, ok := os.LookupEnv("MIGRATE_SOURCE_MAX_TOTAL_BYTES"); ok {
		maxTotal, err = strconv.ParseInt(raw, 10, 64)
		if err != nil || maxTotal < 0 {
			return nil, errors.New("MIGRATE_SOURCE_MAX_TOTAL_BYTES must be a non-negative integer in bytes")
		}
	}
	if maxTotal < 0 {
		return nil, errors.New("migration_source_max_total_bytes must be a non-negative integer in bytes")
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()
	dir := strings.TrimPrefix(u.Path, "/")
	if u.Scheme == "github" {
		repo, subdir, _ := strings.Cut(dir, "/")
		return githubsource.Open(ctx, &http.Client{Transport: githubAuth(os.Getenv("GITHUB_TOKEN"))}, githubsource.Location{
			MaxTotalBytes: maxTotal,
			Owner:         u.Host,
			Repo:          repo,
			Directory:     strings.TrimSuffix(subdir, "/"),
			Ref:           u.Fragment,
		})
	}
	if u.Fragment != "" {
		return nil, errors.New("S3 migration prefixes do not support fragments")
	}
	cfg, err := awsconfig.LoadDefaultConfig(ctx)
	if err != nil {
		return nil, errors.New("unable to load AWS configuration for migration source")
	}
	return s3source.Open(ctx, awss3.NewFromConfig(cfg), s3source.Location{
		MaxTotalBytes: maxTotal,
		Bucket:        u.Host,
		Prefix:        dir,
	})
}
