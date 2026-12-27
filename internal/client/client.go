// Package client is a small HTTP client for the parts of the Pulsenote API the
// Terraform provider manages. It is hand-written rather than generated: the
// provider needs explicit JSON nulls (to clear a field with PATCH), retry
// rules that differ per method, and readable errors, and a generated client
// gets none of those right by default.
package client

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// DefaultBaseURL is the production API.
const DefaultBaseURL = "https://api.pulsenote.eu"

// Client talks to the Pulsenote API with an API key.
type Client struct {
	baseURL    *url.URL
	apiKey     string
	userAgent  string
	httpClient *http.Client

	// MaxRetries is how many times a retryable response (429, 5xx) is retried.
	MaxRetries int
	// MinBackoff is the first wait between retries; it doubles each time, up to
	// MaxBackoff, with jitter. A Retry-After header overrides it.
	MinBackoff time.Duration
	MaxBackoff time.Duration
}

// Options configure a Client.
type Options struct {
	BaseURL    string
	APIKey     string
	UserAgent  string
	HTTPClient *http.Client
}

// New returns a Client. BaseURL defaults to DefaultBaseURL.
func New(opts Options) (*Client, error) {
	raw := strings.TrimRight(opts.BaseURL, "/")
	if raw == "" {
		raw = DefaultBaseURL
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme == "" || u.Host == "" {
		return nil, fmt.Errorf("base_url %q is not an absolute URL", opts.BaseURL)
	}
	if u.Scheme != "https" && u.Scheme != "http" {
		return nil, fmt.Errorf("base_url %q must use http or https", opts.BaseURL)
	}
	if opts.APIKey == "" {
		return nil, errors.New("an API key is required")
	}
	hc := opts.HTTPClient
	if hc == nil {
		hc = &http.Client{Timeout: 60 * time.Second}
	}
	ua := opts.UserAgent
	if ua == "" {
		ua = "terraform-provider-pulsenote"
	}
	return &Client{
		baseURL:    u,
		apiKey:     opts.APIKey,
		userAgent:  ua,
		httpClient: hc,
		MaxRetries: 4,
		MinBackoff: 500 * time.Millisecond,
		MaxBackoff: 30 * time.Second,
	}, nil
}

// APIError is a non-2xx answer from the API.
type APIError struct {
	StatusCode int
	Method     string
	Path       string
	// Message is the API's own explanation (NestJS `message`, joined when it is
	// a list of validation errors).
	Message string
}

func (e *APIError) Error() string {
	msg := e.Message
	if msg == "" {
		msg = http.StatusText(e.StatusCode)
	}
	return fmt.Sprintf("%s %s returned %d: %s", e.Method, e.Path, e.StatusCode, msg)
}

// Hint explains, in a sentence, what usually causes this status. Empty when
// there is nothing useful to add to the API's own message.
func (e *APIError) Hint() string {
	switch e.StatusCode {
	case http.StatusUnauthorized:
		return "The API key was refused. Check api_key / PULSENOTE_API_KEY: it must be a live key (pk_live_…) that is not revoked or expired, and the caller's IP must be in the key's allowlist if it has one."
	case http.StatusForbidden:
		return "The API refused this action. Usually a plan limit (upgrade the plan or remove resources), a suspended or held account, or an endpoint that an API key may not use."
	case http.StatusConflict:
		return "The resource conflicts with one that already exists (a domain, slug or name that is taken). Import the existing one with `terraform import` instead of creating it."
	case http.StatusTooManyRequests:
		return "Rate limited, and still limited after the retries. Lower -parallelism or try again later."
	}
	if e.StatusCode >= 500 {
		return "The Pulsenote API had an internal error, and it persisted through the retries. Try again later."
	}
	return ""
}

// IsNotFound reports whether err is a 404 from the API.
func IsNotFound(err error) bool {
	var apiErr *APIError
	return errors.As(err, &apiErr) && apiErr.StatusCode == http.StatusNotFound
}

// Get sends a GET and decodes the answer into out (unless out is nil).
func (c *Client) Get(ctx context.Context, path string, out any) error {
	return c.Do(ctx, http.MethodGet, path, nil, out)
}

// Post sends a POST with a JSON body.
func (c *Client) Post(ctx context.Context, path string, body, out any) error {
	return c.Do(ctx, http.MethodPost, path, body, out)
}

// Patch sends a PATCH with a JSON body.
func (c *Client) Patch(ctx context.Context, path string, body, out any) error {
	return c.Do(ctx, http.MethodPatch, path, body, out)
}

// Put sends a PUT with a JSON body.
func (c *Client) Put(ctx context.Context, path string, body, out any) error {
	return c.Do(ctx, http.MethodPut, path, body, out)
}

// Delete sends a DELETE.
func (c *Client) Delete(ctx context.Context, path string) error {
	return c.Do(ctx, http.MethodDelete, path, nil, nil)
}

// Do sends one request, retrying what is safe to retry.
//
// GET, PUT, PATCH and DELETE are retried on 429 and every 5xx. POST creates
// things, so it is retried only on answers that mean the request was not
// processed: 429 (the throttler refuses before the handler runs) and 502/503
// (no upstream took it). A 500 or 504 on a POST may have created the resource,
// and a blind retry would create it twice.
func (c *Client) Do(ctx context.Context, method, path string, body, out any) error {
	var payload []byte
	if body != nil {
		var err error
		payload, err = json.Marshal(body)
		if err != nil {
			return fmt.Errorf("encoding request body: %w", err)
		}
	}
	target := c.baseURL.JoinPath(path)
	if i := strings.IndexByte(path, '?'); i >= 0 {
		target = c.baseURL.JoinPath(path[:i])
		target.RawQuery = path[i+1:]
	}

	for attempt := 0; ; attempt++ {
		var reader io.Reader
		if payload != nil {
			reader = bytes.NewReader(payload)
		}
		req, err := http.NewRequestWithContext(ctx, method, target.String(), reader)
		if err != nil {
			return err
		}
		req.Header.Set("X-API-Key", c.apiKey)
		req.Header.Set("Accept", "application/json")
		req.Header.Set("User-Agent", c.userAgent)
		if payload != nil {
			req.Header.Set("Content-Type", "application/json")
		}

		resp, err := c.httpClient.Do(req)
		if err != nil {
			// A transport error on an idempotent request is worth another try;
			// on a POST we cannot know whether it arrived.
			if method != http.MethodPost && attempt < c.MaxRetries && ctx.Err() == nil {
				if werr := c.wait(ctx, attempt, ""); werr != nil {
					return werr
				}
				continue
			}
			return fmt.Errorf("%s %s: %w", method, path, err)
		}
		data, readErr := io.ReadAll(io.LimitReader(resp.Body, 10<<20))
		_ = resp.Body.Close()
		if readErr != nil {
			return fmt.Errorf("%s %s: reading response: %w", method, path, readErr)
		}

		if resp.StatusCode >= 200 && resp.StatusCode < 300 {
			if out == nil || len(bytes.TrimSpace(data)) == 0 {
				return nil
			}
			if err := json.Unmarshal(data, out); err != nil {
				return fmt.Errorf("%s %s: decoding response: %w", method, path, err)
			}
			return nil
		}

		if retryable(method, resp.StatusCode) && attempt < c.MaxRetries {
			if werr := c.wait(ctx, attempt, resp.Header.Get("Retry-After")); werr != nil {
				return werr
			}
			continue
		}
		return &APIError{
			StatusCode: resp.StatusCode,
			Method:     method,
			Path:       path,
			Message:    errorMessage(data),
		}
	}
}

func retryable(method string, status int) bool {
	if method == http.MethodPost {
		return status == http.StatusTooManyRequests || status == http.StatusBadGateway || status == http.StatusServiceUnavailable
	}
	return status == http.StatusTooManyRequests || status >= 500
}

func (c *Client) wait(ctx context.Context, attempt int, retryAfter string) error {
	d := c.backoff(attempt, retryAfter)
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

func (c *Client) backoff(attempt int, retryAfter string) time.Duration {
	if retryAfter != "" {
		if secs, err := strconv.Atoi(strings.TrimSpace(retryAfter)); err == nil && secs >= 0 {
			return min(time.Duration(secs)*time.Second, c.MaxBackoff)
		}
		if when, err := http.ParseTime(retryAfter); err == nil {
			if d := time.Until(when); d > 0 {
				return min(d, c.MaxBackoff)
			}
			return 0
		}
	}
	d := c.MinBackoff << attempt
	if d <= 0 || d > c.MaxBackoff {
		d = c.MaxBackoff
	}
	// Full jitter over the upper half, so parallel resources do not retry in step.
	half := d / 2
	if half > 0 {
		d = half + time.Duration(rand.Int64N(int64(half)+1))
	}
	return d
}

// errorMessage pulls the human part out of an error body. The API answers in
// NestJS's shape {statusCode, message, error}, where message is a string or,
// for validation errors, a list of strings.
func errorMessage(data []byte) string {
	var body struct {
		Message json.RawMessage `json:"message"`
		Error   string          `json:"error"`
	}
	if err := json.Unmarshal(data, &body); err == nil && len(body.Message) > 0 {
		var s string
		if json.Unmarshal(body.Message, &s) == nil && s != "" {
			return s
		}
		var list []string
		if json.Unmarshal(body.Message, &list) == nil && len(list) > 0 {
			return strings.Join(list, "; ")
		}
	}
	if body.Error != "" {
		return body.Error
	}
	text := strings.TrimSpace(string(data))
	if len(text) > 300 {
		text = text[:300] + "…"
	}
	return text
}
