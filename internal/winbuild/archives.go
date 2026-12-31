package winbuild

import (
	"archive/zip"
	"context"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/hightemp/phvm/internal/core"
	"github.com/hightemp/phvm/internal/remote"
)

// Fetch verifies the SDK and dependency ZIPs before publishing or reusing them.
// A nonempty work directory is private to one build, never reused as a cache.
func (p Plan) Fetch(ctx context.Context, paths *core.Paths, client *remote.Client, work string) error {
	cache, err := paths.OpenDataDir(paths.Downloads, true)
	if err != nil {
		return err
	}
	defer cache.Close()
	d := remote.NewDownloader(client, paths.Downloads)
	for _, a := range append([]archive{sdk}, p.libs...) {
		path, err := d.DownloadVerified(ctx, a.URL, a.Name, a.SHA256)
		if err != nil {
			return fmt.Errorf("fetch Windows dependency %s: %w", a.Name, err)
		}
		if work == "" {
			continue
		}
		dest, prefix := "deps", ""
		if a.Name == sdk.Name {
			dest, prefix = "sdk", "php-sdk-binary-tools-"+SDKVersion+"/"
		}
		if err := extractZip(ctx, path, filepath.Join(work, dest), prefix); err != nil {
			return fmt.Errorf("extract %s: %w", a.Name, err)
		}
	}
	return nil
}

// DependencyCount is the number of library ZIPs in addition to the SDK.
func (p Plan) DependencyCount() int { return len(p.libs) }

func extractZip(ctx context.Context, filename, dir, prefix string) error {
	z, err := zip.OpenReader(filename)
	if err != nil {
		return err
	}
	defer z.Close()
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer root.Close()
	var remaining uint64 = 1 << 30
	for _, entry := range z.File {
		if err := ctx.Err(); err != nil {
			return err
		}
		name, ok := strings.CutPrefix(entry.Name, prefix)
		if !ok {
			return fmt.Errorf("unexpected SDK root %q", entry.Name)
		}
		if name == "" || entry.FileInfo().IsDir() {
			continue
		}
		if !entry.Mode().IsRegular() || !fs.ValidPath(name) || !filepath.IsLocal(name) || strings.ContainsAny(name, ":\\") {
			return fmt.Errorf("unsafe ZIP entry %q", name)
		}
		if entry.UncompressedSize64 > remaining {
			return fmt.Errorf("ZIP exceeds size limit")
		}
		remaining -= entry.UncompressedSize64
		if err := unpackFile(root, filepath.FromSlash(name), entry); err != nil {
			return err
		}
	}
	return nil
}

func unpackFile(root *os.Root, name string, entry *zip.File) error {
	if err := root.MkdirAll(filepath.Dir(name), 0700); err != nil {
		return err
	}
	in, err := entry.Open()
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := root.OpenFile(name, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0600)
	if err != nil {
		return err
	}
	_, err = io.Copy(out, io.LimitReader(in, (1<<30)+1))
	if closeErr := out.Close(); err == nil {
		err = closeErr
	}
	return err
}
