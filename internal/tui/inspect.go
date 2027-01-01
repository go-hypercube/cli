package tui

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	"charm.land/bubbles/v2/list"
	tea "charm.land/bubbletea/v2"
	"github.com/go-hypercube/cli/internal/tui/inspectclient"
)

// inspectState owns one bounded read-only dashboard snapshot.
type inspectState struct {
	// client is nil until an endpoint and authentication configuration validate.
	client *inspectclient.Client
	// query retains literal server-side filters and one opaque page cursor.
	query inspectclient.Query
	// page and diagnostics retain the most recent successful bounded results.
	page        inspectclient.Page
	diagnostics inspectclient.Diagnostics
	// detail and related contain the selected entry and correlated timeline.
	detail  *inspectclient.Entry
	related inspectclient.Page
	// detailID and by identify the requested correlation view.
	detailID, by string
	// paused and inflight enforce at most one live refresh request.
	paused, inflight bool
	// stale and err preserve last good data across unavailable-server responses.
	stale bool
	err   string
	// updated and attempted record successful and attempted refresh times.
	updated, attempted time.Time
	// requestCancel interrupts an obsolete connection or screen refresh.
	requestCancel context.CancelFunc
	// generation rejects results from a previous endpoint or filter connection.
	generation int
}

// configure validates an endpoint and environment headers without contacting it.
func (s *inspectState) configure(url, env string) {
	s.invalidate()
	s.paused = false
	s.client = nil
	s.err = ""
	s.stale = false
	s.page = inspectclient.Page{}
	s.detail = nil
	s.related = inspectclient.Page{}
	s.detailID = ""
	s.query.Cursor = ""
	if url == "" {
		return
	}
	headers, err := inspectclient.HeadersFromEnv(env)
	if err != nil {
		s.err = "Inspect authentication settings are unavailable or invalid; check the header environment variable"
		return
	}
	s.client, err = inspectclient.New(url, headers)
	if err != nil {
		s.err = "Inspect URL or headers are invalid; use a mounted HTTP(S) dashboard URL"
	}
}

// inspectMsg carries detached results from a single owned refresh.
type inspectMsg struct {
	// generation identifies the initiating connection.
	generation int
	// page, diagnostics, detail, and related contain a coherent refresh result.
	page        inspectclient.Page
	diagnostics inspectclient.Diagnostics
	detail      *inspectclient.Entry
	related     inspectclient.Page
	// err is a sanitized client error without credentials or response content.
	err error
}

// refreshInspect serializes requests and bounds the entire refresh to five seconds.
func (m *model) refreshInspect() tea.Cmd {
	s := &m.inspect
	if s.client == nil || s.inflight {
		return nil
	}
	s.inflight = true
	s.attempted = time.Now()
	client, query, id, by, generation := s.client, s.query, s.detailID, s.by, s.generation
	ctx, cancel := context.WithTimeout(m.ctx, 5*time.Second)
	s.requestCancel = cancel
	results := make(chan tea.Msg, 1)
	m.workers.Add(1)
	go func() {
		defer m.workers.Done()
		defer cancel()
		results <- readInspect(ctx, client, query, id, by, generation)
	}()
	return func() tea.Msg {
		select {
		case result := <-results:
			return result
		case <-m.ctx.Done():
			return nil
		}
	}
}

// readInspect performs one detached read-only snapshot within the caller budget.
func readInspect(ctx context.Context, client *inspectclient.Client, query inspectclient.Query, id, by string, generation int) inspectMsg {
	result := inspectMsg{generation: generation}
	result.page, result.err = client.Entries(ctx, query)
	if result.err != nil {
		return result
	}
	result.diagnostics, result.err = client.Diagnostics(ctx)
	if result.err != nil {
		return result
	}
	if id != "" {
		entry, err := client.Entry(ctx, id)
		if err != nil {
			result.err = err
			return result
		}
		result.detail = &entry
		result.related, result.err = client.Related(ctx, id, by, inspectclient.Query{Limit: 100})
	}
	return result
}

