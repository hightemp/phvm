package remote

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func testClient(timeout time.Duration, retries int) *Client {
	client := NewClient(ClientOptions{Timeout: timeout, Retries: retries})
	client.httpClient.RetryWaitMin = time.Millisecond
	return client
}

func TestSlowDownloadMayOutlastTheTimeout(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		for range 8 {
			fmt.Fprint(w, "part")
			w.(http.Flusher).Flush()
			time.Sleep(60 * time.Millisecond)
		}
	}))
	defer server.Close()
	d := NewDownloader(testClient(250*time.Millisecond, 0), t.TempDir())
	path, err := d.Download(context.Background(), server.URL, "file")
	if err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(path); string(data) != strings.Repeat("part", 8) {
		t.Errorf("got %q", data)
	}
}

func TestStalledServerIsAbandoned(t *testing.T) {
	for _, body := range []bool{false, true} {
		t.Run(fmt.Sprintf("body=%v", body), func(t *testing.T) {
			done := make(chan struct{})
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				if body {
					fmt.Fprint(w, "part")
					w.(http.Flusher).Flush()
				}
				<-done
			}))
			defer server.Close()
			defer close(done)
			_, err := NewDownloader(testClient(80*time.Millisecond, 0), t.TempDir()).Download(context.Background(), server.URL, "file")
			if err == nil || !strings.Contains(err.Error(), "timeout") {
				t.Errorf("error = %v", err)
			}
		})
	}
}

func TestInterruptedDownloadIsResumed(t *testing.T) {
	const content = "0123456789"
	for _, etag := range []string{`"v1"`, ""} {
		t.Run("etag="+etag, func(t *testing.T) {
			var ranges []string
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				ranges = append(ranges, r.Header.Get("Range"))
				if etag != "" {
					w.Header().Set("ETag", etag)
				}
				if len(ranges) == 1 {
					w.Header().Set("Content-Length", "10")
					fmt.Fprint(w, content[:4])
					w.(http.Flusher).Flush()
					panic(http.ErrAbortHandler)
				}
				if r.Header.Get("Range") == "bytes=4-" && r.Header.Get("If-Range") == etag {
					w.Header().Set("Content-Range", "bytes 4-9/10")
					w.WriteHeader(http.StatusPartialContent)
					fmt.Fprint(w, content[4:])
					return
				}
				fmt.Fprint(w, content)
			}))
			defer server.Close()
			path, err := NewDownloader(testClient(time.Second, 2), t.TempDir()).Download(context.Background(), server.URL, "file")
			if err != nil {
				t.Fatal(err)
			}
			if data, _ := os.ReadFile(path); string(data) != content {
				t.Errorf("got %q", data)
			}
			want := map[string]string{`"v1"`: "|bytes=4-", "": "|"}[etag]
			if got := strings.Join(ranges, "|"); got != want {
				t.Errorf("ranges = %q, want %q", got, want)
			}
		})
	}
}

func TestChangedFileIsNotMixedOnResume(t *testing.T) {
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls++
		w.Header().Set("ETag", fmt.Sprintf(`"v%d"`, calls))
		if calls == 1 {
			w.Header().Set("Content-Length", "10")
			fmt.Fprint(w, "aaaa")
			w.(http.Flusher).Flush()
			panic(http.ErrAbortHandler)
		}
		fmt.Fprint(w, "bb")
	}))
	defer server.Close()
	path, err := NewDownloader(testClient(time.Second, 1), t.TempDir()).Download(context.Background(), server.URL, "file")
	if err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(path); string(data) != "bb" {
		t.Errorf("got %q", data)
	}
}

func TestRetriesAreShortAndSkipPermanentErrors(t *testing.T) {
	var calls atomic.Int32
	handler := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if calls.Add(1) < 3 {
			w.WriteHeader(http.StatusServiceUnavailable)
		}
	})
	server := httptest.NewServer(handler)
	defer server.Close()
	if resp, err := testClient(time.Second, 3).Get(context.Background(), server.URL); err != nil || calls.Load() != 3 {
		t.Errorf("calls=%d err=%v", calls.Load(), err)
	} else {
		_ = resp.Body.Close()
	}
	var opened atomic.Int32
	secure := httptest.NewUnstartedServer(handler)
	secure.Config.ConnState = func(_ net.Conn, state http.ConnState) {
		if state == http.StateNew {
			opened.Add(1)
		}
	}
	secure.StartTLS()
	defer secure.Close()
	if _, err := testClient(time.Second, 3).Get(context.Background(), secure.URL); err == nil || opened.Load() != 1 {
		t.Errorf("certificate error: connections=%d err=%v", opened.Load(), err)
	}
	var total time.Duration
	for attempt := range 3 {
		total += retryDelay(time.Second, 0, attempt, nil)
	}
	if total != 7*time.Second {
		t.Errorf("three retries wait %v", total)
	}
	busy := &http.Response{StatusCode: 429, Header: http.Header{"Retry-After": {"5"}}}
	if delay := retryDelay(time.Second, 0, 0, busy); delay != 5*time.Second {
		t.Errorf("Retry-After ignored: %v", delay)
	}
	busy.Header.Set("Retry-After", "86400")
	if delay := retryDelay(time.Second, 0, 0, busy); delay != time.Minute {
		t.Errorf("Retry-After not limited: %v", delay)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := testClient(time.Second, 3).Get(ctx, server.URL); !errors.Is(err, context.Canceled) {
		t.Errorf("cancelled request: %v", err)
	}
}

func TestWrongSignatureFileIsNotCached(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "php.asc")
	if err := os.WriteFile(path, []byte("<html>proxy"), 0600); err != nil {
		t.Fatal(err)
	}
	reply := "<html>login"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { fmt.Fprint(w, reply) }))
	defer server.Close()
	d := NewDownloader(testClient(time.Second, 0), dir)
	if _, err := d.DownloadChecked(context.Background(), server.URL, "php.asc", DownloadChecks{Validate: validateSignatureFile}); err == nil {
		t.Error("proxy page accepted as a signature")
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Error("proxy page cached")
	}
	reply = "-----BEGIN PGP SIGNATURE-----\nx\n-----END PGP SIGNATURE-----\n"
	if _, err := d.DownloadChecked(context.Background(), server.URL, "php.asc", DownloadChecks{Validate: validateSignatureFile}); err != nil {
		t.Error(err)
	}
}

func TestReleasesWithoutSHA256AreNotOffered(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		old := `"source":[{"filename":"php-5.4.20.tar.gz","md5":"x"}]`
		if r.URL.Query().Get("max") != "" {
			fmt.Fprint(w, `{"5.4.20":{`+old+`},"5.4.45":{"source":[{"filename":"php-5.4.45.tar.gz","sha256":"x"}]}}`)
			return
		}
		fmt.Fprint(w, `{"version":"5.4.20",`+old+`}`)
	}))
	defer server.Close()
	client := testClient(time.Second, 0)
	client.SetMirror(server.URL)
	api := NewPHPNetAPI(client)
	versions, err := api.GetAvailableVersions(context.Background(), "5")
	if err != nil || strings.Join(versions, " ") != "5.4.45" {
		t.Errorf("versions=%v err=%v", versions, err)
	}
	if _, err := api.GetTarballInfo(context.Background(), "5.4.20"); err == nil || !strings.Contains(err.Error(), "SHA256") {
		t.Errorf("unverifiable release: %v", err)
	}
	if _, err := api.GetAvailableVersions(context.Background(), "4"); err == nil {
		t.Error("PHP 4 listed")
	}
}
