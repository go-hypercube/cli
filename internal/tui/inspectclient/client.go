package inspectclient

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path"
	"strconv"
	"strings"
	"time"
)

const (
	// requestTimeout bounds every read, including connection and response consumption.
	requestTimeout = 5 * time.Second
	// maxResponseBytes bounds decoded response payloads, including decompression.
	maxResponseBytes = 16 << 20
)

var (
	// ErrInvalidURL identifies an unsafe or malformed dashboard base URL.
	ErrInvalidURL = errors.New("invalid Inspect URL: use an absolute HTTP(S) dashboard URL without credentials, query, or fragment")
	// ErrInvalidHeaders identifies malformed authentication configuration.
	ErrInvalidHeaders = errors.New("invalid Inspect headers: expected an environment JSON object of valid header names and string values")
	// ErrInvalidQuery identifies an invalid limit, entry ID, or correlation mode.
	ErrInvalidQuery = errors.New("invalid Inspect query")
	// ErrUnavailable identifies a transport failure without disclosing its details.
	ErrUnavailable = errors.New("inspect request unavailable")
	// ErrInvalidResponse identifies invalid JSON without exposing response content.
	ErrInvalidResponse = errors.New("invalid Inspect JSON response")
	// ErrResponseTooLarge identifies a response above the bounded payload limit.
	ErrResponseTooLarge = errors.New("inspect response exceeds 16 MiB")
)

// StatusError reports only the HTTP status code, never response bodies or URLs.
type StatusError struct {
	// StatusCode is the unsuccessful HTTP response status.
	StatusCode int
}

// Error provides a safe diagnostic even if the server returned credentials.
func (e *StatusError) Error() string {
	return fmt.Sprintf("inspect request returned HTTP %d", e.StatusCode)
}

// Client is an immutable, concurrency-safe, GET-only Inspect HTTP client.
// Requests time out after five seconds, refuse redirects, and read at most 16 MiB.
type Client struct {
	// base identifies the dashboard mount, without a trailing slash.
	base url.URL
	// headers is a detached, validated authentication snapshot.
	headers http.Header
	// http owns the timeout and redirect policy without a cookie jar.
	http *http.Client
}

