// Package deviceprofile owns validation, persistence boundaries, and public
// projection for device capability snapshots.
package deviceprofile

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"math"
	"regexp"
	"slices"
	"strings"
	"sync/atomic"
	"unicode"

	"thing-connect/internal/ota"
	"thing-connect/internal/playercontrols"
)

var (
	ErrInvalid              = errors.New("设备能力参数不合法")
	ErrUnbound              = errors.New("设备未绑定")
	ErrVoIPVideoUnsupported = errors.New("设备未上报可用的上行或下行视频编码，请改用语音通话")
)

type Store interface {
	Replace(context.Context, string, ReportInput) (bool, error)
	Get(context.Context, string) (*Snapshot, error)
}

// Hardware identifies the chip and development board reported by a device.
// Values are opaque and are not interpreted by the server.
type Hardware struct {
	ChipModel  *string `json:"chip_model,omitempty"`
	BoardModel *string `json:"board_model,omitempty"`
	HWRev      *string `json:"hw_rev,omitempty"`
}

// ReportInput is one device information snapshot. Profiles remain required;
// optional metadata only replaces fields present in the request.
type ReportInput struct {
	FirmwareFamily  *string                    `json:"firmware_family,omitempty"`
	BuildNumber     *uint32                    `json:"build_number,omitempty"`
	Profiles        map[string]json.RawMessage `json:"profiles"`
	Hardware        *Hardware                  `json:"hardware,omitempty"`
	FirmwareVersion *string                    `json:"firmware_version,omitempty"`
}

type Metadata struct {
	FirmwareFamily  *string
	BuildNumber     *uint32
	Hardware        *Hardware
	FirmwareVersion *string
}

type Snapshot struct {
	DeviceID string
	Profile  json.RawMessage
}

type Service struct{ store Store }

func NewService(store Store) *Service { return &Service{store: store} }

func (s *Service) Report(ctx context.Context, deviceID string, profiles map[string]json.RawMessage) error {
	return s.ReportDevice(ctx, deviceID, ReportInput{Profiles: profiles})
}

var firmwareVersionPattern = regexp.MustCompile(`^(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$`)

func (s *Service) ReportDevice(ctx context.Context, deviceID string, report ReportInput) error {
	if err := Validate(report.Profiles); err != nil {
		return err
	}
	report.Profiles = maps.Clone(report.Profiles)
	for scene, raw := range report.Profiles {
		clean, err := withoutNoVideo(raw)
		if err != nil {
			return err
		}
		report.Profiles[scene] = clean
	}
	if report.FirmwareVersion != nil && !firmwareVersionPattern.MatchString(*report.FirmwareVersion) {
		report.FirmwareVersion = nil
	}
	if report.FirmwareFamily != nil {
		family, ok := ota.NormalizeFirmwareFamily(*report.FirmwareFamily)
		if !ok {
			return fmt.Errorf("%w：固件来源最多 128 个字符且不能包含控制字符", ErrInvalid)
		}
		report.FirmwareFamily = &family
	}
	return s.replace(ctx, deviceID, report)
}

// ReportLegacyVoIP stores a VoIP scene already normalized by the deprecated
// endpoint. That endpoint keeps its historical validation boundary.
func (s *Service) ReportLegacyVoIP(ctx context.Context, deviceID string, voip json.RawMessage) error {
	clean, err := withoutNoVideo(voip)
	if err != nil {
		return err
	}
	return s.replace(ctx, deviceID, ReportInput{Profiles: map[string]json.RawMessage{"voip": clean}})
}

func withoutNoVideo(raw json.RawMessage) (json.RawMessage, error) {
	var fields map[string]json.RawMessage
	if json.Unmarshal(raw, &fields) != nil || fields == nil {
		return nil, ErrInvalid
	}
	if _, ok := fields["no_video"]; !ok {
		return raw, nil
	}
	delete(fields, "no_video")
	return json.Marshal(fields)
}

func (s *Service) replace(ctx context.Context, deviceID string, report ReportInput) error {
	bound, err := s.store.Replace(ctx, deviceID, report)
	if err != nil {
		return fmt.Errorf("保存设备信息: %w", err)
	}
	if !bound {
		return ErrUnbound
	}
	return nil
}

