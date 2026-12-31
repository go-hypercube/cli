// Package inspectclient reads an authenticated Inspect dashboard without importing
// the framework. Its detached DTOs follow the framework's JSON wire format.
package inspectclient

import "time"

// Observation contains the latest redacted metadata for one invocation.
type Observation struct {
	// ID identifies the invocation.
	ID string
	// Category identifies the watcher.
	Category string
	// Source identifies the publishing namespace.
	Source string
	// Title briefly describes the invocation.
	Title string
	// Status identifies the latest outcome.
	Status string
	// Phase identifies the watcher-specific stage.
	Phase string
	// Time records the latest observation time.
	Time time.Time
	// Duration measures elapsed invocation time in nanoseconds.
	Duration time.Duration
	// ActivityID identifies the execution scope.
	ActivityID string
	// ParentID identifies the enclosing scope.
	ParentID string
	// RootID identifies the outermost scope.
	RootID string
	// MessageID joins dispatch and delivery observations.
	MessageID string
	// Error contains the server-redacted failure description.
	Error string
	// Data contains explicitly captured, server-redacted metadata.
	Data map[string]string
	// Truncated indicates clipped preview content or history.
	Truncated bool
	// Instant indicates an atomic event without separate start and outcome.
	Instant bool
}

// Stage captures one retained lifecycle observation.
type Stage struct {
	// Phase identifies the watcher-specific stage.
	Phase string
	// Time records when the stage occurred.
	Time time.Time
	// Status identifies the stage outcome.
	Status string
	// Duration measures elapsed invocation time in nanoseconds.
	Duration time.Duration
	// Error describes this stage's server-redacted failure.
	Error string
}

// Entry is the current merged view and retained history of one invocation.
type Entry struct {
	// Observation contains the latest merged metadata.
	Observation
	// Stages is chronological retained history.
	Stages []Stage
	// Started indicates that the start was captured.
	Started bool
	// Finished indicates that a terminal outcome was captured.
	Finished bool
	// Incomplete indicates missing start or terminal observations.
	Incomplete bool
	// Failed indicates any failed stage, even after successful settlement.
	Failed bool
}

// Query selects a newest-first keyset page using literal server-side filters.
type Query struct {
	// Category restricts results to one watcher.
	Category string
	// Source restricts results to one publishing scope.
	Source string
	// Status restricts results to the latest status.
	Status string
	// Search matches title, error, and captured metadata literally.
	Search string
	// Failures selects entries with any failed stage.
	Failures bool
	// Cursor resumes a page using the server's opaque continuation token.
	Cursor string
	// Limit defaults to 50 and is capped at 200; negative values are invalid.
	Limit int
}

// Page contains detached entries and a continuation cursor.
type Page struct {
	// Entries is ordered newest first by creation time and public ID.
	Entries []Entry
	// Next is empty when no further entries match.
	Next string
}

// Retention contains storage accounting without captured payloads.
type Retention struct {
	// Entries counts physically retained records.
	Entries int64
	// Bytes counts encoded retained payload bytes.
	Bytes int64
	// HistoryTruncated counts records whose history or payload was clipped.
	HistoryTruncated int64
	// Evicted counts expiration and capacity removals.
	Evicted uint64
}

// Statistics contains aggregate event-listener counters.
type Statistics struct {
	// Accepted counts notifications admitted to the buffer.
	Accepted uint64
	// Delivered counts completed callback invocations.
	Delivered uint64
	// Dropped counts overflow and discarded notifications.
	Dropped uint64
	// Errors counts callbacks returning errors.
	Errors uint64
	// Panics counts recovered callback panics.
	Panics uint64
	// Timeouts counts callbacks exceeding their budget.
	Timeouts uint64
}

// ListenerSnapshot describes a currently owned event listener.
type ListenerSnapshot struct {
	// Owner identifies the subscribing namespace.
	Owner string
	// Name identifies the listener within its owner.
	Name string
	// Closing indicates ingress stopped while the worker drains.
	Closing bool
	// Statistics contains the listener's counters.
	Statistics Statistics
}

// BusDiagnostics contains event-bus totals and currently owned listeners.
type BusDiagnostics struct {
	// Total includes counters for already closed listeners.
	Total Statistics
	// Listeners contains detached current listener snapshots.
	Listeners []ListenerSnapshot
}

// Diagnostics reports collector loss and failures without original payloads.
type Diagnostics struct {
	// Accepted counts observations admitted to the inspector.
	Accepted uint64
	// Processed counts observations processed or discarded by its worker.
	Processed uint64
	// QueueDrops counts admission-limit rejections.
	QueueDrops uint64
	// RedactionFailures counts redactor errors, panics, and exceeded budgets.
	RedactionFailures uint64
	// StorageFailures counts storage errors, panics, and exceeded budgets.
	StorageFailures uint64
	// Truncated counts observations with incomplete previews or clipped data.
	Truncated uint64
	// Retention reports storage accounting.
	Retention Retention
	// Bus contains listener totals and current snapshots.
	Bus BusDiagnostics
}