// New validates the dashboard URL and copies authentication headers. Credentials
// belong in headers, never the URL. The framework is not a module dependency.
func New(baseURL string, headers map[string]string) (*Client, error) {
	u, err := url.Parse(baseURL)
	if err != nil || u.Scheme != "http" && u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || strings.Contains(baseURL, "#") || u.Opaque != "" || u.RawPath != "" || strings.HasSuffix(u.Host, ":") || strings.ContainsAny(baseURL, "\r\n\t \\{}%") {
		return nil, ErrInvalidURL
	}
	if port := u.Port(); port != "" {
		n, err := strconv.Atoi(port)
		if err != nil || n < 1 || n > 65535 {
			return nil, ErrInvalidURL
		}
	}
	u.Path = strings.TrimSuffix(u.Path, "/")
	if u.Path != "" && path.Clean(u.Path) != u.Path {
		return nil, ErrInvalidURL
	}
	h, err := checkedHeaders(headers)
	if err != nil {
		return nil, err
	}
	return &Client{base: *u, headers: h, http: &http.Client{
		Timeout: requestTimeout,
		CheckRedirect: func(_ *http.Request, _ []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}}, nil
}

// HeadersFromEnv reads a JSON object of header names to string values from name.
// An empty name selects no additional headers; a missing named variable is an
// error so an intended authentication configuration cannot silently disappear.
func HeadersFromEnv(name string) (map[string]string, error) {
	if name == "" {
		return map[string]string{}, nil
	}
	value, ok := os.LookupEnv(name)
	if !ok || len(value) > 64<<10 {
		return nil, ErrInvalidHeaders
	}
	var raw map[string]json.RawMessage
	if json.Unmarshal([]byte(value), &raw) != nil || raw == nil {
		return nil, ErrInvalidHeaders
	}
	headers := make(map[string]string, len(raw))
	for key, encoded := range raw {
		var text string
		if len(encoded) == 0 || encoded[0] != '"' || json.Unmarshal(encoded, &text) != nil {
			return nil, ErrInvalidHeaders
		}
		headers[key] = text
	}
	if _, err := checkedHeaders(headers); err != nil {
		return nil, err
	}
	return headers, nil
}

// checkedHeaders copies safe header values without including them in errors.
func checkedHeaders(headers map[string]string) (http.Header, error) {
	h := make(http.Header, len(headers))
	size := 0
	for name, value := range headers {
		size += len(name) + len(value)
		if name == "" || size > 64<<10 {
			return nil, ErrInvalidHeaders
		}
		for _, c := range name {
			switch {
			case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9', strings.ContainsRune("!#$%&'*+-.^_`|~", c):
			default:
				return nil, ErrInvalidHeaders
			}
		}
		for _, c := range value {
			if c < 32 && c != '\t' || c == 127 {
				return nil, ErrInvalidHeaders
			}
		}
		name = http.CanonicalHeaderKey(name)
		if _, exists := h[name]; exists {
			return nil, ErrInvalidHeaders
		}
		switch name {
		case "Host", "Content-Length", "Transfer-Encoding", "Connection", "Upgrade", "Trailer", "Te":
			return nil, ErrInvalidHeaders
		}
		h.Set(name, value)
	}
	return h, nil
}

// Entries lists a filtered page, preserving opaque server cursors verbatim.
func (c *Client) Entries(ctx context.Context, q Query) (Page, error) {
	values, err := queryValues(q)
	if err != nil {
		return Page{}, err
	}
	var page Page
	err = c.get(ctx, "/api/entries", values, &page)
	return page, err
}

// Entry returns detail, including all retained stages, for one entry ID.
func (c *Client) Entry(ctx context.Context, id string) (Entry, error) {
	if !validID(id) {
		return Entry{}, ErrInvalidQuery
	}
	var entry Entry
	err := c.get(ctx, "/api/entries/"+id, nil, &entry)
	return entry, err
}

// Related follows activity or message correlation from an existing entry.
// Empty by selects activity; unknown modes are rejected before any request.
func (c *Client) Related(ctx context.Context, id, by string, q Query) (Page, error) {
	if !validID(id) || by != "" && by != "activity" && by != "message" {
		return Page{}, ErrInvalidQuery
	}
	values, err := queryValues(q)
	if err != nil {
		return Page{}, err
	}
	if by == "" {
		by = "activity"
	}
	values.Set("by", by)
	var page Page
	err = c.get(ctx, "/api/entries/"+id+"/related", values, &page)
	return page, err
}

// Diagnostics reads collector and event-listener counters.
func (c *Client) Diagnostics(ctx context.Context) (Diagnostics, error) {
	var diagnostics Diagnostics
	err := c.get(ctx, "/api/diagnostics", nil, &diagnostics)
	return diagnostics, err
}

// validID prevents route traversal while supporting normal public IDs and suffixes.
func validID(id string) bool {
	return id != "" && id != "." && id != ".." && len(id) <= 4096 && !strings.ContainsAny(id, "/\\?#%\r\n\t")
}

// queryValues applies bounded page limits and serializes supported wire filters.
func queryValues(q Query) (url.Values, error) {
	if q.Limit < 0 || len(q.Search) > 4096 || len(q.Cursor) > 4096 {
		return nil, ErrInvalidQuery
	}
	if q.Limit == 0 {
		q.Limit = 50
	}
	values := url.Values{"limit": {strconv.Itoa(min(q.Limit, 200))}}
	for key, value := range map[string]string{"category": q.Category, "source": q.Source, "status": q.Status, "search": q.Search, "cursor": q.Cursor} {
		if value != "" {
			values.Set(key, value)
		}
	}
	if q.Failures {
		values.Set("failures", "true")
	}
	return values, nil
}

// get contains all wire I/O and never propagates raw transport or body errors.
func (c *Client) get(ctx context.Context, suffix string, values url.Values, dst any) error {
	u := c.base
	u.Path += suffix
	u.RawQuery = values.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return ErrInvalidQuery
	}
	req.Header = c.headers.Clone()
	req.Header.Set("Accept", "application/json")
	resp, err := c.http.Do(req)
	if err != nil {
		return requestError(ctx, err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return &StatusError{StatusCode: resp.StatusCode}
	}
	if resp.ContentLength > maxResponseBytes {
		return ErrResponseTooLarge
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes+1))
	if err != nil {
		return requestError(ctx, err)
	}
	if len(body) > maxResponseBytes {
		return ErrResponseTooLarge
	}
	body = bytes.TrimSpace(body)
	if len(body) == 0 || body[0] != '{' || json.Unmarshal(body, dst) != nil {
		return ErrInvalidResponse
	}
	return nil
}

// requestError preserves cancellation classification without unsafe URL details.
func requestError(ctx context.Context, err error) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return context.DeadlineExceeded
	}
	return ErrUnavailable
}
