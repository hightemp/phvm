package remote

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"runtime"
	"strconv"
	"strings"

	"github.com/hightemp/phvm/internal/core"
)

// PHPNetAPI provides access to php.net releases API.
type PHPNetAPI struct {
	client *Client
}

// NewPHPNetAPI creates a new PHPNetAPI.
func NewPHPNetAPI(client *Client) *PHPNetAPI {
	return &PHPNetAPI{client: client}
}

// Release represents a PHP release from the API.
type Release struct {
	Version           string          `json:"version"`
	Date              string          `json:"date"`
	Source            []ReleaseSource `json:"source"`
	Announcement      interface{}     `json:"announcement"`
	Tags              []string        `json:"tags"`
	SupportedVersions []string        `json:"supported_versions"`
	Museum            bool            `json:"museum"`
}

// ReleaseSource represents a source tarball.
type ReleaseSource struct {
	Filename string `json:"filename"`
	Name     string `json:"name"`
	SHA256   string `json:"sha256"`
	MD5      string `json:"md5"`
	Date     string `json:"date"`
}

// GetLatestReleases returns the latest release for each major version.
func (api *PHPNetAPI) GetLatestReleases(ctx context.Context) (map[string]*Release, error) {
	url := fmt.Sprintf("%s/releases/?json", api.client.Mirror())

	resp, err := api.client.GetJSON(ctx, url)
	if err != nil {
		return nil, fmt.Errorf("fetch releases: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != 200 {
		return nil, fmt.Errorf("unexpected status: %d", resp.StatusCode)
	}

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("read response: %w", err)
	}

	// The API returns a map keyed by major version
	var rawReleases map[string]json.RawMessage
	if err := json.Unmarshal(body, &rawReleases); err != nil {
		return nil, fmt.Errorf("parse releases: %w", err)
	}

	releases := make(map[string]*Release)
	for major, raw := range rawReleases {
		var release Release
		if err := json.Unmarshal(raw, &release); err != nil {
			continue
		}
		releases[major] = &release
	}

	return releases, nil
}

// GetRelease returns a specific release by version.
func (api *PHPNetAPI) GetRelease(ctx context.Context, version string) (*Release, error) {
	url := fmt.Sprintf("%s/releases/?json&version=%s", api.client.Mirror(), version)

	resp, err := api.client.GetJSON(ctx, url)
	if err != nil {
		return nil, fmt.Errorf("fetch release: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != 200 {
		return nil, fmt.Errorf("unexpected status: %d", resp.StatusCode)
	}

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("read response: %w", err)
	}

	// Check for error response
	var errResp struct {
		Error string `json:"error"`
	}
	if err := json.Unmarshal(body, &errResp); err == nil && errResp.Error != "" {
		return nil, fmt.Errorf("version not found: %s", version)
	}

	var release Release
	if err := json.Unmarshal(body, &release); err != nil {
		return nil, fmt.Errorf("parse release: %w", err)
	}

	// If version is not set in response (happens with multi-version requests),
	// use the requested version
	if release.Version == "" {
		release.Version = version
	}

	return &release, nil
}

// GetReleasesByMajor returns multiple releases for a major version.
func (api *PHPNetAPI) GetReleasesByMajor(ctx context.Context, major string, max int) (map[string]*Release, error) {
	url := fmt.Sprintf("%s/releases/?json&version=%s&max=%d", api.client.Mirror(), major, max)

	resp, err := api.client.GetJSON(ctx, url)
	if err != nil {
		return nil, fmt.Errorf("fetch releases: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != 200 {
		return nil, fmt.Errorf("unexpected status: %d", resp.StatusCode)
	}

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("read response: %w", err)
	}

	// Check for error
	var errResp struct {
		Error string `json:"error"`
	}
	if err := json.Unmarshal(body, &errResp); err == nil && errResp.Error != "" {
		return nil, fmt.Errorf("version not found: %s", major)
	}

	// Response is keyed by full version
	var rawReleases map[string]json.RawMessage
	if err := json.Unmarshal(body, &rawReleases); err != nil {
		return nil, fmt.Errorf("parse releases: %w", err)
	}

	releases := make(map[string]*Release)
	for version, raw := range rawReleases {
		var release Release
		if err := json.Unmarshal(raw, &release); err != nil {
			continue
		}
		if release.Version == "" {
			release.Version = version
		}
		releases[version] = &release
	}

	return releases, nil
}

// ResolveVersion resolves a partial version to a full version.
func (api *PHPNetAPI) ResolveVersion(ctx context.Context, version string) (string, *Release, error) {
	// php.net lists only stable releases, so both names mean the newest one.
	if strings.EqualFold(version, "latest") || strings.EqualFold(version, "stable") {
		releases, err := api.GetLatestReleases(ctx)
		if err != nil {
			return "", nil, err
		}
		var versions []string
		for _, release := range releases {
			if v, err := core.ParseVersion(release.Version); err == nil && v.IsComplete() {
				versions = append(versions, v.String())
			}
		}
		if len(versions) == 0 {
			return "", nil, fmt.Errorf("no stable PHP releases found")
		}
		core.SortVersions(versions)
		version = versions[0]
	}
	// Parse the version
	v, err := core.ParseVersion(version)
	if err != nil {
		return "", nil, err
	}

	// If it's a complete version, just fetch it
	if v.IsComplete() {
		release, err := api.GetRelease(ctx, v.String())
		if err != nil {
			return "", nil, err
		}
		return release.Version, release, nil
	}

	// For partial versions, query the API
	release, err := api.GetRelease(ctx, version)
	if err != nil {
		return "", nil, err
	}

	return release.Version, release, nil
}

