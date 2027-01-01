package remote

import (
	"context"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/hightemp/phvm/internal/fsutil"
	"github.com/hightemp/phvm/internal/log"
)

type packageRange struct {
	Name    string   `xml:"name"`
	Min     string   `xml:"min"`
	Max     string   `xml:"max"`
	Exclude []string `xml:"exclude"`
}

// packageRequirements covers package.xml 2.0 and the older 1.0 layout.
type packageRequirements struct {
	PHP        packageRange   `xml:"required>php"`
	Packages   []packageRange `xml:"required>package"`
	Extensions []packageRange `xml:"required>extension"`
	OptPackage []packageRange `xml:"optional>package"`
	OptExt     []packageRange `xml:"optional>extension"`
}

type legacyDependency struct {
	Type     string `xml:"type,attr"`
	Relation string `xml:"rel,attr"`
	Version  string `xml:"version,attr"`
	Name     string `xml:",chardata"`
}

// PHPRange describes PHP versions accepted by one PECL release.
type PHPRange struct {
	Min, Max string
	Exclude  []string
}

func (r PHPRange) String() string {
	switch {
	case r.Min != "" && r.Max != "":
		return "PHP " + r.Min + " - " + r.Max
	case r.Min != "":
		return "PHP " + r.Min + " or newer"
	case r.Max != "":
		return "PHP " + r.Max + " or older"
	default:
		return "another PHP version"
	}
}

// Supports reports whether a full PHP version is inside the declared range.
func (r PHPRange) Supports(php string) bool {
	return !r.tooOld(php) && !r.tooNew(php) && !slices.ContainsFunc(r.Exclude, func(v string) bool { return comparePHPVersions(php, v) == 0 })
}

func (r PHPRange) tooOld(php string) bool { return r.Min != "" && comparePHPVersions(php, r.Min) < 0 }
func (r PHPRange) tooNew(php string) bool { return r.Max != "" && comparePHPVersions(php, r.Max) > 0 }

func (m *packageManifest) phpRange() PHPRange {
	php := m.Requirements.PHP
	result := PHPRange{Min: strings.TrimSpace(php.Min), Max: strings.TrimSpace(php.Max)}
	for _, version := range php.Exclude {
		result.Exclude = append(result.Exclude, strings.TrimSpace(version))
	}
	for _, dep := range m.LegacyDeps {
		if dep.Type != "php" || dep.Version == "" {
			continue
		}
		switch dep.Relation {
		case "ge", "gt", "":
			result.Min = dep.Version
		case "le", "lt":
			result.Max = dep.Version
		case "ne", "not":
			result.Exclude = append(result.Exclude, dep.Version)
		}
	}
	return result
}

// related lists extensions named in the package metadata.
func (m *packageManifest) related() []string {
	var names []string
	for _, group := range [][]packageRange{m.Requirements.Packages, m.Requirements.Extensions, m.Requirements.OptPackage, m.Requirements.OptExt} {
		for _, dep := range group {
			names = append(names, strings.TrimSpace(dep.Name))
		}
	}
	for _, dep := range m.LegacyDeps {
		if dep.Type == "pkg" || dep.Type == "ext" {
			names = append(names, strings.TrimSpace(dep.Name))
		}
	}
	return names
}

// PECLPackageRelated lists extensions a package can use, from its package.xml.
func PECLPackageRelated(data []byte, name string) ([]string, error) {
	manifest, err := decodePackage(data, name, "")
	if err != nil {
		return nil, err
	}
	return manifest.related(), nil
}

