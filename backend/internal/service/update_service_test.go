//go:build unit

package service

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

type updateServiceCacheStub struct {
	data string
}

func (s *updateServiceCacheStub) GetUpdateInfo(context.Context) (string, error) {
	if s.data == "" {
		return "", errors.New("cache miss")
	}
	return s.data, nil
}

func (s *updateServiceCacheStub) SetUpdateInfo(_ context.Context, data string, _ time.Duration) error {
	s.data = data
	return nil
}

type updateServiceGitHubClientStub struct {
	release        *GitHubRelease
	latestErr      error
	latestCalls    int
	lastRepo       string
	recentReleases []*GitHubRelease
	recentErr      error
}

func (s *updateServiceGitHubClientStub) FetchLatestRelease(_ context.Context, repo string) (*GitHubRelease, error) {
	s.latestCalls++
	s.lastRepo = repo
	return s.release, s.latestErr
}

func (s *updateServiceGitHubClientStub) FetchRecentReleases(context.Context, string, int) ([]*GitHubRelease, error) {
	return s.recentReleases, s.recentErr
}

func (s *updateServiceGitHubClientStub) DownloadFile(context.Context, string, string, int64) error {
	panic("DownloadFile should not be called when no update is available")
}

func (s *updateServiceGitHubClientStub) FetchChecksumFile(context.Context, string) ([]byte, error) {
	panic("FetchChecksumFile should not be called when no update is available")
}

func TestUpdateServicePerformUpdateNoUpdateReturnsSentinel(t *testing.T) {
	svc := NewUpdateService(
		&updateServiceCacheStub{},
		&updateServiceGitHubClientStub{
			release: &GitHubRelease{
				TagName: "v0.1.132",
				Name:    "v0.1.132",
			},
		},
		"0.1.132",
		"release",
	)

	err := svc.PerformUpdate(context.Background())

	require.Error(t, err)
	require.True(t, errors.Is(err, ErrNoUpdateAvailable))
	require.ErrorIs(t, err, ErrNoUpdateAvailable)
}

func TestUpdateServiceManagedImageUsesReleaseProcess(t *testing.T) {
	ctx := context.Background()
	client := &updateServiceGitHubClientStub{}
	svc := NewUpdateService(&updateServiceCacheStub{}, client, "0.2.25-haha.3", managedImageBuildType).
		WithUpstreamVersion("0.2.25")
	require.ErrorIs(t, svc.PerformUpdate(ctx), ErrManagedImageUpdate)
	require.ErrorIs(t, svc.Rollback(), ErrManagedImageUpdate)
	require.ErrorIs(t, svc.RollbackToVersion(ctx, "0.2.25"), ErrManagedImageUpdate)
	versions, err := svc.ListRollbackVersions(ctx)
	require.NoError(t, err)
	require.Empty(t, versions)
	require.Zero(t, client.latestCalls)
}

func TestUpdateServiceManagedImageComparesEmbeddedBaselineAndRefreshes(t *testing.T) {
	ctx := context.Background()
	cache := &updateServiceCacheStub{}
	client := &updateServiceGitHubClientStub{release: &GitHubRelease{TagName: "v0.2.26"}}
	svc := NewUpdateService(cache, client, "9.0.0-haha.3", managedImageBuildType).
		WithUpstreamVersion("0.2.25")
	info, err := svc.CheckUpdate(ctx, false)
	require.NoError(t, err)
	require.Equal(t, "9.0.0-haha.3", info.CurrentVersion)
	require.Equal(t, "0.2.25", info.UpstreamVersion)
	require.Equal(t, "0.2.26", info.LatestVersion)
	require.Equal(t, "https://github.com/Wei-Shaw/sub2api/releases/tag/v0.2.26", info.ReleaseInfo.HTMLURL)
	require.Equal(t, "Wei-Shaw/sub2api", client.lastRepo)
	require.True(t, info.HasUpdate)
	require.False(t, info.Cached)

	next := NewUpdateService(cache, client, "0.2.26-haha.1", managedImageBuildType).
		WithUpstreamVersion("0.2.26")
	info, err = next.CheckUpdate(ctx, false)
	require.NoError(t, err)
	require.True(t, info.Cached)
	require.False(t, info.HasUpdate)
	require.Equal(t, 1, client.latestCalls)

	client.latestErr = errors.New("GitHub unavailable")
	info, err = svc.CheckUpdate(ctx, true)
	require.NoError(t, err)
	require.True(t, info.Cached)
	require.True(t, info.HasUpdate)
	require.Contains(t, info.Warning, "Using cached data")
	require.Equal(t, 2, client.latestCalls)
}

func TestUpdateServiceManagedImageReportsUnverifiedLatest(t *testing.T) {
	for _, release := range []*GitHubRelease{
		nil,
		{TagName: "v0.2.26", Draft: true},
		{TagName: "v0.2.26", Prerelease: true},
		{TagName: "v0.2.26-rc.1"},
		{TagName: "invalid"},
	} {
		client := &updateServiceGitHubClientStub{release: release}
		cache := &updateServiceCacheStub{
			data: `{"latest":"0.3.0","timestamp":1}`,
		}
		svc := NewUpdateService(cache, client, "0.2.25-haha.3", managedImageBuildType).
			WithUpstreamVersion("0.2.25")
		info, err := svc.CheckUpdate(context.Background(), false)
		require.NoError(t, err)
		require.Equal(t, "0.2.25", info.UpstreamVersion)
		require.Empty(t, info.LatestVersion)
		require.False(t, info.HasUpdate)
		require.False(t, info.Cached)
		require.NotEmpty(t, info.Warning)
	}
}

