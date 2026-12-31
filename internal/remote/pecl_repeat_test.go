package remote

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"crypto/md5"
	"encoding/hex"
	"os"
	"path/filepath"
	"testing"
)

func TestPECLRepeatedFileMustKeepChecksum(t *testing.T) {
	sum := md5.Sum([]byte("same"))
	manifest := &PECLManifest{Name: "demo", Version: "1.0.0", Module: "demo", Files: map[string]string{"a.h": hex.EncodeToString(sum[:])}}
	xml := `<package version="2.0"><name>demo</name><channel>pecl.php.net</channel><version><release>1.0.0</release></version><providesextension>demo</providesextension></package>`
	for _, tt := range []struct {
		second   string
		manifest *PECLManifest
		valid    bool
	}{{"same", manifest, true}, {"evil", manifest, false}, {"same", nil, false}} {
		path := filepath.Join(t.TempDir(), "demo.tgz")
		file, err := os.Create(path)
		if err != nil {
			t.Fatal(err)
		}
		gz := gzip.NewWriter(file)
		archive := tar.NewWriter(gz)
		for _, entry := range [][2]string{{"package.xml", xml}, {"demo-1.0.0/a.h", "same"}, {"demo-1.0.0/a.h", tt.second}} {
			if err := archive.WriteHeader(&tar.Header{Name: entry[0], Mode: 0600, Size: int64(len(entry[1])), Typeflag: tar.TypeReg}); err != nil {
				t.Fatal(err)
			}
			if _, err := archive.Write([]byte(entry[1])); err != nil {
				t.Fatal(err)
			}
		}
		if archive.Close() != nil || gz.Close() != nil || file.Close() != nil {
			t.Fatal("close archive")
		}
		if err := ValidatePECLArchive(context.Background(), path, "demo", "1.0.0", tt.manifest); (err == nil) != tt.valid {
			t.Errorf("second copy %q, manifest %v: %v", tt.second, tt.manifest != nil, err)
		}
	}
}