func (s *Service) VoIP(ctx context.Context, deviceID string) (json.RawMessage, error) {
	snapshot, err := s.store.Get(ctx, deviceID)
	if err != nil || snapshot == nil {
		return nil, err
	}
	return Scene(snapshot.Profile, "voip"), nil
}

// PublicSnapshot returns the validated public capability projection for a
// device. An absent profile is represented by an empty map.
func (s *Service) PublicSnapshot(ctx context.Context, deviceID string) (map[string]map[string]json.RawMessage, error) {
	snapshot, err := s.store.Get(ctx, deviceID)
	if err != nil || snapshot == nil || len(snapshot.Profile) == 0 {
		return nil, err
	}
	raw := string(snapshot.Profile)
	return Public(&raw), nil
}

// OptionalPublicSnapshot returns public profile metadata when available.
// Profile enrichment must not block use cases whose primary operation does
// not depend on presentation metadata.
func (s *Service) OptionalPublicSnapshot(ctx context.Context, deviceID string) map[string]map[string]json.RawMessage {
	profiles, err := s.PublicSnapshot(ctx, deviceID)
	if err != nil {
		slog.WarnContext(ctx, "device profile unavailable", "device_id", deviceID)
		return nil
	}
	return profiles
}

var aspectRatioPattern = regexp.MustCompile(`^[1-9][0-9]{0,3}:[1-9][0-9]{0,3}$`)

func Validate(profiles map[string]json.RawMessage) error {
	if len(profiles) == 0 || len(profiles) > 3 {
		return ErrInvalid
	}
	for scene, raw := range profiles {
		if scene != "stream" && scene != "call" && scene != "voip" {
			return fmt.Errorf("%w：场景必须为 stream、call 或 voip", ErrInvalid)
		}
		var fields map[string]json.RawMessage
		if json.Unmarshal(raw, &fields) != nil || fields == nil {
			return ErrInvalid
		}
		for key, value := range fields {
			if key == "no_video" {
				continue
			}
			if !validField(scene, key, value) {
				return fmt.Errorf("%w：请检查 %s 场景内的字段名称、类型和取值", ErrInvalid, scene)
			}
		}
	}
	return nil
}

func validField(scene, key string, raw json.RawMessage) bool {
	if strings.TrimSpace(string(raw)) == "null" {
		return false
	}
	switch key {
	case "controls":
		return scene == "stream" && playercontrols.ValidatePatch(raw) == nil
	case "connection_proof_v1":
		var flag bool
		return scene == "call" && json.Unmarshal(raw, &flag) == nil
	case "watch_lease_v1":
		var flag bool
		return scene == "stream" && json.Unmarshal(raw, &flag) == nil
	case "up_video_streamid", "up_audio_streamid", "down_video_streamid", "down_audio_streamid":
		var n int
		return scene == "stream" && json.Unmarshal(raw, &n) == nil && n >= 0 && n <= 15
	case "up_audio_mt", "down_audio_mt", "up_video_mt", "down_video_mt":
		var codecs []string
		var single string
		if json.Unmarshal(raw, &single) == nil {
			if scene != "voip" {
				codecs = strings.FieldsFunc(single, func(r rune) bool { return strings.ContainsRune(",/;| \t\r\n", r) })
			} else {
				codecs = []string{single}
			}
		} else if scene == "voip" || json.Unmarshal(raw, &codecs) != nil {
			return false
		}
		if len(codecs) > 8 {
			return false
		}
		for _, codec := range codecs {
			allowed := "alaw g711a pcm opus amr amr_nb amr_wb aac"
			if strings.Contains(key, "video") {
				allowed = "h264 h265 mjpeg none"
			}
			if !strings.Contains(" "+allowed+" ", " "+codec+" ") || codec == "" || strings.ContainsAny(codec, " \t\r\n") {
				return false
			}
		}
		return true
	case "audio_rate", "audio_channels", "camera_rotation", "down_video_rotation", "screen_width", "screen_height", "calling_timeout_sec":
		var n int
		if json.Unmarshal(raw, &n) != nil {
			return false
		}
		switch key {
		case "audio_rate":
			return n == 8000 || n == 16000 || n == 24000 || n == 32000 || n == 44100 || n == 48000
		case "audio_channels":
			return n == 1 || n == 2
		case "camera_rotation":
			return n == 0 || n == 90 || n == 180 || n == 270
		case "down_video_rotation":
			return scene == "voip" && (n == 0 || n == 1 || n == 2)
		case "screen_width", "screen_height":
			return scene == "voip" && n > 0 && n <= 16384
		default:
			return scene == "voip" && n > 0 && n <= 300
		}
	case "hor_mirror", "vert_mirror":
		var b bool
		return json.Unmarshal(raw, &b) == nil
	case "aspect_ratio", "object_fit", "video_res_mode":
		if key == "aspect_ratio" {
			var number float64
			if json.Unmarshal(raw, &number) == nil {
				return number > 0 && !math.IsInf(number, 0) && !math.IsNaN(number)
			}
		}
		var value string
		if json.Unmarshal(raw, &value) != nil {
			return false
		}
		switch key {
		case "aspect_ratio":
			return aspectRatioPattern.MatchString(value)
		case "object_fit":
			if scene == "voip" {
				return value == "fill" || value == "contain"
			}
			return value == "fill" || value == "contain" || value == "cover"
		default:
			return scene == "voip" && (value == "auto" || value == "fit_screen" || value == "fill_screen")
		}
	default:
		return false
	}
}

