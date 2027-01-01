package remote

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/hashicorp/go-retryablehttp"

	"github.com/hightemp/phvm/internal/log"
	"github.com/hightemp/phvm/internal/redact"
)

// permanentError marks a failure that another attempt cannot fix.
type permanentError struct{ message string }

func (e *permanentError) Error() string { return e.message }

var errIdle = fmt.Errorf("the server sent nothing before the timeout, see --timeout: %w", context.DeadlineExceeded)

// idleTransport limits waiting for a response and between parts of its body,
// so that a large file may take longer than the timeout.
type idleTransport struct {
	base    http.RoundTripper
	timeout time.Duration
}

func (t *idleTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	base := t.base
	if base == nil {
		base = http.DefaultTransport
	}
	if t.timeout <= 0 {
		return base.RoundTrip(req)
	}
	ctx, cancel := context.WithCancelCause(req.Context())
	timer := time.AfterFunc(t.timeout, func() { cancel(errIdle) })
	resp, err := base.RoundTrip(req.WithContext(ctx))
	if err != nil {
		timer.Stop()
		if errors.Is(context.Cause(ctx), errIdle) {
			err = errIdle
		}
		cancel(nil)
		return nil, err
	}
	timer.Reset(t.timeout)
	resp.Body = &idleBody{ReadCloser: resp.Body, ctx: ctx, cancel: cancel, timer: timer, timeout: t.timeout}
	return resp, nil
}

type idleBody struct {
	io.ReadCloser
	ctx     context.Context
	cancel  context.CancelCauseFunc
	timer   *time.Timer
	timeout time.Duration
}

func (b *idleBody) Read(p []byte) (int, error) {
	n, err := b.ReadCloser.Read(p)
	if err != nil {
		b.timer.Stop()
		if err != io.EOF && errors.Is(context.Cause(b.ctx), errIdle) {
			err = errIdle
		}
		return n, err
	}
	b.timer.Reset(b.timeout)
	return n, nil
}

func (b *idleBody) Close() error {
	b.timer.Stop()
	err := b.ReadCloser.Close()
	b.cancel(nil)
	return err
}

// retryNotice lives in the context of one request.
type retryNotice struct {
	host, url     string
	attempt, last int
	wait          time.Duration
}

type retryNoticeKey struct{}

// do sends a request and tells the user about every retry.
func (c *Client) do(req *retryablehttp.Request) (*http.Response, error) {
	notice := &retryNotice{host: req.URL.Host, url: req.URL.String(), last: c.httpClient.RetryMax, wait: c.httpClient.RetryWaitMin}
	return c.httpClient.Do(req.WithContext(context.WithValue(req.Context(), retryNoticeKey{}, notice)))
}

func checkRetry(ctx context.Context, resp *http.Response, err error) (bool, error) {
	if ctx.Err() != nil {
		return false, ctx.Err()
	}
	var permanent *permanentError
	var dns *net.DNSError
	if errors.As(err, &permanent) || errors.As(err, &dns) && dns.IsNotFound {
		return false, nil
	}
	// This covers certificate errors, bad schemes, 429 and 5xx responses.
	retry, failure := retryablehttp.DefaultRetryPolicy(ctx, resp, err)
	if notice, ok := ctx.Value(retryNoticeKey{}).(*retryNotice); ok && retry && notice.attempt < notice.last {
		reason := "no response"
		if err != nil {
			cause := err
			if inner := errors.Unwrap(err); inner != nil {
				cause = inner // Without the method and the whole URL.
			}
			reason = redact.Error(cause, notice.url).Error()
		} else if resp != nil {
			reason = fmt.Sprintf("HTTP %d", resp.StatusCode)
		}
		delay := retryDelay(notice.wait, 0, notice.attempt, resp)
		notice.attempt++
		log.Warn("Request to %s failed: %s; retrying in %v (%d of %d)", notice.host, reason, delay, notice.attempt, notice.last)
	}
	return retry, failure
}

const longestRetryDelay = time.Minute

// retryDelay waits 1, 2, 4 and up to 8 seconds, or as long as the server asks.
func retryDelay(low, _ time.Duration, attempt int, resp *http.Response) time.Duration {
	if resp != nil && (resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode == http.StatusServiceUnavailable) {
		value := strings.TrimSpace(resp.Header.Get("Retry-After"))
		if seconds, err := strconv.Atoi(value); err == nil && seconds >= 0 {
			return min(time.Duration(min(seconds, 3600))*time.Second, longestRetryDelay)
		}
		if at, err := http.ParseTime(value); err == nil {
			return min(max(time.Until(at), 0), longestRetryDelay).Round(time.Second)
		}
	}
	return low << min(attempt, 3)
}

type zeros struct{}

func (zeros) Read(p []byte) (int, error) { clear(p); return len(p), nil }

type retryTransport struct{ client *retryablehttp.Client }

func (t retryTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	request, err := retryablehttp.FromRequest(req)
	if err != nil {
		return nil, err
	}
	return (&Client{httpClient: t.client}).do(request)
}

type agentTransport struct {
	http.RoundTripper
	agent string
}

func (t agentTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	req = req.Clone(req.Context())
	req.Header.Set("User-Agent", t.agent)
	return t.RoundTripper.RoundTrip(req)
}

// HTTPClient returns a standard client with the same timeout, retries and user
// agent. Its caller controls redirects with CheckRedirect.
func (c *Client) HTTPClient() *http.Client {
	inner := retryablehttp.NewClient()
	inner.HTTPClient = &http.Client{
		Transport:     c.httpClient.HTTPClient.Transport,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	inner.Logger = nil
	inner.RetryMax, inner.RetryWaitMin, inner.RetryWaitMax = c.httpClient.RetryMax, c.httpClient.RetryWaitMin, c.httpClient.RetryWaitMax
	inner.CheckRetry, inner.Backoff = checkRetry, retryDelay
	return &http.Client{Transport: agentTransport{retryTransport{inner}, c.userAgent}}
}
