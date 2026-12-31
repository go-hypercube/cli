package inspectclient

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"
)

// TestClientWireContract exercises real authenticated GET requests and all DTOs.
func TestClientWireContract(t *testing.T) {
	requests := make(chan string, 8)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.Header.Get("Authorization") != "Bearer credential" || r.Header.Get("X-Inspect-Key") != "other-credential" || r.Header.Get("Accept") != "application/json" {
			t.Errorf("unexpected request method or authentication")
			w.WriteHeader(http.StatusForbidden)
			return
		}
		requests <- r.URL.RequestURI()
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/_inspect/api/entries":
			if r.URL.Query().Get("limit") != "200" || r.URL.Query().Get("category") != "queries" || r.URL.Query().Get("source") != "plugin/one" || r.URL.Query().Get("status") != "failed" || r.URL.Query().Get("search") != "x & y" || r.URL.Query().Get("failures") != "true" || r.URL.Query().Get("cursor") != "opaque+/=" {
				t.Errorf("unexpected encoded filters: %v", r.URL.Query())
			}
			_, _ = fmt.Fprint(w, `{"Entries":[{"ID":"entry-1","Category":"queries","Source":"plugin/one","Title":"read","Time":"2026-01-01T00:00:00Z","Duration":42,"ActivityID":"activity","ParentID":"parent","RootID":"root","MessageID":"message","Data":{"safe":"value"},"Failed":true,"Finished":true}],"Next":"next-token"}`)
		case "/_inspect/api/entries/entry-1":
			_, _ = fmt.Fprint(w, `{"ID":"entry-1","Started":true,"Failed":true,"Incomplete":true,"Truncated":true,"Instant":true,"Stages":[{"Phase":"delivery","Status":"failed","Error":"safe","Duration":12,"Time":"2026-01-01T00:00:00Z"}]}`)
		case "/_inspect/api/entries/entry-1/related":
			if r.URL.Query().Get("limit") != "50" || r.URL.Query().Get("by") != "message" && r.URL.Query().Get("by") != "activity" {
				t.Errorf("unexpected related filters: %v", r.URL.Query())
			}
			_, _ = fmt.Fprint(w, `{"Entries":[],"Next":""}`)
		case "/_inspect/api/diagnostics":
			_, _ = fmt.Fprint(w, `{"Accepted":1,"Processed":2,"QueueDrops":3,"RedactionFailures":4,"StorageFailures":5,"Truncated":6,"Retention":{"Entries":7,"Bytes":8,"HistoryTruncated":9,"Evicted":10},"Bus":{"Total":{"Accepted":11,"Delivered":12,"Dropped":13,"Errors":14,"Panics":15,"Timeouts":16},"Listeners":[{"Owner":"plugin","Name":"listener","Closing":true,"Statistics":{"Delivered":17}}]}}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	headers := map[string]string{"Authorization": "Bearer credential", "X-Inspect-Key": "other-credential"}
	client, err := New(server.URL+"/_inspect/", headers)
	if err != nil {
		t.Fatal(err)
	}
	if client.http.Timeout != 5*time.Second || client.http.Jar != nil {
		t.Fatal("unexpected timeout or cookie persistence")
	}
	headers["Authorization"] = "changed"
	page, err := client.Entries(t.Context(), Query{Category: "queries", Source: "plugin/one", Status: "failed", Search: "x & y", Failures: true, Cursor: "opaque+/=", Limit: 1000})
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Entries) != 1 || page.Next != "next-token" || page.Entries[0].ID != "entry-1" || page.Entries[0].Duration != 42 || page.Entries[0].Data["safe"] != "value" || !page.Entries[0].Failed || page.Entries[0].Time.IsZero() || page.Entries[0].MessageID != "message" {
		t.Fatalf("unexpected decoded page: %+v", page)
	}
	entry, err := client.Entry(t.Context(), "entry-1")
	if err != nil || !entry.Started || !entry.Incomplete || !entry.Instant || !entry.Truncated || len(entry.Stages) != 1 || entry.Stages[0].Phase != "delivery" || entry.Stages[0].Duration != 12 || entry.Stages[0].Error != "safe" {
		t.Fatalf("unexpected decoded detail: %+v %v", entry, err)
	}
	for _, by := range []string{"message", "activity", ""} {
		if _, err := client.Related(t.Context(), "entry-1", by, Query{}); err != nil {
			t.Fatal(err)
		}
	}
	d, err := client.Diagnostics(t.Context())
	if err != nil || d.Accepted != 1 || d.Processed != 2 || d.QueueDrops != 3 || d.RedactionFailures != 4 || d.StorageFailures != 5 || d.Truncated != 6 || d.Retention != (Retention{Entries: 7, Bytes: 8, HistoryTruncated: 9, Evicted: 10}) || d.Bus.Total.Timeouts != 16 || len(d.Bus.Listeners) != 1 || d.Bus.Listeners[0].Statistics.Delivered != 17 {
		t.Fatalf("unexpected diagnostics: %+v %v", d, err)
	}
	if len(requests) != 6 {
		t.Fatalf("received %d requests, want 6", len(requests))
	}
}

// TestNewValidation rejects unsafe URL and header configuration without echoing it.
func TestNewValidation(t *testing.T) {
	for _, base := range []string{"", "localhost:8080/_inspect", "/_inspect", "ftp://example.test/_inspect", "http:///missing", "http://user:credential@example.test/_inspect", "http://credential@example.test", "http://example.test/_inspect?token=credential", "http://example.test/_inspect?", "http://example.test/_inspect#credential", "http://example.test/_inspect#", "http://example.test:bad/_inspect", "http://example.test:0", "http://example.test:65536", "http://example.test/a/../b", "http://example.test/a//b", "http://example.test/%2fcredential", "http://example.test/credential\n"} {
		t.Run(base, func(t *testing.T) {
			_, err := New(base, nil)
			if err != ErrInvalidURL {
				t.Fatalf("unsafe validation result: %v", err)
			}
		})
	}
	for _, headers := range []map[string]string{{"bad credential": "value"}, {"Authorization": "credential\r\nOther: value"}, {"Authorization": "credential\x00"}, {"": "credential"}, {"Host": "credential"}, {"Connection": "credential"}, {"Authorization": "credential", "authorization": "other"}, {"X-Key": strings.Repeat("credential", 10000)}} {
		_, err := New("https://example.test/_inspect", headers)
		if !errors.Is(err, ErrInvalidHeaders) || strings.Contains(err.Error(), "credential") {
			t.Fatalf("unsafe header validation result: %v", err)
		}
	}
	for _, base := range []string{"http://localhost:8080/_inspect", "https://example.test/_inspect/", "http://[::1]:8080/_inspect", "http://localhost:8080"} {
		if _, err := New(base, nil); err != nil {
			t.Fatalf("valid URL rejected: %v", err)
		}
	}
}

// TestHeadersFromEnv validates JSON header maps without exposing the variable.
func TestHeadersFromEnv(t *testing.T) {
	if headers, err := HeadersFromEnv(""); err != nil || len(headers) != 0 {
		t.Fatalf("empty configuration: %v %v", headers, err)
	}
	const name = "HYPERCUBE_TEST_INSPECT_HEADERS"
	t.Setenv(name, `{"Authorization":"Bearer credential","X-Key":"credential"}`)
	headers, err := HeadersFromEnv(name)
	if err != nil || !reflect.DeepEqual(headers, map[string]string{"Authorization": "Bearer credential", "X-Key": "credential"}) {
		t.Fatal("valid environment authentication rejected")
	}
	for _, value := range []string{"", "null", "[]", `{"Authorization":123}`, `{"Authorization":"credential"} trailing`, `{"Authorization":"credential\r\nother"}`, `{"credential":"unterminated}`, strings.Repeat("credential", 10000)} {
		t.Setenv(name, value)
		if _, err := HeadersFromEnv(name); !errors.Is(err, ErrInvalidHeaders) || strings.Contains(err.Error(), "credential") {
			t.Fatalf("unsafe environment error: %v", err)
		}
	}
	if _, err := HeadersFromEnv("HYPERCUBE_MISSING_CREDENTIAL_ENVIRONMENT"); !errors.Is(err, ErrInvalidHeaders) {
		t.Fatalf("missing environment: %v", err)
	}
}

// TestResponseBoundsAndRedaction refuses malformed and oversized server content.
func TestResponseBoundsAndRedaction(t *testing.T) {
	tests := []struct {
		// name identifies the failure shape.
		name string
		// body contains deliberately untrusted response text.
		body string
		// status selects the response code.
		status int
		// want identifies the sanitized failure.
		want error
	}{
		{name: "malformed", body: `{"credential":`, want: ErrInvalidResponse},
		{name: "wrong type", body: `{"Entries":"credential"}`, want: ErrInvalidResponse},
		{name: "trailing object", body: `{} {"credential":"secret"}`, want: ErrInvalidResponse},
		{name: "null", body: `null`, want: ErrInvalidResponse},
		{name: "array", body: `[]`, want: ErrInvalidResponse},
		{name: "empty", body: "", want: ErrInvalidResponse},
		{name: "oversized", body: `{"credential":"` + strings.Repeat("x", maxResponseBytes) + `"}`, want: ErrResponseTooLarge},
		{name: "forbidden", body: `credential from authorization`, status: http.StatusForbidden},
		{name: "missing", body: `credential from query`, status: http.StatusNotFound},
		{name: "unavailable", body: `credential panic text`, status: http.StatusServiceUnavailable},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if tt.status != 0 {
					w.WriteHeader(tt.status)
				}
				// Flush ensures oversized detection also works without Content-Length.
				w.(http.Flusher).Flush()
				_, _ = fmt.Fprint(w, tt.body)
			}))
			defer server.Close()
			client := testClient(t, server.URL)
			_, err := client.Entries(t.Context(), Query{Search: "credential"})
			if err == nil || strings.Contains(err.Error(), "credential") || strings.Contains(err.Error(), server.URL) {
				t.Fatalf("unsafe response error: %v", err)
			}
			if tt.want != nil && !errors.Is(err, tt.want) {
				t.Fatalf("got %v, want %v", err, tt.want)
			}
			if tt.status != 0 {
				var status *StatusError
				if !errors.As(err, &status) || status.StatusCode != tt.status {
					t.Fatalf("unexpected status classification: %v", err)
				}
			}
		})
	}
}