func Scene(profile json.RawMessage, name string) json.RawMessage {
	var scenes map[string]json.RawMessage
	if json.Unmarshal(profile, &scenes) != nil {
		return nil
	}
	raw := scenes[name]
	if len(raw) == 0 || string(raw) == "null" {
		return nil
	}
	if clean, err := withoutNoVideo(raw); err == nil {
		return clean
	}
	return raw
}

// Count projection attempts, never device identifiers or report contents.
// Log at powers of two to bound noise from repeatedly read legacy rows.
var omittedScenes atomic.Uint64

func recordOmittedScene() {
	n := omittedScenes.Add(1)
	if n&(n-1) == 0 {
		slog.Warn("设备公开能力场景无有效字段", "omitted_total", n)
	}
}

func Public(profile *string) map[string]map[string]json.RawMessage {
	result := map[string]map[string]json.RawMessage{}
	if profile == nil {
		return result
	}
	var scenes map[string]json.RawMessage
	if json.Unmarshal([]byte(*profile), &scenes) != nil {
		return result
	}
	for _, name := range []string{"stream", "call", "voip"} {
		raw, ok := scenes[name]
		if !ok {
			continue
		}
		// MySQL JSON adds whitespace on read. Remove it before enforcing the
		// controls size limit so a valid report still projects after storage.
		if name == "stream" {
			var compact bytes.Buffer
			if json.Compact(&compact, raw) != nil {
				recordOmittedScene()
				continue
			}
			raw = compact.Bytes()
		}
		var fields map[string]json.RawMessage
		if json.Unmarshal(raw, &fields) != nil || fields == nil {
			recordOmittedScene()
			continue
		}
		nonempty := len(fields) > 0
		if name == "voip" {
			fields = publicLegacyVoIP(fields)
		} else {
			for key, value := range fields {
				if !validField(name, key, value) {
					delete(fields, key)
				}
			}
		}
		if nonempty && len(fields) == 0 {
			recordOmittedScene()
			continue
		}
		result[name] = fields
	}
	if voip, ok := result["voip"]; ok {
		camera, screen, roomType := DerivedVoIP(voip)
		voip["has_camera"] = json.RawMessage(fmt.Sprintf("%t", camera))
		voip["has_screen"] = json.RawMessage(fmt.Sprintf("%t", screen))
		encoded, _ := json.Marshal(roomType)
		voip["voip_room_type"] = encoded
	}
	return result
}

// PublicMetadata projects optional device-level metadata from a stored report.
func PublicMetadata(profile *string) Metadata {
	if profile == nil {
		return Metadata{}
	}
	var stored struct {
		FirmwareFamily  *string   `json:"firmware_family"`
		BuildNumber     *uint32   `json:"build_number"`
		Hardware        *Hardware `json:"hardware"`
		FirmwareVersion *string   `json:"firmware_version"`
	}
	if json.Unmarshal([]byte(*profile), &stored) != nil {
		return Metadata{}
	}
	return Metadata{FirmwareFamily: stored.FirmwareFamily, BuildNumber: stored.BuildNumber, Hardware: stored.Hardware, FirmwareVersion: stored.FirmwareVersion}
}

