package tirtcapi

import (
	"encoding/json"
	"errors"
	"testing"
)

func TestValidateMediaProfile(t *testing.T) {
	for _, profile := range []string{
		`{"audio_rate":8000,"audio_channels":1}`,
		`{"audio_rate":16000,"audio_channels":2,"up_video_mt":"h265","down_video_mt":"none","down_audio_mt":"opus"}`,
		`{"audio_rate":8000,"audio_channels":1,"video_mt":"mjpeg"}`,
		`{"audio_rate":8000,"audio_channels":1,"video_res_mode":"fill_screen","down_video_mt":"mjpeg","screen_width":640,"screen_height":480}`,
		`{"audio_rate":8000,"audio_channels":1,"video_res_mode":"fit_screen","video_mt":"mjpeg","screen_width":641,"screen_height":480}`,
	} {
		if err := ValidateMediaProfile(json.RawMessage(profile)); err != nil {
			t.Errorf("profile %s: %v", profile, err)
		}
	}
	for _, profile := range []string{
		`{}`,
		`{"audio_rate":8000}`,
		`{"audio_rate":48000,"audio_channels":1}`,
		`{"audio_rate":8000,"audio_channels":1,"down_audio_mt":"aac"}`,
		`{"audio_rate":8000,"audio_channels":1,"down_video_mt":"h265"}`,
		`{"audio_rate":8000,"audio_channels":1,"video_res_mode":"fit_screen","down_video_mt":"h264"}`,
		`{"audio_rate":8000,"audio_channels":1,"video_res_mode":"fit_screen","down_video_mt":"mjpeg","screen_width":640}`,
		`{"audio_rate":8000,"audio_channels":1,"video_res_mode":"fill_screen","down_video_mt":"mjpeg","screen_width":641,"screen_height":480}`,
	} {
		if err := ValidateMediaProfile(json.RawMessage(profile)); !errors.Is(err, ErrMediaProfile) {
			t.Errorf("profile %s: got %v, want ErrMediaProfile", profile, err)
		}
	}
}