// GetSupportedVersions returns currently supported PHP versions.
func (api *PHPNetAPI) GetSupportedVersions(ctx context.Context) ([]string, error) {
	releases, err := api.GetLatestReleases(ctx)
	if err != nil {
		return nil, err
	}

	var supported []string
	for _, release := range releases {
		if len(release.SupportedVersions) > 0 {
			for _, v := range release.SupportedVersions {
				// Avoid duplicates
				found := false
				for _, s := range supported {
					if s == v {
						found = true
						break
					}
				}
				if !found {
					supported = append(supported, v)
				}
			}
			break // All releases have the same supported_versions
		}
	}

	return supported, nil
}

// oldestMajor is the first PHP major version that phvm can build.
const oldestMajor = 5

// GetAvailableVersions returns every X.Y.Z release from newest to oldest. A
// nonempty prefix such as 8 or 8.3 selects one major version or branch.
func (api *PHPNetAPI) GetAvailableVersions(ctx context.Context, prefix string) ([]string, error) {
	var filter *core.Version
	var majors []string
	if prefix != "" {
		var err error
		filter, err = core.ParseVersion(prefix)
		if err != nil {
			return nil, err
		}
		if filter.Major < oldestMajor {
			return nil, fmt.Errorf("phvm builds PHP %d and newer", oldestMajor)
		}
		majors = []string{strconv.Itoa(filter.Major)}
	} else {
		releases, err := api.GetLatestReleases(ctx)
		if err != nil {
			return nil, err
		}
		for major := range releases {
			if n, err := strconv.Atoi(major); err == nil && n >= oldestMajor {
				majors = append(majors, major)
			}
		}
	}
	var versions []string
	for _, major := range majors {
		// The API caps the response at the number of existing releases.
		releases, err := api.GetReleasesByMajor(ctx, major, 1000)
		if err != nil {
			return nil, err
		}
		for version, release := range releases {
			if sourceTarball(release) == nil {
				continue // It cannot be verified, so install would refuse it.
			}
			v, err := core.ParseVersion(version)
			if err != nil || !v.IsComplete() || filter != nil && !filter.Matches(v) {
				continue
			}
			versions = append(versions, v.String())
		}
	}
	if len(versions) == 0 {
		return nil, fmt.Errorf("no PHP releases found for %q", prefix)
	}
	core.SortVersions(versions)
	return versions, nil
}

// GetTarballInfo returns the download info for a version.
func (api *PHPNetAPI) GetTarballInfo(ctx context.Context, version string) (*TarballInfo, error) {
	release, err := api.GetRelease(ctx, version)
	if err != nil {
		return nil, err
	}

	if v, err := core.ParseVersion(release.Version); err == nil && v.Major < oldestMajor {
		return nil, fmt.Errorf("phvm builds PHP %d and newer", oldestMajor)
	}
	src := sourceTarball(release)
	if src == nil {
		return nil, fmt.Errorf("php.net publishes no SHA256 for the PHP %s source, so phvm cannot verify it; choose another release from phvm ls-remote", release.Version)
	}
	url := fmt.Sprintf("%s/distributions/%s", api.client.Mirror(), src.Filename)
	return &TarballInfo{Version: release.Version, Filename: src.Filename, URL: url, SHA256: src.SHA256, ASCURL: url + ".asc"}, nil
}

// sourceTarball selects a supported archive with a published SHA256.
func sourceTarball(release *Release) *ReleaseSource {
	// Windows 10 bsdtar shells out to a missing xz.exe for .tar.xz.
	formats := []string{".tar.xz", ".tar.gz"}
	if runtime.GOOS == "windows" {
		formats = []string{".tar.gz"}
	}
	for _, suffix := range formats {
		for n, src := range release.Source {
			if strings.HasSuffix(src.Filename, suffix) && src.SHA256 != "" {
				return &release.Source[n]
			}
		}
	}
	return nil
}

// TarballInfo holds information about a PHP tarball.
type TarballInfo struct {
	Version  string
	Filename string
	URL      string
	SHA256   string
	ASCURL   string
}

// KeyringURL returns the URL to the PHP keyring.
func (api *PHPNetAPI) KeyringURL() string {
	return PHPKeyringURL
}

// PHPKeyringURL is the trust anchor, independent of configured source mirrors.
const PHPKeyringURL = "https://www.php.net/distributions/php-keyring.gpg"

// DefaultPHPNetAPI returns a PHPNetAPI with the default client.
var DefaultPHPNetAPI = NewPHPNetAPI(DefaultClient)
