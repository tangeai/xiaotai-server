// Package smslog describes sanitized SMS submission outcomes.
package smslog

import "time"

type Status string

const (
	Unconfirmed Status = "unconfirmed"
	NotSent     Status = "not_sent"
	Rejected    Status = "rejected"
	Accepted    Status = "accepted"
)

type Outcome struct {
	Status   Status
	Reason   string
	Provider ProviderResult
}

// ProviderResult contains only diagnostics approved for structured logging.
// Correlation fields contain fingerprints, never the provider's original IDs.
type ProviderResult struct {
	Category             string
	Code                 string
	HTTPStatus           int
	RequestIDFingerprint string
	BizIDFingerprint     string
}

type Backlog struct {
	Count       int64
	Oldest      time.Duration
	SampledUnix int64
}