func publicLegacyVoIP(input map[string]json.RawMessage) map[string]json.RawMessage {
	result := make(map[string]json.RawMessage)
	for key, value := range input {
		if validField("voip", key, value) {
			result[key] = value
		}
	}
	if legacy, ok := input["video_mt"]; ok {
		if validField("voip", "up_video_mt", legacy) {
			if _, exists := result["up_video_mt"]; !exists {
				result["up_video_mt"] = legacy
			}
			if _, exists := result["down_video_mt"]; !exists {
				result["down_video_mt"] = legacy
			}
		}
	}
	return result
}

func DerivedVoIP(fields map[string]json.RawMessage) (bool, bool, string) {
	codec := func(key string) string {
		var value string
		_ = json.Unmarshal(fields[key], &value)
		value = strings.ToLower(strings.TrimSpace(value))
		if value == "none" {
			return ""
		}
		return value
	}
	camera := codec("up_video_mt") != ""
	screen := codec("down_video_mt") != ""
	if camera || screen {
		return camera, screen, "video"
	}
	return false, false, "voice"
}

// RequireVoIPVideo checks the published codec rules for an explicit video call.
// A single supported direction is enough, including legacy unified codecs.
func RequireVoIPVideo(profile json.RawMessage) error {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(profile, &fields); err == nil {
		camera, screen, _ := DerivedVoIP(publicLegacyVoIP(fields))
		if camera || screen {
			return nil
		}
	}
	return ErrVoIPVideoUnsupported
}

// CallVideoProfile always encodes both directions as arrays, including audio-only devices.
type CallVideoProfile struct {
	UpVideoMT   []string `json:"up_video_mt"`
	DownVideoMT []string `json:"down_video_mt"`
}

type CallProfiles struct {
	Call CallVideoProfile `json:"call"`
}

// ProjectCallVideo accepts a full snapshot or its $.call object. A connection
// proof flag alone says nothing about the device's media capabilities.
func ProjectCallVideo(raw json.RawMessage) (*CallVideoProfile, bool) {
	var fields map[string]json.RawMessage
	if json.Unmarshal(raw, &fields) != nil {
		return nil, false
	}
	if scene, ok := fields["call"]; ok {
		fields = nil
		if json.Unmarshal(scene, &fields) != nil {
			return nil, false
		}
	} else {
		for _, key := range []string{"stream", "voip", "hardware", "firmware_family", "build_number", "firmware_version"} {
			if _, ok := fields[key]; ok {
				return nil, false
			}
		}
	}
	for _, key := range []string{"up_video_mt", "down_video_mt", "up_audio_mt", "down_audio_mt", "audio_rate", "audio_channels"} {
		if v, ok := fields[key]; ok && !bytes.Equal(v, []byte("null")) {
			return &CallVideoProfile{UpVideoMT: callVideoCodecs(fields["up_video_mt"]), DownVideoMT: callVideoCodecs(fields["down_video_mt"])}, true
		}
	}
	return nil, false
}

func callVideoCodecs(raw json.RawMessage) []string {
	out := make([]string, 0)
	var codecs []string
	var single string
	if json.Unmarshal(raw, &single) == nil {
		codecs = strings.FieldsFunc(single, func(r rune) bool { return unicode.IsSpace(r) || strings.ContainsRune(",/;|", r) })
	} else if json.Unmarshal(raw, &codecs) != nil {
		return out
	}
	for _, codec := range codecs {
		codec = strings.ToLower(strings.TrimSpace(codec))
		switch codec {
		case "h264", "h265", "mjpeg":
			if !slices.Contains(out, codec) {
				out = append(out, codec)
			}
		}
	}
	return out
}

func ProjectCallProfiles(raw json.RawMessage) (*CallProfiles, bool) {
	video, ok := ProjectCallVideo(raw)
	if !ok {
		return nil, false
	}
	return &CallProfiles{Call: *video}, true
}
