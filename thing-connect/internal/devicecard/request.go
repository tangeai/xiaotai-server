// Package devicecard defines the common device identity on dashboard reads.
package devicecard

import (
	"encoding/json"
	"io"
	"net/http"
	"strconv"
	"strings"
	"unicode/utf8"
)

const Limit = 50

type Device struct {
	ID    string `json:"device_id"`
	Share string `json:"share_id,omitempty"`
}

func (d Device) Matches(share int64) bool {
	if share == 0 {
		return d.Share == ""
	}
	return d.Share == strconv.FormatInt(share, 10)
}

func Decode(w http.ResponseWriter, r *http.Request) ([]Device, bool) {
	var body struct {
		Devices []Device `json:"devices"`
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 32768))
	dec.DisallowUnknownFields()
	if dec.Decode(&body) != nil || dec.Decode(new(any)) != io.EOF || len(body.Devices) == 0 || len(body.Devices) > Limit {
		return nil, false
	}
	seen := map[string]bool{}
	for _, d := range body.Devices {
		if d.ID == "" || strings.TrimSpace(d.ID) != d.ID || utf8.RuneCountInString(d.ID) > 64 || seen[d.ID] {
			return nil, false
		}
		seen[d.ID] = true
		if d.Share != "" {
			n, err := strconv.ParseInt(d.Share, 10, 64)
			if err != nil || n <= 0 || !d.Matches(n) {
				return nil, false
			}
		}
	}
	return body.Devices, true
}

func IDs(devices []Device) []string {
	ids := make([]string, len(devices))
	for i, d := range devices {
		ids[i] = d.ID
	}
	return ids
}