// updateInspectDetail renders server-redacted metadata without terminal controls.
func (m *model) updateInspectDetail() {
	e := m.inspect.detail
	if e == nil {
		return
	}
	var b strings.Builder
	fmt.Fprintf(&b, "%s\n%s / %s / %s\nID %s\n", safe(e.Title), safe(e.Category), safe(e.Status), safe(e.Phase), safe(e.ID))
	fmt.Fprintf(&b, "Activity %s\nMessage  %s\nDuration %s  incomplete=%t failed=%t truncated=%t\n", safe(e.ActivityID), safe(e.MessageID), e.Duration, e.Incomplete, e.Failed, e.Truncated)
	if e.Error != "" {
		fmt.Fprintf(&b, "Error: %s\n", safe(e.Error))
	}
	if len(e.Data) > 0 {
		b.WriteString("\nCaptured metadata (server redacted)\n")
		keys := make([]string, 0, len(e.Data))
		for k := range e.Data {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			fmt.Fprintf(&b, "%s: %s\n", safe(k), safe(e.Data[k]))
		}
	}
	b.WriteString("\nStage history\nTIME       PHASE                 STATUS\n")
	for _, stage := range e.Stages {
		fmt.Fprintf(&b, "%s   %-21s %s (%s)\n", stage.Time.Format("15:04:05"), safe(stage.Phase), safe(stage.Status), stage.Duration)
		if stage.Error != "" {
			fmt.Fprintf(&b, "           %s\n", safe(stage.Error))
		}
	}
	fmt.Fprintf(&b, "\nRelated %s timeline\n", m.inspect.by)
	for _, entry := range m.inspect.related.Entries {
		fmt.Fprintf(&b, "%s  %s / %s  %s\n", entry.Time.Format("15:04:05"), safe(entry.Category), safe(entry.Status), safe(entry.Title))
	}
	if m.inspect.related.Next != "" {
		b.WriteString("[timeline limited to 100 entries]\n")
	}
	m.viewport.SetContent(b.String())
}

// invalidate cancels obsolete work and prevents stale responses from changing state.
func (s *inspectState) invalidate() {
	if s.requestCancel != nil {
		s.requestCancel()
		s.requestCancel = nil
	}
	s.generation++
	s.inflight = false
}

// shouldRefreshInspect restricts live requests to an unobstructed list or detail view.
func (m *model) shouldRefreshInspect() bool {
	return m.section == "Inspect" && m.actionMenu == "" && m.inputMode == "" && !m.help && !m.palette && m.form == nil && !m.inspect.paused && !m.inspect.inflight
}

// inspectActionItems exposes secondary operations through a focused, described menu.
func (m *model) inspectActionItems() []list.Item {
	entries := []menuItem{
		{"Search", "/", "Search captured entries using literal text."},
		{"Category filter", "t", "Choose an observation category, or leave empty for all."},
		{"Source filter", "u", "Choose an observation source, or leave empty for all."},
		{"Status filter", "v", "Choose an observation status, or leave empty for all."},
		{"Failures only", "f", "Toggle the failures-only filter."},
		{"Pause or resume", "p", "Control periodic refresh without changing captured history."},
		{"Refresh now", "r", "Read the latest authorized diagnostic snapshot."},
		{"First page", "[", "Return to the first page of filtered observations."},
		{"Next page", "]", "Read the next page when a cursor is available."},
		{"Connection", "connection", "Set the dashboard URL and authentication environment variable."},
		{"Session headers", "headers", "Edit masked session authentication headers without saving credentials."},
	}
	if m.inspect.detailID != "" {
		entries = append(entries, menuItem{"Activity timeline", "activity", "Read related execution activity."}, menuItem{"Message timeline", "message", "Read correlated dispatch and delivery history."})
	}
	items := make([]list.Item, len(entries))
	for i, entry := range entries {
		items[i] = entry
	}
	return items
}

// updateInspectActions returns to Inspect before applying a deliberately selected action.
func (m *model) updateInspectActions(msg tea.Msg) tea.Cmd {
	if key, ok := msg.(tea.KeyPressMsg); ok {
		if key.String() == "esc" {
			m.actionMenu = ""
			m.selection = m.actionOrigin
			return nil
		}
		if key.String() == "enter" {
			l := m.menuList()
			item, ok := l.SelectedItem().(menuItem)
			if !ok {
				return nil
			}
			m.actionMenu = ""
			m.selection = m.actionOrigin
			switch item.target {
			case "connection":
				return m.beginInput("inspect-url", m.options.InspectURL)
			case "headers":
				return m.beginInput("inspect-session", "")
			case "activity", "message":
				m.inspect.invalidate()
				m.inspect.by = item.target
				return m.refreshInspect()
			default:
				return m.key(tea.KeyPressMsg{Code: rune(item.target[0]), Text: item.target})
			}
		}
	}
	return m.updateMenu(msg)
}
