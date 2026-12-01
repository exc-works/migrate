package main

import (
	"cmp"
	"context"
	"errors"
	"fmt"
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
	maxTotal, err := remoteSourceLimit(c.MigrationSourceMaxTotalBytes, "migration_source_max_total_bytes", "MIGRATE_SOURCE_MAX_TOTAL_BYTES")
	if err != nil {
		return nil, err
	}
	maxEntries, err := remoteSourceLimit(c.MigrationSourceMaxEntries, "migration_source_max_entries", "MIGRATE_SOURCE_MAX_ENTRIES")
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()
	dir := strings.TrimPrefix(u.Path, "/")
	if u.Scheme == "github" {
		repo, subdir, _ := strings.Cut(dir, "/")
		loc := githubsource.Location{
			Owner:         u.Host,
			Repo:          repo,
			Directory:     strings.TrimSuffix(subdir, "/"),
			Ref:           u.Fragment,
			MaxTotalBytes: maxTotal,
			MaxEntries:    maxEntries,
		}
		transport := c.GitHub.Transport
		if override, ok := os.LookupEnv("MIGRATE_GITHUB_TRANSPORT"); ok {
			transport = override
		}
		switch transport {
		case "ssh":
			return githubsource.OpenSSH(ctx, loc, githubsource.SSHOptions{Host: c.GitHub.SSH.Host})
		case "", "api":
		default:
			return nil, errors.New("unsupported GitHub transport; choose api or ssh")
		}
		loc.Mode = c.GitHub.Mode
		if override, ok := os.LookupEnv("MIGRATE_GITHUB_SOURCE_MODE"); ok {
			loc.Mode = override
		}
		if cmp.Or(loc.Mode, githubsource.DefaultMode) == githubsource.ModeZIP {
			loc.MaxArchiveBytes, err = remoteSourceLimit(c.GitHub.MaxArchiveBytes, "github.max_archive_bytes", "MIGRATE_GITHUB_SOURCE_MAX_ARCHIVE_BYTES")
			if err != nil {
				return nil, err
			}
		}
		return githubsource.Open(ctx, &http.Client{Transport: githubAuth(os.Getenv("GITHUB_TOKEN"))}, loc)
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
		MaxEntries:    maxEntries,
		Bucket:        u.Host,
		Prefix:        dir,
	})
}

func remoteSourceLimit(value int64, field, env string) (int64, error) {
	if raw, ok := os.LookupEnv(env); ok {
		n, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || n < 0 {
			return 0, fmt.Errorf("%s must be a non-negative integer", env)
		}
		return n, nil
	}
	if value < 0 {
		return 0, fmt.Errorf("%s must be a non-negative integer", field)
	}
	return value, nil
}
