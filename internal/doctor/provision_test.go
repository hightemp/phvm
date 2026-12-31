package doctor

import (
	"slices"
	"testing"
)

func TestPackageManagerArguments(t *testing.T) {
	r := &DoctorResult{Checks: []CheckResult{
		{Name: "cc"}, {Name: "make"}, {Name: "openssl (lib)"}, {Name: "libcurl (lib)", Found: true},
		{Name: "zlib (lib)", Deferred: true}, {Name: "--untrusted"}, {Name: "libpq (lib)", Problem: "wrong paths", ProblemKind: "toolchain"},
	}}
	for _, tt := range []struct {
		platform, distro string
		want             []string
	}{
		{"linux", "debian", []string{"sudo", "apt-get", "install", "-y", "build-essential", "libssl-dev"}},
		{"linux", "fedora", []string{"sudo", "dnf", "install", "-y", "gcc", "make", "openssl-devel"}},
		{"linux", "arch", []string{"sudo", "pacman", "-S", "--noconfirm", "base-devel", "openssl"}},
		{"linux", "alpine", []string{"sudo", "apk", "add", "build-base", "linux-headers", "openssl-dev"}},
		{"linux", "unknown", nil}, {"windows", "", nil}, {"darwin", "", []string{"brew", "install", "openssl"}},
	} {
		t.Run(tt.platform+tt.distro, func(t *testing.T) {
			if got := packageArgs(r, tt.platform, tt.distro); !slices.Equal(got, tt.want) {
				t.Errorf("got %q, want %q", got, tt.want)
			}
		})
	}
}

func TestDistroFamily(t *testing.T) {
	for release, want := range map[string]string{
		"ID=ubuntu\nID_LIKE=debian":                       "debian",
		"ID=linuxmint\nID_LIKE=\"ubuntu debian\"":         "debian",
		"ID=\"rocky\"\nID_LIKE=\"rhel centos fedora\"":    "rhel",
		"NAME=Fedora\nID=fedora":                          "fedora",
		"ID=manjaro\nID_LIKE=arch":                        "arch",
		"ID=\"opensuse-leap\"\nID_LIKE=\"suse opensuse\"": "suse",
		"ID=alpine": "alpine",
		"ID=custom\nDOCUMENTATION_URL=https://arch.test/arch": "",
	} {
		if got := distroFamily(release); got != want {
			t.Errorf("%q: got %q, want %q", release, got, want)
		}
	}
}
