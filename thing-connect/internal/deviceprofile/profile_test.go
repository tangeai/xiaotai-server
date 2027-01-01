package deviceprofile

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"testing"
)

func TestStreamIDsValidationAndProjection(t *testing.T) {
	keys := []string{"up_video_streamid", "up_audio_streamid", "down_video_streamid", "down_audio_streamid"}
	for _, scene := range []string{"stream"} {
		for _, key := range keys {
			for _, value := range []string{"0", "15", "-1", "16", "1.5", `"10"`, "null", "true", "[]", "{}"} {
				t.Run(scene+"/"+key+"/"+value, func(t *testing.T) {
					raw := json.RawMessage(fmt.Sprintf(`{"%s":%s}`, key, value))
					store := &storeStub{bound: true}
					err := NewService(store).Report(context.Background(), "device-1", map[string]json.RawMessage{scene: raw})
					if value != "0" && value != "15" {
						if !errors.Is(err, ErrInvalid) || store.written != nil {
							t.Fatalf("invalid report persisted: err=%v written=%s", err, store.written)
						}
						return
					}
					if err != nil {
						t.Fatal(err)
					}
					encoded, _ := json.Marshal(store.written)
					profile := string(encoded)
					if got := string(Public(&profile)[scene][key]); got != value {
						t.Fatalf("stream ID lost: got %s, want %s", got, value)
					}
				})
			}
		}
	}
}

type storeStub struct {
	bound   bool
	version *string
	written map[string]json.RawMessage
	profile json.RawMessage
}

func (s *storeStub) Replace(_ context.Context, _ string, report ReportInput) (bool, error) {
	s.version = report.FirmwareVersion
	s.written = report.Profiles
	return s.bound, nil
}

func (s *storeStub) Get(context.Context, string) (*Snapshot, error) {
	if s.profile == nil {
		return &Snapshot{}, nil
	}
	return &Snapshot{DeviceID: "device-1", Profile: s.profile}, nil
}

func TestValidateSceneSpecificFields(t *testing.T) {
	valid := json.RawMessage(`{"screen_width":640,"screen_height":480,"up_video_mt":"h264","down_video_mt":"mjpeg","down_video_rotation":1,"up_audio_mt":"alaw","down_audio_mt":"amr","audio_rate":8000,"audio_channels":1,"video_res_mode":"fit_screen","calling_timeout_sec":30}`)
	if err := Validate(map[string]json.RawMessage{"voip": valid}); err != nil {
		t.Fatal(err)
	}
	for _, scenes := range []map[string]json.RawMessage{
		{"stream": json.RawMessage(`{"screen_width":640}`)},
		{"voip": json.RawMessage(`{"up_video_mt":["h264"]}`)},
		{"voip": json.RawMessage(`{"up_audio_mt":["alaw"]}`)},
		{"voip": json.RawMessage(`{"up_audio_mt":"none"}`)},
		{"voip": json.RawMessage(`{"has_camera":true}`)},
		{"voip": json.RawMessage(`{"calling_timeout_sec":0}`)},
		{"call": json.RawMessage(`{"down_video_rotation":1}`)},
		{"voip": json.RawMessage(`{"down_video_rotation":3}`)},
	} {
		if err := Validate(scenes); !errors.Is(err, ErrInvalid) {
			t.Fatalf("accepted invalid scenes: %s", scenes)
		}
	}
}

func TestValidateAspectRatioForms(t *testing.T) {
	for _, raw := range []json.RawMessage{
		json.RawMessage(`{"aspect_ratio":"4:3"}`),
		json.RawMessage(`{"aspect_ratio":1.3333}`),
	} {
		if err := Validate(map[string]json.RawMessage{"stream": raw}); err != nil {
			t.Fatalf("valid aspect ratio %s rejected: %v", raw, err)
		}
	}
	if err := Validate(map[string]json.RawMessage{
		"stream": json.RawMessage(`{"aspect_ratio":"1.3333"}`),
	}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("quoted numeric aspect ratio accepted: %v", err)
	}
}