// TestRedirectRefusal ensures credentials never reach a redirect destination.
func TestRedirectRefusal(t *testing.T) {
	destination := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Error("followed redirect with authentication")
		_, _ = fmt.Fprint(w, `{}`)
	}))
	defer destination.Close()
	for _, code := range []int{http.StatusMovedPermanently, http.StatusFound, http.StatusSeeOther, http.StatusTemporaryRedirect, http.StatusPermanentRedirect} {
		t.Run(fmt.Sprint(code), func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				http.Redirect(w, r, destination.URL+"/?credential=secret", code)
			}))
			defer server.Close()
			_, err := testClient(t, server.URL).Diagnostics(t.Context())
			var status *StatusError
			if !errors.As(err, &status) || status.StatusCode != code || strings.Contains(err.Error(), "credential") {
				t.Fatalf("unexpected redirect result: %v", err)
			}
		})
	}
}

// TestCancellation joins an in-flight request through explicit readiness.
func TestCancellation(t *testing.T) {
	ready := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		close(ready)
		<-r.Context().Done()
	}))
	defer server.Close()
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := make(chan error, 1)
	client := testClient(t, server.URL)
	go func() {
		_, err := client.Diagnostics(ctx)
		done <- err
	}()
	select {
	case <-ready:
	case err := <-done:
		t.Fatalf("request failed before readiness: %v", err)
	case <-t.Context().Done():
		t.Fatal("request did not start")
	}
	cancel()
	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Fatalf("unexpected cancellation: %v", err)
	}
	deadlineCtx, deadlineCancel := context.WithDeadline(t.Context(), time.Unix(0, 0))
	defer deadlineCancel()
	if _, err := client.Diagnostics(deadlineCtx); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("unexpected expired deadline: %v", err)
	}
}

