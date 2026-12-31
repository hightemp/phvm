package remote

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestWindowsTarballUsesGzipAndMatchingVerification(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprint(w, `{"version":"8.4.29","source":[{"filename":"php-8.4.29.tar.xz","sha256":"xz"},{"filename":"php-8.4.29.tar.gz","sha256":"gz"}]}`)
	}))
	defer s.Close()
	opts := DefaultClientOptions()
	opts.Mirror = s.URL
	info, err := NewPHPNetAPI(NewClient(opts)).GetTarballInfo(t.Context(), "8.4.29")
	if err != nil {
		t.Fatal(err)
	}
	if info.Filename != "php-8.4.29.tar.gz" || info.SHA256 != "gz" || info.ASCURL != s.URL+"/distributions/php-8.4.29.tar.gz.asc" {
		t.Fatalf("selected %#v", info)
	}
}
