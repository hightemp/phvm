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
		{"linux", "unknown", nil}, {"windows", "", nil}, {"darwin", "", []string{"brew", "install", "openssl"}},
	} {
		t.Run(tt.platform+tt.distro, func(t *testing.T) {
			if got := packageArgs(r, tt.platform, tt.distro); !slices.Equal(got, tt.want) {
				t.Errorf("got %q, want %q", got, tt.want)
			}
		})
	}
}