func TestUpdateServiceManagedImageRequiresBaseline(t *testing.T) {
	svc := NewUpdateService(nil, nil, "0.2.25-haha.3", managedImageBuildType)
	info, err := svc.CheckUpdate(context.Background(), true)
	require.NoError(t, err)
	require.False(t, info.HasUpdate)
	require.Empty(t, info.LatestVersion)
	require.Contains(t, info.Warning, "valid official baseline")
}

func newRollbackTestService(current string, releases []*GitHubRelease) *UpdateService {
	return NewUpdateService(
		&updateServiceCacheStub{},
		&updateServiceGitHubClientStub{recentReleases: releases},
		current,
		"release",
	)
}

func TestUpdateServiceListRollbackVersionsFiltersAndCaps(t *testing.T) {
	releases := []*GitHubRelease{
		{TagName: "v0.1.148", PublishedAt: "2026-07-09T00:00:00Z"},                       // newer than current: excluded
		{TagName: "v0.1.147", PublishedAt: "2026-07-08T00:00:00Z"},                       // current: excluded
		{TagName: "v0.1.146-rc1", PublishedAt: "2026-07-07T12:00:00Z", Prerelease: true}, // prerelease: excluded
		{TagName: "v0.1.146", PublishedAt: "2026-07-07T00:00:00Z"},
		{TagName: "v0.1.145", PublishedAt: "2026-07-06T00:00:00Z", Draft: true}, // draft: excluded
		{TagName: "v0.1.144", PublishedAt: "2026-07-05T00:00:00Z"},
		{TagName: "v0.1.144", PublishedAt: "2026-07-05T00:00:00Z"}, // duplicate: excluded
		{TagName: "v0.1.143", PublishedAt: "2026-07-04T00:00:00Z"},
		{TagName: "v0.1.142", PublishedAt: "2026-07-03T00:00:00Z"}, // beyond cap of 3: excluded
	}
	svc := newRollbackTestService("0.1.147", releases)

	versions, err := svc.ListRollbackVersions(context.Background())

	require.NoError(t, err)
	require.Len(t, versions, 3)
	require.Equal(t, "0.1.146", versions[0].Version)
	require.Equal(t, "0.1.144", versions[1].Version)
	require.Equal(t, "0.1.143", versions[2].Version)
}

func TestUpdateServiceListRollbackVersionsSortsUnorderedInput(t *testing.T) {
	releases := []*GitHubRelease{
		{TagName: "v0.1.144"},
		{TagName: "v0.1.146"},
		{TagName: "v0.1.145"},
	}
	svc := newRollbackTestService("0.1.147", releases)

	versions, err := svc.ListRollbackVersions(context.Background())

	require.NoError(t, err)
	require.Len(t, versions, 3)
	require.Equal(t, "0.1.146", versions[0].Version)
	require.Equal(t, "0.1.145", versions[1].Version)
	require.Equal(t, "0.1.144", versions[2].Version)
}

func TestUpdateServiceListRollbackVersionsEmptyWhenNoneOlder(t *testing.T) {
	releases := []*GitHubRelease{
		{TagName: "v0.1.147"},
		{TagName: "v0.1.148"},
	}
	svc := newRollbackTestService("0.1.147", releases)

	versions, err := svc.ListRollbackVersions(context.Background())

	require.NoError(t, err)
	require.Empty(t, versions)
}

func TestUpdateServiceListRollbackVersionsPropagatesFetchError(t *testing.T) {
	svc := NewUpdateService(
		&updateServiceCacheStub{},
		&updateServiceGitHubClientStub{recentErr: errors.New("github unavailable")},
		"0.1.147",
		"release",
	)

	_, err := svc.ListRollbackVersions(context.Background())

	require.Error(t, err)
	require.Contains(t, err.Error(), "github unavailable")
}

func TestUpdateServiceRollbackToVersionRejectsDisallowedTargets(t *testing.T) {
	releases := []*GitHubRelease{
		{TagName: "v0.1.148"},
		{TagName: "v0.1.147"},
		{TagName: "v0.1.146"},
		{TagName: "v0.1.145"},
		{TagName: "v0.1.144"},
		{TagName: "v0.1.143"},
		{TagName: "v0.1.142"},
	}
	svc := newRollbackTestService("0.1.147", releases)

	for _, target := range []string{
		"",         // empty
		"0.1.147",  // current version
		"v0.1.147", // current version with prefix
		"0.1.148",  // newer than current
		"0.1.142",  // older than the 3 most recent
		"9.9.9",    // nonexistent
	} {
		err := svc.RollbackToVersion(context.Background(), target)
		require.ErrorIs(t, err, ErrRollbackVersionNotAllowed, "target %q should be rejected", target)
	}
}

func TestUpdateServiceRollbackToVersionAcceptsVPrefix(t *testing.T) {
	// No platform asset in the release: the target passes the allowlist check
	// and fails later at asset lookup, proving the version itself was accepted.
	releases := []*GitHubRelease{
		{TagName: "v0.1.147"},
		{TagName: "v0.1.146"},
	}
	svc := newRollbackTestService("0.1.147", releases)

	err := svc.RollbackToVersion(context.Background(), "v0.1.146")

	require.Error(t, err)
	require.NotErrorIs(t, err, ErrRollbackVersionNotAllowed)
	require.Contains(t, err.Error(), "no compatible release found")
}
