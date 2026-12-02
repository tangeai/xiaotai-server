// Package ota owns the device firmware selection and reporting rules.
package ota

import (
	"cmp"
	"context"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"net/url"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"
	"golang.org/x/mod/semver"
)

var (
	ErrInvalid = errors.New("固件升级参数不正确")
	ErrUnbound = errors.New("设备已解绑，请重新绑定")
	ErrOffline = errors.New("设备离线")
	ErrTimeout = errors.New("设备确认超时")
)

type Hardware struct {
	FirmwareFamily string `json:"firmware_family" db:"firmware_family"`
	BoardModel     string `json:"board_model" db:"board_model"`
	ChipModel      string `json:"chip_model" db:"chip_model"`
	HWRev          string `json:"hw_rev" db:"hw_rev"`
}

type CheckInput struct {
	Hardware
	FirmwareVersion string  `json:"firmware_version"`
	BuildNumber     *uint32 `json:"build_number,omitempty"`
}

type Release struct {
	BuildNumber uint32 `json:"build_number" db:"build_number"`
	Hardware
	ID              string   `json:"id" db:"id"`
	BoardID         *string  `json:"board_id" db:"board_id"`
	FirmwareVersion string   `json:"firmware_version" db:"version"`
	MinFromVersion  string   `json:"min_from_version" db:"min_from_version"`
	DownloadURL     string   `json:"download_url" db:"download_url"`
	Size            int64    `json:"file_size" db:"file_size"`
	SHA256          string   `json:"sha256" db:"sha256"`
	Signature       string   `json:"signature" db:"signature"`
	Force           bool     `json:"force_upgrade" db:"force_upgrade"`
	Changelog       string   `json:"changelog" db:"changelog"`
	PublishStatus   string   `json:"publish_status" db:"publish_status"`
	Allowlist       []string `json:"allowlist_device_ids" db:"-"`
	Revision        int64    `json:"revision" db:"revision"`
}

type Update struct {
	FirmwareVersion string `json:"firmware_version"`
	BuildNumber     uint32 `json:"build_number"`
	ReleaseID       string `json:"release_id"`
	URL             string `json:"url"`
	Size            int64  `json:"size"`
	SHA256          string `json:"sha256"`
	Signature       string `json:"signature"`
	Force           bool   `json:"force"`
	Changelog       string `json:"changelog"`
}

type CheckResult struct {
	HasUpdate bool `json:"has_update"`
	*Update
}

type StatusReport struct {
	BuildNumber       *uint32 `json:"build_number,omitempty" db:"current_build_number"`
	TargetBuildNumber *uint32 `json:"target_build_number,omitempty" db:"target_build_number"`
	Hardware
	ReleaseID      string `json:"release_id" db:"release_id"`
	CurrentVersion string `json:"current_version" db:"current_version"`
	TargetVersion  string `json:"target_version" db:"target_version"`
	Status         string `json:"status" db:"status"`
	Progress       int    `json:"progress" db:"progress"`
	ErrorCode      string `json:"error_code" db:"error_code"`
	ErrorMessage   string `json:"error_message" db:"error_message"`
}

type DeviceState struct {
	StatusReport
	DeviceID   string     `json:"device_id" db:"device_id"`
	LastCheck  *time.Time `json:"last_check_at" db:"last_check_at"`
	LastReport *time.Time `json:"last_report_at" db:"last_report_at"`
}

type Store interface {
	CheckCandidates(context.Context, string, CheckInput) ([]Release, error)
	RecordStatus(context.Context, string, StatusReport) error
	RequireBound(context.Context, string) error
}

type Waker interface {
	WakeOTA(context.Context, string) error
}

type Service struct {
	store Store
	waker Waker
}

func New(store Store, waker Waker) *Service {
	if store == nil || waker == nil {
		panic("missing OTA dependency")
	}
	return &Service{store, waker}
}

func fits(s string, max int) bool {
	return utf8.ValidString(s) && utf8.RuneCountInString(s) <= max && strings.IndexFunc(s, unicode.IsControl) < 0
}

