package remote

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
)

func peclServer(t *testing.T, name string, releases []string, ranges map[string]string) *PECLAPI {
	t.Helper()
	return peclServerWithLatest(t, name, "", releases, ranges)
}

func TestLatestCompatibleSurvivesOutdatedReleaseList(t *testing.T) {
	ranges := map[string]string{"6.4.0": phpDeps("<min>7.4.0</min>"), "6.3.0": phpDeps("<min>7.0.0</min>")}
	api := peclServerWithLatest(t, "redis", "6.4.0\n", []string{"6.4.0RC2 beta", "6.3.0 stable"}, ranges)
	for php, want := range map[string]string{"8.4.1": "6.4.0", "7.0.33": "6.3.0"} {
		if got, _, err := api.LatestCompatible(context.Background(), "redis", php); err != nil || got != want {
			t.Errorf("PHP %s: %q, %v", php, got, err)
		}
	}
}

func peclServerWithLatest(t *testing.T, name, latest string, releases []string, ranges map[string]string) *PECLAPI {
	t.Helper()
	return NewPECLAPI(NewClient(ClientOptions{Transport: verificationTransport(func(r *http.Request) (*http.Response, error) {
		body, status := "", 200
		_, file, _ := strings.Cut(r.URL.Path, "/rest/r/"+strings.ToLower(name)+"/")
		if file == "allreleases.xml" {
			for _, release := range releases {
				version, stability, _ := strings.Cut(release, " ")
				body += "<r><v>" + version + "</v><s>" + stability + "</s></r>"
			}
			body = "<a><p>" + name + "</p>" + body + "</a>"
		} else if strings.HasSuffix(file, ".txt") {
			body, status = latest, 200
			if latest == "" {
				status = 404
			}
		} else if version := strings.TrimSuffix(strings.TrimPrefix(file, "package."), ".xml"); ranges[version] != "" {
			body = "<package><name>" + name + "</name><version><release>" + version + "</release></version>" + ranges[version] + "</package>"
		} else {
			status = 404
		}
		return &http.Response{StatusCode: status, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body))}, nil
	})}))
}

func phpDeps(limits string) string {
	return "<dependencies><required><php>" + limits + "</php></required></dependencies>"
}

func TestLatestCompatibleFollowsDeclaredPHPRange(t *testing.T) {
	// The list is sorted by date: 1.9.1 was published after 2.0.0.
	api := peclServer(t, "Demo", []string{"3.0.0beta1 beta", "1.9.1 stable", "2.0.0 stable", "1.10.0 stable", "1.0.0 stable"}, map[string]string{
		"3.0.0beta1": phpDeps("<min>8.0.0</min>"),
		"2.0.0":      phpDeps("<min>8.0.0</min><max>8.5.99</max><exclude>8.1.0</exclude>"),
		"1.10.0":     phpDeps("<min>7.1.0</min><max>8.1.99</max>"),
		"1.9.1":      phpDeps("<min>7.0.0</min>"),
		"1.0.0":      `<release><deps><dep type="php" rel="ge" version="5.2.0"/></deps></release>`,
	})
	for _, tt := range []struct{ php, want, skipped string }{
		{"8.4.1", "2.0.0", ""}, {"8.1.0", "1.10.0", "2.0.0"}, {"7.4.33", "1.10.0", "2.0.0"},
		{"7.0.33", "1.9.1", "2.0.0"}, {"5.6.40", "1.0.0", "2.0.0"}, {"5.1.0", "", ""}, {"8.6.1", "", ""},
	} {
		got, skipped, err := api.LatestCompatible(context.Background(), "demo", tt.php)
		if got != tt.want || skipped != tt.skipped || (err != nil) != (tt.want == "") {
			t.Errorf("PHP %s: got %q (skipped %q), %v; want %q", tt.php, got, skipped, err, tt.want)
		}
	}
	_, _, err := api.LatestCompatible(context.Background(), "demo", "8.6.1")
	if err == nil || !strings.Contains(err.Error(), "PHP 8.0.0 - 8.5.99") || !strings.Contains(err.Error(), "--version") {
		t.Errorf("unhelpful error: %v", err)
	}
}

func TestLatestCompatibleUsesPrereleasesOnlyWithoutStableOnes(t *testing.T) {
	api := peclServerWithLatest(t, "demo", "0.2.0RC1", []string{"0.2.0RC1 beta", "0.2.0beta2 beta", "0.1.0 alpha"}, map[string]string{
		"0.2.0RC1": phpDeps("<min>8.0.0</min>"), "0.2.0beta2": phpDeps("<min>7.0.0</min>"), "0.1.0": phpDeps("<min>7.0.0</min>"),
	})
	if got, _, err := api.LatestCompatible(context.Background(), "demo", "7.4.33"); err != nil || got != "0.2.0beta2" {
		t.Errorf("got %q, %v", got, err)
	}
}

func TestComparePHPVersions(t *testing.T) {
	ordered := []string{"1.0.0dev", "1.0.0alpha1", "1.0.0beta2", "1.0.0RC1", "1.0.0RC2", "1.0.0", "1.0.0pl1", "1.0.1", "1.2", "1.10.0", "2.0"}
	for n := range ordered {
		for m := range ordered {
			want := min(max(n-m, -1), 1)
			if got := comparePHPVersions(ordered[n], ordered[m]); got != want {
				t.Errorf("compare(%s, %s) = %d, want %d", ordered[n], ordered[m], got, want)
			}
		}
	}
}

func TestPECLReleaseKeepsRegisteredSpelling(t *testing.T) {
	for url, want := range map[string]string{
		"https://pecl.php.net/get/SeasLog-2.2.0":     "https://pecl.php.net/get/SeasLog-2.2.0.tgz",
		"https://pecl.php.net/get/SeasLog-2.2.0.tgz": "https://pecl.php.net/get/SeasLog-2.2.0.tgz",
		"HTTPS://pecl.php.net/get/SeasLog-2.2.0":     "",
		"https://pecl.php.net/get/Seas/Log-2.2.0":    "",
		"https://pecl.php.net/get/SeasLog-2.2.1":     "",
		"https://pecl.php.net/get/Other-2.2.0":       "",
	} {
		client := NewClient(ClientOptions{Transport: verificationTransport(func(*http.Request) (*http.Response, error) {
			body := fmt.Sprintf("<r><p>SeasLog</p><c>pecl.php.net</c><v>2.2.0</v><f>1</f><g>%s</g></r>", url)
			return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body))}, nil
		})})
		release, err := NewPECLAPI(client).GetRelease(context.Background(), "seaslog", "2.2.0")
		if (err != nil) != (want == "") || err == nil && release.DownloadURL != want {
			t.Errorf("%s: %+v, %v", url, release, err)
		}
	}
}