// fetchPackage reads the package.xml of one release from the channel.
func (api *PECLAPI) fetchPackage(ctx context.Context, name, version string) (*packageManifest, error) {
	if err := fsutil.ValidateName(name); err != nil {
		return nil, err
	}
	if err := fsutil.ValidateName(version); err != nil {
		return nil, err
	}
	url := fmt.Sprintf("%s/rest/r/%s/package.%s.xml", api.baseURL, strings.ToLower(name), version)
	response, err := api.client.Get(ctx, url)
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()
	if response.StatusCode != 200 {
		return nil, fmt.Errorf("PECL manifest HTTP %d", response.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(response.Body, 8*1024*1024+1))
	if err != nil {
		return nil, err
	}
	if len(data) > 8*1024*1024 {
		return nil, fmt.Errorf("PECL manifest exceeds size limit")
	}
	return decodePackage(data, name, version)
}

// GetPHPRange returns the PHP versions declared by one release.
func (api *PECLAPI) GetPHPRange(ctx context.Context, name, version string) (PHPRange, error) {
	manifest, err := api.fetchPackage(ctx, name, version)
	if err != nil {
		return PHPRange{}, err
	}
	return manifest.phpRange(), nil
}

const rangeBatch = 6

type rangeResult struct {
	PHPRange
	err error
}

func (api *PECLAPI) phpRanges(ctx context.Context, name string, releases []PECLRelease) []rangeResult {
	results := make([]rangeResult, len(releases))
	var wait sync.WaitGroup
	for n := range releases {
		wait.Go(func() {
			results[n].PHPRange, results[n].err = api.GetPHPRange(ctx, name, releases[n].Version)
		})
	}
	wait.Wait()
	return results
}

// LatestCompatible returns the newest stable release that declares support for
// the given PHP. Packages without stable releases use their newest release.
// skipped is the newer release that was passed over, or empty.
func (api *PECLAPI) LatestCompatible(ctx context.Context, name, php string) (version, skipped string, err error) {
	releases, err := api.GetAllReleases(ctx, name)
	if err != nil {
		return "", "", err
	}
	// The CDN of pecl.php.net may keep an outdated copy of the list for weeks.
	// The separate file with the newest version is an independent copy.
	if latest, err := api.GetLatestVersion(ctx, name); err != nil {
		log.Debug("PECL latest version: %v", err)
	} else if !slices.ContainsFunc(releases, func(r PECLRelease) bool { return r.Version == latest }) && fsutil.ValidateName(latest) == nil {
		// Without stable releases the file names the newest prerelease.
		release := PECLRelease{Version: latest, Stability: "beta"}
		if slices.ContainsFunc(releases, func(r PECLRelease) bool { return r.Stability == "stable" }) {
			release.Stability = "stable"
		}
		releases = append(releases, release)
	}
	stable := slices.DeleteFunc(slices.Clone(releases), func(r PECLRelease) bool { return r.Stability != "stable" })
	if len(stable) > 0 {
		releases = stable
	}
	if len(releases) == 0 {
		return "", "", fmt.Errorf("PECL package %s has no releases", name)
	}
	slices.SortStableFunc(releases, func(a, b PECLRelease) int { return comparePHPVersions(b.Version, a.Version) })
	var newest PHPRange
	var batch []rangeResult
	for n, release := range releases {
		// The newest release usually fits. Look further back in small batches.
		if n == 0 {
			batch = api.phpRanges(ctx, name, releases[:1])
		} else if at := (n - 1) % rangeBatch; at == 0 {
			batch = api.phpRanges(ctx, name, releases[n:min(n+rangeBatch, len(releases))])
		}
		found := batch[0]
		batch = batch[1:]
		if found.err != nil {
			return "", "", fmt.Errorf("%s %s: %w", name, release.Version, found.err)
		}
		supported := found.PHPRange
		if n == 0 {
			newest = supported
		}
		if supported.Supports(php) {
			if n > 0 {
				skipped = releases[0].Version
			}
			return release.Version, skipped, nil
		}
		// Older releases often declare no upper bound, which is not a promise
		// to work with a PHP that the newer release already rejects.
		if supported.tooNew(php) {
			break
		}
	}
	return "", "", fmt.Errorf("no release of %s supports PHP %s: %s requires %s; use --version to choose a release anyway", name, php, releases[0].Version, newest)
}

// comparePHPVersions follows PHP version_compare: dev < alpha < beta < RC < release.
func comparePHPVersions(a, b string) int {
	left, right := versionParts(a), versionParts(b)
	for n := 0; n < max(len(left), len(right)); n++ {
		x, y := "#end", "#end"
		if n < len(left) {
			x = left[n]
		}
		if n < len(right) {
			y = right[n]
		}
		xn, xErr := strconv.Atoi(x)
		yn, yErr := strconv.Atoi(y)
		if xErr == nil && yErr == nil {
			if xn != yn {
				if xn < yn {
					return -1
				}
				return 1
			}
			continue
		}
		if diff := versionRank(x, xErr == nil) - versionRank(y, yErr == nil); diff != 0 {
			if diff < 0 {
				return -1
			}
			return 1
		}
	}
	return 0
}

func versionRank(part string, number bool) int {
	if number {
		return 6
	}
	switch part {
	case "dev":
		return 0
	case "alpha", "a":
		return 1
	case "beta", "b":
		return 2
	case "rc", "c":
		return 3
	case "#end":
		return 4
	case "pl", "p":
		return 7
	default:
		return -1
	}
}

func versionParts(version string) []string {
	var parts []string
	kind := 0
	for _, r := range strings.ToLower(strings.TrimSpace(version)) {
		next := 0
		switch {
		case r >= '0' && r <= '9':
			next = 1
		case r >= 'a' && r <= 'z':
			next = 2
		}
		if next != 0 && next == kind {
			parts[len(parts)-1] += string(r)
		} else if next != 0 {
			parts = append(parts, string(r))
		}
		kind = next
	}
	return parts
}