// NormalizeFirmwareFamily returns the case-sensitive identity shared by OTA and device reports.
func NormalizeFirmwareFamily(raw string) (string, bool) {
	family := strings.TrimSpace(raw)
	return family, fits(family, 128)
}

func (h *Hardware) normalize() bool {
	h.BoardModel = strings.ToLower(strings.TrimSpace(h.BoardModel))
	h.ChipModel = strings.ToLower(strings.TrimSpace(h.ChipModel))
	family, validFamily := NormalizeFirmwareFamily(h.FirmwareFamily)
	h.FirmwareFamily = family
	h.HWRev = strings.ToLower(strings.TrimSpace(h.HWRev))
	return h.BoardModel != "" && h.ChipModel != "" && fits(h.BoardModel, 120) && fits(h.ChipModel, 80) && fits(h.HWRev, 32) && validFamily
}

// x/mod accepts abbreviated versions for Go modules. Firmware versions always
// include all three numeric components followed by optional SemVer suffixes.
func version(s string) string {
	if len(s) > 64 {
		return ""
	}
	core := s
	if suffix := strings.IndexAny(s, "-+"); suffix >= 0 {
		core = s[:suffix]
	}
	v := "v" + s
	if strings.Count(core, ".") != 2 || !semver.IsValid(v) {
		return ""
	}
	return v
}

// MaxDownloadURLBytes leaves room for a NUL terminator in a 256-byte device buffer.
const MaxDownloadURLBytes = 255

func ValidDownloadURL(s string) bool {
	u, e := url.ParseRequestURI(s)
	return e == nil && len(s) <= 2048 && (u.Scheme == "http" || u.Scheme == "https") && u.Hostname() != "" && u.User == nil && strings.IndexFunc(s, unicode.IsSpace) < 0 && strings.IndexFunc(s, unicode.IsControl) < 0
}

func ValidDeviceID(id string) bool {
	return id != "" && len(id) <= 64 && fits(id, 64) && !strings.HasPrefix(id, "tmp_") && !strings.ContainsAny(id, "/+#") && strings.IndexFunc(id, unicode.IsSpace) < 0
}

func (r *Release) Validate() error {
	digest, err := hex.DecodeString(r.SHA256)
	if r.BuildNumber == 0 || !r.normalize() || version(r.FirmwareVersion) == "" || (r.MinFromVersion != "" && version(r.MinFromVersion) == "") || len(r.DownloadURL) > MaxDownloadURLBytes || !ValidDownloadURL(r.DownloadURL) || r.Size <= 0 || err != nil || len(digest) != 32 || len(r.Changelog) > 65535 {
		return ErrInvalid
	}
	r.SHA256 = strings.ToLower(r.SHA256)
	if r.BoardID != nil {
		if _, err := uuid.Parse(*r.BoardID); len(*r.BoardID) != 36 || err != nil {
			return ErrInvalid
		}
	}
	if r.Signature != "" {
		sig, err := hex.DecodeString(r.Signature)
		if err != nil || len(sig) != 64 {
			sig, err = base64.StdEncoding.DecodeString(r.Signature)
			if err != nil || len(sig) != 64 {
				return ErrInvalid
			}
		}
	}
	for _, id := range r.Allowlist {
		if !ValidDeviceID(id) {
			return ErrInvalid
		}
	}
	if r.Allowlist == nil {
		r.Allowlist = []string{}
	}
	return nil
}

func selectRelease(id string, q CheckInput, rs []Release) *Release {
	current := version(q.FirmwareVersion)
	var best *Release

	bestRank := -1
	for i := range rs {
		r := &rs[i]
		v := version(r.FirmwareVersion)
		if r.BuildNumber == 0 || r.FirmwareFamily != q.FirmwareFamily || r.BoardModel != q.BoardModel || r.ChipModel != q.ChipModel || (r.HWRev != "" && r.HWRev != q.HWRev) || v == "" {
			continue
		}
		distance := semver.Compare(v, current)
		if distance < 0 || (distance == 0 && (q.BuildNumber == nil || r.BuildNumber <= *q.BuildNumber)) {
			continue
		}
		if r.MinFromVersion != "" {
			min := version(r.MinFromVersion)
			if min == "" || semver.Compare(current, min) < 0 {
				continue
			}
		}
		rank := 0
		if r.HWRev != "" {
			rank = 2
		}
		switch r.PublishStatus {
		case "published":
		case "canary":
			if !slices.Contains(r.Allowlist, id) {
				continue
			}
			rank++
		default:
			continue
		}
		if best == nil || rank > bestRank || (rank == bestRank && newerCandidate(r, best)) {
			best, bestRank = r, rank
		}
	}
	return best
}

