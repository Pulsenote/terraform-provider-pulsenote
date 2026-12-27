package client

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

func newTestClient(t *testing.T, h http.HandlerFunc) *Client {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	c, err := New(Options{BaseURL: srv.URL, APIKey: "pk_live_test"})
	if err != nil {
		t.Fatal(err)
	}
	c.MinBackoff = time.Millisecond
	c.MaxBackoff = 5 * time.Millisecond
	return c
}

func TestSendsAPIKeyAndDecodes(t *testing.T) {
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("X-API-Key"); got != "pk_live_test" {
			t.Errorf("X-API-Key = %q", got)
		}
		if r.URL.Path != "/api/v1/monitors/abc" {
			t.Errorf("path = %q", r.URL.Path)
		}
		_, _ = w.Write([]byte(`{"id":"abc","name":"x"}`))
	})
	var m Monitor
	if err := c.Get(context.Background(), "/api/v1/monitors/abc", &m); err != nil {
		t.Fatal(err)
	}
	if m.ID != "abc" || m.Name != "x" {
		t.Fatalf("decoded %+v", m)
	}
}

func TestQueryStringIsKept(t *testing.T) {
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/templates" || r.URL.Query().Get("locale") != "pl" {
			t.Errorf("got %s", r.URL.String())
		}
		_, _ = w.Write([]byte(`[]`))
	})
	var out []Template
	if err := c.Get(context.Background(), "/api/v1/templates?locale=pl", &out); err != nil {
		t.Fatal(err)
	}
}

func TestRetriesGetOn5xxAnd429(t *testing.T) {
	var calls atomic.Int32
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		switch calls.Add(1) {
		case 1:
			w.WriteHeader(http.StatusInternalServerError)
		case 2:
			w.Header().Set("Retry-After", "0")
			w.WriteHeader(http.StatusTooManyRequests)
		default:
			_, _ = w.Write([]byte(`{"id":"ok"}`))
		}
	})
	var m Monitor
	if err := c.Get(context.Background(), "/x", &m); err != nil {
		t.Fatal(err)
	}
	if calls.Load() != 3 || m.ID != "ok" {
		t.Fatalf("calls=%d id=%q", calls.Load(), m.ID)
	}
}

func TestPostIsNotRetriedOn500(t *testing.T) {
	var calls atomic.Int32
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.WriteHeader(http.StatusInternalServerError)
	})
	err := c.Post(context.Background(), "/x", map[string]any{"a": 1}, nil)
	var apiErr *APIError
	if !errors.As(err, &apiErr) || apiErr.StatusCode != 500 {
		t.Fatalf("err = %v", err)
	}
	if calls.Load() != 1 {
		t.Fatalf("POST was sent %d times; a 500 may have created the resource", calls.Load())
	}
}

func TestPostIsRetriedOn429And503(t *testing.T) {
	var calls atomic.Int32
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		switch calls.Add(1) {
		case 1:
			w.WriteHeader(http.StatusTooManyRequests)
		case 2:
			w.WriteHeader(http.StatusServiceUnavailable)
		default:
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{"id":"new"}`))
		}
	})
	var m Monitor
	if err := c.Post(context.Background(), "/x", map[string]any{}, &m); err != nil {
		t.Fatal(err)
	}
	if calls.Load() != 3 {
		t.Fatalf("calls = %d", calls.Load())
	}
}

func TestGivesUpAfterMaxRetries(t *testing.T) {
	var calls atomic.Int32
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.WriteHeader(http.StatusBadGateway)
	})
	c.MaxRetries = 2
	if err := c.Get(context.Background(), "/x", nil); err == nil {
		t.Fatal("expected an error")
	}
	if calls.Load() != 3 {
		t.Fatalf("calls = %d, want 3 (1 + 2 retries)", calls.Load())
	}
}

func TestErrorMessages(t *testing.T) {
	cases := []struct {
		body string
		want string
	}{
		{`{"statusCode":403,"message":"Plan limit reached: 10 HTTP monitors","error":"Forbidden"}`, "Plan limit reached: 10 HTTP monitors"},
		{`{"statusCode":400,"message":["url must be a URL","name too long"],"error":"Bad Request"}`, "url must be a URL; name too long"},
		{`{"statusCode":404,"error":"Not Found"}`, "Not Found"},
		{`upstream down`, "upstream down"},
	}
	for _, tc := range cases {
		if got := errorMessage([]byte(tc.body)); got != tc.want {
			t.Errorf("errorMessage(%s) = %q, want %q", tc.body, got, tc.want)
		}
	}
}

func TestIsNotFound(t *testing.T) {
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte(`{"statusCode":404,"message":"No such monitor"}`))
	})
	err := c.Get(context.Background(), "/x", nil)
	if !IsNotFound(err) {
		t.Fatalf("IsNotFound(%v) = false", err)
	}
	if want := "GET /x returned 404: No such monitor"; err.Error() != want {
		t.Fatalf("Error() = %q, want %q", err.Error(), want)
	}
}

func TestNewValidates(t *testing.T) {
	if _, err := New(Options{APIKey: ""}); err == nil {
		t.Error("missing key accepted")
	}
	if _, err := New(Options{APIKey: "k", BaseURL: "api.pulsenote.eu"}); err == nil {
		t.Error("relative base URL accepted")
	}
	c, err := New(Options{APIKey: "k"})
	if err != nil || c.baseURL.String() != DefaultBaseURL {
		t.Errorf("default base URL: %v %v", c, err)
	}
}

func TestRetryAfterIsCapped(t *testing.T) {
	c := &Client{MinBackoff: time.Second, MaxBackoff: 3 * time.Second}
	if d := c.backoff(0, "120"); d != 3*time.Second {
		t.Fatalf("backoff = %v", d)
	}
	if d := c.backoff(10, ""); d > 3*time.Second || d < 1500*time.Millisecond {
		t.Fatalf("backoff = %v", d)
	}
}
