package tirtcapi

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
)

var ErrMediaProfile = errors.New("微信 VoIP 媒体参数不可用")

// ValidateMediaProfile checks the media fields described by the wxvoip token API.
// The reporting API stores a broader capability snapshot.
func ValidateMediaProfile(profile json.RawMessage) error {
	var fields map[string]json.RawMessage
	if json.Unmarshal(profile, &fields) != nil || fields == nil {
		return fmt.Errorf("%w，请重新上报 profiles.voip", ErrMediaProfile)
	}
	for _, field := range []struct {
		name    string
		allowed []int
	}{
		{"audio_rate", []int{8000, 16000}},
		{"audio_channels", []int{1, 2}},
	} {
		var value int
		if json.Unmarshal(fields[field.name], &value) != nil || !slices.Contains(field.allowed, value) {
			return fmt.Errorf("%w：请上报 %s，取值为 %d 或 %d", ErrMediaProfile, field.name, field.allowed[0], field.allowed[1])
		}
	}
	normalizeLegacyVideoFields(fields)
	for _, field := range []struct {
		name    string
		allowed []string
	}{
		{"up_video_mt", []string{"h264", "h265", "mjpeg", "none"}},
		{"down_video_mt", []string{"h264", "mjpeg", "none"}},
		{"video_mt", []string{"h264", "mjpeg", "none"}},
		{"down_audio_mt", []string{"alaw", "amr", "opus"}},
	} {
		raw, ok := fields[field.name]
		if !ok {
			continue
		}
		var value string
		if json.Unmarshal(raw, &value) != nil || !slices.Contains(field.allowed, value) {
			return fmt.Errorf("%w：请检查 %s，支持 %v", ErrMediaProfile, field.name, field.allowed)
		}
	}
	if raw, ok := fields["video_res_mode"]; ok {
		var mode string
		if json.Unmarshal(raw, &mode) != nil || !slices.Contains([]string{"auto", "fit_screen", "fill_screen"}, mode) {
			return fmt.Errorf("%w：video_res_mode 支持 auto、fit_screen 或 fill_screen", ErrMediaProfile)
		}
		if mode == "fit_screen" || mode == "fill_screen" {
			var codec string
			rawCodec := fields["down_video_mt"]
			if rawCodec == nil {
				rawCodec = fields["video_mt"]
			}
			if json.Unmarshal(rawCodec, &codec) != nil || codec != "mjpeg" {
				return fmt.Errorf("%w：%s 需要 down_video_mt=mjpeg", ErrMediaProfile, mode)
			}
			for _, name := range []string{"screen_width", "screen_height"} {
				var size int
				if json.Unmarshal(fields[name], &size) != nil || size <= 0 {
					return fmt.Errorf("%w：%s 需要有效的 %s", ErrMediaProfile, mode, name)
				}
				if mode == "fill_screen" && size%2 != 0 {
					return fmt.Errorf("%w：fill_screen 需要 %s 为偶数", ErrMediaProfile, name)
				}
			}
		}
	}
	return nil
}