func newerCandidate(candidate, best *Release) bool {
	order := semver.Compare(version(candidate.FirmwareVersion), version(best.FirmwareVersion))
	if order == 0 {
		order = cmp.Compare(candidate.BuildNumber, best.BuildNumber)
	}
	return order > 0 || (order == 0 && candidate.ID < best.ID)
}

func (s *Service) Check(ctx context.Context, id string, q CheckInput) (CheckResult, error) {
	if !q.normalize() || version(q.FirmwareVersion) == "" {
		return CheckResult{}, ErrInvalid
	}
	rs, err := s.store.CheckCandidates(ctx, id, q)
	if err != nil {
		return CheckResult{}, err
	}
	r := selectRelease(id, q, rs)
	if r == nil {
		return CheckResult{}, nil
	}
	return CheckResult{HasUpdate: true, Update: &Update{ReleaseID: r.ID, FirmwareVersion: r.FirmwareVersion, BuildNumber: r.BuildNumber, URL: r.DownloadURL, Size: r.Size, SHA256: r.SHA256, Signature: r.Signature, Force: r.Force, Changelog: r.Changelog}}, nil
}

func (s *Service) Report(ctx context.Context, id string, r StatusReport) error {
	if !r.normalize() || version(r.CurrentVersion) == "" || !slices.Contains([]string{"idle", "downloading", "verifying", "rebooting", "succeeded", "failed", "rolled_back"}, r.Status) || r.Progress < 0 || r.Progress > 100 || !fits(r.ErrorCode, 64) || !fits(r.ErrorMessage, 255) {
		return ErrInvalid
	}
	if r.ReleaseID != "" || r.Status != "idle" {
		if _, err := uuid.Parse(r.ReleaseID); len(r.ReleaseID) != 36 || err != nil {
			return ErrInvalid
		}
	}
	if (r.TargetVersion != "" || r.Status != "idle") && version(r.TargetVersion) == "" {
		return ErrInvalid
	}
	if r.Status == "succeeded" {
		r.Progress = 100
	}
	return s.store.RecordStatus(ctx, id, r)
}

func (s *Service) Notify(ctx context.Context, id string) error {
	if !ValidDeviceID(id) {
		return ErrInvalid
	}
	if err := s.store.RequireBound(ctx, id); err != nil {
		return err
	}
	return s.waker.WakeOTA(ctx, id)
}

// Advances reports whether this report can replace the current attempt's state.
// A failed attempt can restart at downloading. The protocol has no device clock.
func (r StatusReport) Advances(previous StatusReport) bool {
	if previous.ReleaseID == "" {
		return true
	}
	if r.ReleaseID != previous.ReleaseID {
		if r.ReleaseID == "" {
			return false
		}
		if (previous.Status == "failed" || previous.Status == "rolled_back") && r.Status == "downloading" {
			return true
		}
		next, old := version(r.TargetVersion), version(previous.TargetVersion)
		if semver.Compare(next, old) == 0 && previous.TargetBuildNumber != nil && r.TargetBuildNumber != nil && *r.TargetBuildNumber < *previous.TargetBuildNumber {
			return false
		}
		return next != "" && (old == "" || semver.Compare(next, old) >= 0)
	}
	if r.Status == previous.Status {
		return r.Progress >= previous.Progress
	}
	switch previous.Status {
	case "succeeded":
		return r.Status == "rolled_back"
	case "failed", "rolled_back":
		return r.Status == "downloading"
	}
	switch r.Status {
	case "idle":
		return false
	case "downloading":
		return previous.Status == "idle"
	case "verifying":
		return previous.Status != "rebooting"
	}
	return true
}