// TestInvalidQueriesNeverRequest rejects route traversal and invalid limits.
func TestInvalidQueriesNeverRequest(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Error("invalid query reached server")
	}))
	defer server.Close()
	client := testClient(t, server.URL)
	for _, id := range []string{"", ".", "..", "../credential", "a/b", "a%2fb", "a?credential", "a#credential", "a\ncredential", strings.Repeat("x", 4097)} {
		if _, err := client.Entry(t.Context(), id); !errors.Is(err, ErrInvalidQuery) {
			t.Fatalf("unexpected entry validation: %v", err)
		}
		if _, err := client.Related(t.Context(), id, "activity", Query{}); !errors.Is(err, ErrInvalidQuery) {
			t.Fatalf("unexpected related validation: %v", err)
		}
	}
	if _, err := client.Related(t.Context(), "entry", "credential", Query{}); !errors.Is(err, ErrInvalidQuery) {
		t.Fatalf("unexpected correlation validation: %v", err)
	}
	if _, err := client.Entries(t.Context(), Query{Limit: -1}); !errors.Is(err, ErrInvalidQuery) {
		t.Fatalf("unexpected limit validation: %v", err)
	}
	for _, query := range []Query{{Search: strings.Repeat("x", 4097)}, {Cursor: strings.Repeat("x", 4097)}} {
		if _, err := client.Entries(t.Context(), query); !errors.Is(err, ErrInvalidQuery) {
			t.Fatalf("unexpected oversized query validation: %v", err)
		}
	}
}