func TestServiceUsesOneStoreBoundary(t *testing.T) {
	store := &storeStub{bound: true}
	service := NewService(store)
	scenes := map[string]json.RawMessage{
		"voip": json.RawMessage(`{"no_video":true,"up_video_mt":"none","down_video_mt":"none"}`),
		"call": json.RawMessage(`{"no_video":true}`),
	}
	if err := service.Report(context.Background(), "device-1", scenes); err != nil {
		t.Fatal(err)
	}
	if string(store.written["voip"]) != `{"down_video_mt":"none","up_video_mt":"none"}` || string(store.written["call"]) != `{}` {
		t.Fatalf("written=%s", store.written)
	}
	if string(scenes["voip"]) != `{"no_video":true,"up_video_mt":"none","down_video_mt":"none"}` {
		t.Fatal("report modified its input")
	}
	store.bound = false
	if err := service.Report(context.Background(), "device-1", scenes); !errors.Is(err, ErrUnbound) {
		t.Fatalf("err=%v", err)
	}
}

func TestReportIgnoresHistoricalNoVideoValues(t *testing.T) {
	for _, value := range []string{"true", "false", "null", `"obsolete"`} {
		store := &storeStub{bound: true}
		raw := json.RawMessage(fmt.Sprintf(`{"up_video_mt":"h264","no_video":%s}`, value))
		profiles := map[string]json.RawMessage{"stream": raw, "call": raw, "voip": raw}
		if err := NewService(store).Report(context.Background(), "device-1", profiles); err != nil {
			t.Fatal(err)
		}
		for scene := range profiles {
			if got := string(store.written[scene]); got != `{"up_video_mt":"h264"}` {
				t.Fatalf("%s no_video=%s stored scene=%s", scene, value, got)
			}
		}
	}
}

func TestPublicAddsDerivedVoIPFieldsInsideScene(t *testing.T) {
	profile := `{"stream":{"up_video_mt":["h264"],"no_video":true},"call":{"down_audio_mt":["opus"],"no_video":true},"voip":{"up_audio_mt":"alaw","down_video_mt":"mjpeg","no_video":true}}`
	public := Public(&profile)
	voip := public["voip"]
	if string(voip["has_camera"]) != "false" || string(voip["has_screen"]) != "true" ||
		string(voip["voip_room_type"]) != `"video"` {
		t.Fatalf("voip=%v", voip)
	}
	if _, ok := public["stream"]["has_camera"]; ok {
		t.Fatal("derived VoIP field leaked into stream")
	}
	for _, scene := range []string{"stream", "call", "voip"} {
		if _, ok := public[scene]["no_video"]; ok {
			t.Fatalf("%s exposes historic no_video: %v", scene, public)
		}
	}
	if string(public["stream"]["up_video_mt"]) != `["h264"]` ||
		string(public["call"]["down_audio_mt"]) != `["opus"]` ||
		string(voip["up_audio_mt"]) != `"alaw"` || voip["up_video_mt"] != nil || voip["down_audio_mt"] != nil {
		t.Fatalf("directional capabilities changed: %v", public)
	}
}

func TestPublicMetadataPreservesOpaqueValues(t *testing.T) {
	profile := `{"hardware":{"chip_model":"芯片 / 任意值","board_model":"开发板 任意值"},"firmware_version":"版本 任意值","stream":{}}`
	metadata := PublicMetadata(&profile)
	if metadata.Hardware == nil || metadata.Hardware.ChipModel == nil || metadata.Hardware.BoardModel == nil ||
		*metadata.Hardware.ChipModel != "芯片 / 任意值" || *metadata.Hardware.BoardModel != "开发板 任意值" ||
		metadata.FirmwareVersion == nil || *metadata.FirmwareVersion != "版本 任意值" {
		t.Fatalf("metadata=%+v", metadata)
	}
	if len(Public(&profile)["stream"]) != 0 {
		t.Fatal("metadata leaked into media profiles")
	}
}

func TestPublicKeepsDerivedStateForEmptyVoIPScene(t *testing.T) {
	profile := `{"voip":{}}`
	voip := Public(&profile)["voip"]
	if len(voip) != 3 || string(voip["has_camera"]) != "false" ||
		string(voip["has_screen"]) != "false" || string(voip["voip_room_type"]) != `"voice"` {
		t.Fatalf("voip=%v", voip)
	}
}

func TestPublicProjectsMigratedLegacyVoIP(t *testing.T) {
	profile := `{"voip":{"video_mt":"h264","down_audio_mt":"amr","camera_rotation":90,"down_video_rotation":2,"device_id":"untrusted","future_option":true}}`
	voip := Public(&profile)["voip"]
	if string(voip["up_video_mt"]) != `"h264"` || string(voip["down_video_mt"]) != `"h264"` {
		t.Fatalf("voip=%v", voip)
	}
	if string(voip["down_video_rotation"]) != "2" {
		t.Fatalf("down_video_rotation=%s", voip["down_video_rotation"])
	}
	if _, ok := voip["device_id"]; ok {
		t.Fatal("identity field exposed")
	}
	if _, ok := voip["future_option"]; ok {
		t.Fatal("unknown field exposed")
	}
}

