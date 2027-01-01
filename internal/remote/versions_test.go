package remote

import (
	"context"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
)

func TestAvailableVersionsAndLatest(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body := `{"8":{"version":"8.6.1"},"7":{"version":"7.4.33"},"3":{"version":"3.0.x (latest)"}}`
		const source = `{"source":[{"filename":"php.tar.gz","sha256":"x"}]}`
		switch r.URL.Query().Get("version") {
		case "8":
			body = strings.ReplaceAll(`{"8.6.1":X,"8.3.9":X,"8.3.10":X,"8.3.x":X}`, "X", source)
		case "7":
			body = `{"7.4.33":` + source + `}`
		case "8.6.1":
			body = `{"version":"8.6.1"}`
		}
		_, _ = w.Write([]byte(body))
	}))
	defer server.Close()
	options := DefaultClientOptions()
	options.Mirror = server.URL
	api := NewPHPNetAPI(NewClient(options))
	for prefix, want := range map[string][]string{
		"":    {"8.6.1", "8.3.10", "8.3.9", "7.4.33"},
		"8.3": {"8.3.10", "8.3.9"},
	} {
		got, err := api.GetAvailableVersions(context.Background(), prefix)
		if err != nil || !slices.Equal(got, want) {
			t.Errorf("%q: %v, %v", prefix, got, err)
		}
	}
	if _, err := api.GetAvailableVersions(context.Background(), "8.9"); err == nil {
		t.Error("empty branch accepted")
	}
	for _, name := range []string{"latest", "stable"} {
		if version, _, err := api.ResolveVersion(context.Background(), name); err != nil || version != "8.6.1" {
			t.Errorf("%s: %s, %v", name, version, err)
		}
	}
}
