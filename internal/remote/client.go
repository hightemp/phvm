// Package remote provides HTTP client and remote API access for phvm.
package remote

import (
	"context"
	"fmt"
	"net/http"
	"time"

	"github.com/hashicorp/go-retryablehttp"

	"github.com/hightemp/phvm/internal/redact"
)

// Client is an HTTP client with retry support.
type Client struct {
	httpClient *retryablehttp.Client
	userAgent  string
	mirror     string
}

// ClientOptions holds client configuration.
type ClientOptions struct {
	UserAgent string
	Timeout   time.Duration // Longest wait for a response or the next bytes, not for a whole file.
	Retries   int
	Mirror    string
	Transport http.RoundTripper
}

// DefaultClientOptions returns default client options.
func DefaultClientOptions() ClientOptions {
	return ClientOptions{
		UserAgent: "phvm/1.0.0",
		Timeout:   60 * time.Second,
		Retries:   3,
		Mirror:    "https://www.php.net",
	}
}

// NewClient creates a new Client.
func NewClient(opts ClientOptions) *Client {
	retryClient := retryablehttp.NewClient()
	retryClient.RetryMax = opts.Retries
	retryClient.RetryWaitMin = 1 * time.Second
	retryClient.RetryWaitMax = 30 * time.Second
	retryClient.HTTPClient.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		if len(via) >= 10 {
			return &permanentError{"too many redirects"}
		}
		if len(via) > 0 && via[0].URL.Scheme == "https" && req.URL.Scheme != "https" {
			return &permanentError{"HTTPS redirect downgrade rejected"}
		}
		return nil
	}
	if opts.Transport != nil {
		retryClient.HTTPClient.Transport = opts.Transport
	}
	retryClient.HTTPClient.Transport = &idleTransport{base: retryClient.HTTPClient.Transport, timeout: opts.Timeout}
	retryClient.Logger = nil // Disable default logging
	retryClient.CheckRetry = checkRetry
	retryClient.Backoff = retryDelay

	return &Client{
		httpClient: retryClient,
		userAgent:  opts.UserAgent,
		mirror:     opts.Mirror,
	}
}

// Get performs a GET request.
func (c *Client) Get(ctx context.Context, url string) (*http.Response, error) {
	return c.get(ctx, url, nil)
}

func (c *Client) get(ctx context.Context, url string, header http.Header) (*http.Response, error) {
	if c == nil {
		return nil, fmt.Errorf("HTTP client is not configured")
	}
	req, err := retryablehttp.NewRequestWithContext(ctx, "GET", url, nil)
	if err != nil {
		return nil, fmt.Errorf("create request: %w", redact.Error(err, url))
	}

	req.Header.Set("User-Agent", c.userAgent)
	req.Header.Set("Accept", "*/*")
	for key, values := range header {
		req.Header[key] = values
	}

	resp, err := c.do(req)
	if err != nil {
		return nil, fmt.Errorf("execute request: %w", redact.Error(err, url))
	}

	return resp, nil
}

// GetJSON performs a GET request expecting JSON response.
func (c *Client) GetJSON(ctx context.Context, url string) (*http.Response, error) {
	req, err := retryablehttp.NewRequestWithContext(ctx, "GET", url, nil)
	if err != nil {
		return nil, fmt.Errorf("create request: %w", redact.Error(err, url))
	}

	req.Header.Set("User-Agent", c.userAgent)
	req.Header.Set("Accept", "application/json")

	resp, err := c.do(req)
	if err != nil {
		return nil, fmt.Errorf("execute request: %w", redact.Error(err, url))
	}

	return resp, nil
}

// Head performs a HEAD request.
func (c *Client) Head(ctx context.Context, url string) (*http.Response, error) {
	req, err := retryablehttp.NewRequestWithContext(ctx, "HEAD", url, nil)
	if err != nil {
		return nil, fmt.Errorf("create request: %w", redact.Error(err, url))
	}

	req.Header.Set("User-Agent", c.userAgent)

	resp, err := c.do(req)
	if err != nil {
		return nil, fmt.Errorf("execute request: %w", redact.Error(err, url))
	}

	return resp, nil
}

// Exists checks if a URL exists (returns 200).
func (c *Client) Exists(ctx context.Context, url string) bool {
	resp, err := c.Head(ctx, url)
	if err != nil {
		return false
	}
	resp.Body.Close()
	return resp.StatusCode == http.StatusOK
}

// Mirror returns the configured mirror URL.
func (c *Client) Mirror() string {
	return c.mirror
}

// SetMirror sets the mirror URL.
func (c *Client) SetMirror(mirror string) {
	c.mirror = mirror
}

// DefaultClient returns a client with default options.
var DefaultClient = NewClient(DefaultClientOptions())