// TestContentLengthAndExactLimit verifies both declared and actual response bounds.
func TestContentLengthAndExactLimit(t *testing.T) {
	for _, oversized := range []bool{false, true} {
		t.Run(fmt.Sprint(oversized), func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if oversized {
					w.Header().Set("Content-Length", fmt.Sprint(maxResponseBytes+1))
					return
				}
				_, _ = fmt.Fprint(w, "{}"+strings.Repeat(" ", maxResponseBytes-2))
			}))
			defer server.Close()
			_, err := testClient(t, server.URL).Diagnostics(t.Context())
			if oversized && !errors.Is(err, ErrResponseTooLarge) || !oversized && err != nil {
				t.Fatalf("unexpected declared/exact-limit response: %v", err)
			}
		})
	}
}

// TestTransportErrorSanitized excludes destination and query values on failures.
func TestTransportErrorSanitized(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	client := testClient(t, server.URL)
	server.Close()
	_, err := client.Entries(t.Context(), Query{Search: "credential"})
	if err != ErrUnavailable {
		t.Fatalf("unsafe transport error: %v", err)
	}
}

// testClient returns a configured client while keeping credentials out of failures.
func testClient(t *testing.T, base string) *Client {
	t.Helper()
	client, err := New(base, map[string]string{"Authorization": "Bearer credential"})
	if err != nil {
		t.Fatal(err)
	}
	return client
}

// TestNullHeaderValue rejects JSON null instead of silently dropping authentication.
func TestNullHeaderValue(t *testing.T) {
	t.Setenv("HYPERCUBE_TEST_NULL_HEADERS", `{"Authorization":null}`)
	if _, err := HeadersFromEnv("HYPERCUBE_TEST_NULL_HEADERS"); !errors.Is(err, ErrInvalidHeaders) {
		t.Fatalf("expected invalid headers, got %v", err)
	}
}
