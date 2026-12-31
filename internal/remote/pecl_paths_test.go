package remote

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSafeArchivePath(t *testing.T) {
	for _, name := range []string{"a.c", ".gitignore", "ci/.github/workflows/build.yml", "docs/read me+v2.txt", "a..b", "тест.phpt"} {
		if err := safeArchivePath(name); err != nil {
			t.Errorf("%q rejected: %v", name, err)
		}
	}
	for _, name := range []string{"", ".", "..", "../a", "a/../../b", "/a", "a//b", "a/", `a\b`, "C:/a", "a:b", "nul", "aux.c", "dir/COM1.txt", "a.", "a ", "a\nb", "a\x00b", "con .txt"} {
		if err := safeArchivePath(name); err == nil {
			t.Errorf("%q accepted", name)
		}
	}
}

// Packages may anchor names at "/", contain dotfiles or publish no checksums.
func TestPECLManifestWithRootedNamesAndWithoutChecksums(t *testing.T) {
	const head = `<package version="2.0"><name>demo</name><channel>pecl.php.net</channel><version><release>1.0.0</release></version><contents><dir name="/">`
	const tail = `</dir></contents><providesextension>demo</providesextension></package>`
	const sum = "51037a4a37730f52c8732586d3aaa316" // md5("same")
	files := `<file name="/src/a.c" md5sum="` + sum + `"/><file name=".gitignore" md5sum="` + sum + `"/><file name="b.c"/>`
	for _, tt := range []struct {
		files   string
		archive []string
		valid   bool
	}{
		{files, []string{"src/a.c", ".gitignore", "b.c"}, true},
		{files, []string{"src/a.c", ".gitignore"}, false},
		{files, []string{"src/a.c", ".gitignore", "b.c", "extra.c"}, false},
		{files, []string{"src/a.c", ".gitignore", "b.c", "b.c"}, false},
		{`<file name="a.c" md5sum="short"/>`, []string{"a.c"}, false},
		{`<file name="/../a.c"/>`, []string{"a.c"}, false},
		{`<file name="a.c"/><file name="a.c"/>`, []string{"a.c"}, false},
	} {
		client := NewClient(DefaultClientOptions())
		client.httpClient.HTTPClient.Transport = verificationTransport(func(*http.Request) (*http.Response, error) {
			return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(head + tt.files + tail)), Header: make(http.Header), ContentLength: -1}, nil
		})
		manifest, err := NewPECLAPI(client).GetManifest(context.Background(), "demo", "1.0.0")
		if err == nil {
			var data bytes.Buffer
			gz := gzip.NewWriter(&data)
			tw := tar.NewWriter(gz)
			write := func(name, content string) {
				if err := tw.WriteHeader(&tar.Header{Name: name, Mode: 0600, Size: int64(len(content)), Typeflag: tar.TypeReg}); err != nil {
					t.Fatal(err)
				}
				if _, err := tw.Write([]byte(content)); err != nil {
					t.Fatal(err)
				}
			}
			write("package.xml", head+tail)
			for _, name := range tt.archive {
				write("demo-1.0.0/"+name, "same")
			}
			if tw.Close() != nil || gz.Close() != nil {
				t.Fatal("close archive")
			}
			path := filepath.Join(t.TempDir(), "demo.tgz")
			if err := os.WriteFile(path, data.Bytes(), 0600); err != nil {
				t.Fatal(err)
			}
			err = ValidatePECLArchive(context.Background(), path, "demo", "1.0.0", manifest)
		}
		if (err == nil) != tt.valid {
			t.Errorf("%s with %v: %v", tt.files, tt.archive, err)
		}
	}
}