func TestVoIPReadsOnlyVoIPScene(t *testing.T) {
	store := &storeStub{profile: json.RawMessage(`{"stream":{"audio_rate":8000},"voip":{"down_audio_mt":"amr","no_video":false}}`)}
	raw, err := NewService(store).VoIP(context.Background(), "device-1")
	if err != nil || string(raw) != `{"down_audio_mt":"amr"}` {
		t.Fatalf("raw=%s err=%v", raw, err)
	}
}

func TestPublicDoesNotInventStreamIDs(t *testing.T) {
	for _, profile := range []string{`{"stream":{}}`, `{"stream":{"up_audio_mt":["alaw"]}}`} {
		stream := Public(&profile)["stream"]
		for _, key := range []string{"up_audio_streamid", "up_video_streamid", "down_audio_streamid", "down_video_streamid"} {
			if _, exists := stream[key]; exists {
				t.Fatalf("unreported %s added", key)
			}
		}
	}
}

func TestAIProfileRemainsUnsupported(t *testing.T) {
	if err := Validate(map[string]json.RawMessage{"ai": json.RawMessage(`{"up_audio_streamid":1}`)}); !errors.Is(err, ErrInvalid) {
		t.Fatal("AI profile accepted")
	}
}

func TestOtherScenesStreamIDContractUnchanged(t *testing.T) {
	for _, scene := range []string{"call", "voip"} {
		for _, key := range []string{"up_audio_streamid", "up_video_streamid", "down_audio_streamid", "down_video_streamid"} {
			raw := json.RawMessage(fmt.Sprintf(`{"%s":0}`, key))
			if err := Validate(map[string]json.RawMessage{scene: raw}); !errors.Is(err, ErrInvalid) {
				t.Fatalf("%s accepted %s", scene, key)
			}
			profile := fmt.Sprintf(`{"%s":%s}`, scene, raw)
			if _, ok := Public(&profile)[scene][key]; ok {
				t.Fatalf("%s exposes %s", scene, key)
			}
		}
	}
}

func TestReportDeviceAcceptsLegacyProfilesOnly(t *testing.T) {
	for _, body := range []string{`{"profiles":{"stream":{}}}`, `{"profiles":{"stream":{}},"hardware":{"board_model":""}}`} {
		var input ReportInput
		if err := json.Unmarshal([]byte(body), &input); err != nil {
			t.Fatal(err)
		}
		store := &storeStub{bound: true}
		if err := NewService(store).ReportDevice(context.Background(), "device", input); err != nil || string(store.written["stream"]) != "{}" {
			t.Fatal(body, store.written, err)
		}
	}
}

func TestReportedFirmwareVersion(t *testing.T) {
	for _, tc := range []struct{ input, want string }{
		{"0.0.0", "0.0.0"}, {"10.20.301", "10.20.301"}, {"1.4.2+20260929", ""}, {"1.4.2-beta.1", ""},
		{"1.2.0+build.112", ""}, {"1.2.0xxxx.xx", ""}, {"1.4.2.3", ""},
		{"1.2.0+build.", ""}, {"1.2.0+build.112x", ""},
		{"1.2.03test", ""}, {"01.2.0+build.1", ""}, {"v1.4.2", ""}, {"1.4", ""}, {" 1.4.2", ""}, {"", ""},
	} {
		store := &storeStub{bound: true}
		report := ReportInput{FirmwareVersion: &tc.input, Profiles: map[string]json.RawMessage{"stream": json.RawMessage("{}")}}
		if err := NewService(store).ReportDevice(context.Background(), "device", report); err != nil || store.written == nil {
			t.Fatalf("report with version %q: %v", tc.input, err)
		}
		if tc.want == "" {
			if store.version != nil {
				t.Errorf("invalid version %q retained", tc.input)
			}
		} else if store.version == nil || *store.version != tc.want {
			t.Errorf("expected normalized version %q for %q", tc.want, tc.input)
		}
	}
}

