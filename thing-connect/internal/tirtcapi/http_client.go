package tirtcapi

import (
	"net/http"
	"time"
)

var defaultHTTPClient = &http.Client{Timeout: 10 * time.Second}

// DefaultHTTPClient returns the shared client used when no caller-specific
// HTTP client is supplied. Callers should treat it as read-only.
func DefaultHTTPClient() *http.Client {
	return defaultHTTPClient
}