func TestLegacyWatchFlagPreservesStream(t *testing.T) {
	for _, v := range []string{"true", "false"} {
		stream := `{"watch_lease_v1":` + v + `,"up_video_streamid":11}`
		if err := Validate(map[string]json.RawMessage{"stream": json.RawMessage(stream)}); err != nil {
			t.Fatal(err)
		}
		raw := `{"stream":` + stream + `}`
		got := Public(&raw)["stream"]
		if string(got["watch_lease_v1"]) != v || string(got["up_video_streamid"]) != "11" {
			t.Fatalf("lost legacy stream: %v", got)
		}
	}
}

func TestProjectionFiltersStoredFieldsWithoutRelaxingReports(t *testing.T) {
	for _, scene := range []string{"stream", "call", "voip"} {
		for _, raw := range []string{`{"unknown":true}`, `{"audio_rate":null}`, `{"audio_rate":8000,"private":1}`, `{"up_video_streamid":16}`, `{"controls":{"center":{"label":"12345"}}}`} {
			store := &storeStub{bound: true}
			if err := NewService(store).Report(context.Background(), "device", map[string]json.RawMessage{scene: json.RawMessage(raw)}); !errors.Is(err, ErrInvalid) || store.written != nil {
				t.Fatalf("invalid %s report reached persistence: %s", scene, raw)
			}
		}
	}
	raw := `{"stream":{"controls":{"keys":[{"slot":"k1"},{"slot":"k1"}]},"aspect_ratio":"4:3","up_audio_streamid":0,"up_video_streamid":7,"up_video_mt":["h264","bad"],"secret":1},"call":{"connection_proof_v1":true,"future":1},"private":{"audio_rate":8000}}`
	got, _ := json.Marshal(Public(&raw))
	if string(got) != `{"call":{"connection_proof_v1":true},"stream":{"aspect_ratio":"4:3","up_audio_streamid":0,"up_video_streamid":7}}` {
		t.Fatal(string(got))
	}
	before := omittedScenes.Load()
	raw = `{"stream":{"bad":1},"call":{},"voip":{"audio_rate":0}}`
	if got := Public(&raw); len(got) != 1 || got["call"] == nil || omittedScenes.Load() != before+2 {
		t.Fatal(got)
	}
}

func TestProjectCallProfiles(t *testing.T) {
	for _, raw := range []string{
		"", "bad", "null", "[]", "{}", `{"voip":{},"audio_rate":8000}`,
		`{"call":null}`,
		`{"call":"bad"}`,
		`{"call":[]}`,
		`{"call":{}}`,
		`{"call":{"connection_proof_v1":true}}`,
		`{"up_video_mt":null,"audio_rate":null}`,
	} {
		if p, ok := ProjectCallProfiles(json.RawMessage(raw)); ok || p != nil {
			t.Errorf("unexpected profile for %q: %+v", raw, p)
		}
	}
	for _, scene := range []string{
		`{"up_audio_mt":["opus"]}`,
		`{"down_audio_mt":"pcm"}`,
		`{"audio_channels":1}`,
		`{"audio_rate":8000}`,
		`{"up_video_mt":["none","","vp8"]}`,
		`{"down_video_mt":" none "}`,
		`{"up_video_mt":[]}`,
	} {
		p, ok := ProjectCallProfiles(json.RawMessage(scene))
		b, err := json.Marshal(p)
		if !ok || err != nil || string(b) != `{"call":{"up_video_mt":[],"down_video_mt":[]}}` {
			t.Errorf("%s: %s %v", scene, b, err)
		}
	}
	scene := `{"up_video_mt":[" H265 ","none","h264","H265","vp8","MJPEG"],"down_video_mt":"mjPeg|H264,none/h265;h264\tVP8 h265"}`
	snapshot := `{"call":` + scene + `,"voip":{"up_video_mt":"none","down_video_mt":"none"}}`
	for _, raw := range []string{scene, snapshot} {
		p, ok := ProjectCallProfiles(json.RawMessage(raw))
		b, err := json.Marshal(p)
		if !ok || err != nil || string(b) != `{"call":{"up_video_mt":["h265","h264","mjpeg"],"down_video_mt":["mjpeg","h264","h265"]}}` {
			t.Errorf("%s: %s %v", raw, b, err)
		}
	}
	v := Public(&snapshot)["voip"]
	if camera, screen, kind := DerivedVoIP(v); camera || screen || kind != "voice" || string(v["up_video_mt"]) != `"none"` || string(v["down_video_mt"]) != `"none"` {
		t.Fatal(v)
	}
}
