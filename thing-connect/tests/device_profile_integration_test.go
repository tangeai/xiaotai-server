package tests

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"thing-connect/internal/deviceprofile"
)

// Exercise both real HTTP servers and MySQL/Redis: device reports must become
// visible only to its owner, and invalid/unbound reports must not change data.
func TestDeviceProfileReportToUserDeviceList(t *testing.T) {
	s := newSuite(t)
	cfg := loadConfig(t)
	newUser := func() int64 {
		r, err := s.sqlDB.Exec(`INSERT INTO users(email,password,bind_quota) VALUES(?,?,10)`, uniqueEmail(), "profile-test-hash")
		if err != nil {
			t.Fatal(err)
		}
		id, err := r.LastInsertId()
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { s.sqlDB.Exec(`DELETE FROM users WHERE id=?`, id) })
		return id
	}
	owner, other := newUser(), newUser()
	device := fmt.Sprintf("PROF%x", time.Now().UnixNano())
	if _, err := s.sqlDB.Exec(`INSERT INTO device_bind(device_id,user_id,device_name,bind_time) VALUES(?,?,?,NOW())`, device, owner, "上报验收设备"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		s.sqlDB.Exec(`DELETE FROM device_profile WHERE device_id=?`, device)
		s.sqlDB.Exec(`DELETE FROM device_bind WHERE device_id=?`, device)
	})
	deviceToken := deviceJWT(t, cfg.JWTSecret, device)
	ownerToken := userJWT(t, cfg.JWTSecret, owner)
	otherToken := userJWT(t, cfg.JWTSecret, other)
	post := func(body any) *apiResp { return doPost(t, s.devSrv.URL+"/v1/device/profile", deviceToken, body) }
	type deviceInfo struct {
		FirmwareFamily  *string                               `json:"firmware_family"`
		BuildNumber     *uint32                               `json:"build_number"`
		DeviceID        string                                `json:"device_id"`
		Hardware        *deviceprofile.Hardware               `json:"hardware"`
		FirmwareVersion *string                               `json:"firmware_version"`
		Profiles        map[string]map[string]json.RawMessage `json:"profiles"`
	}
	list := func(token string) []deviceInfo {
		r := s.usrGET(t, "/v1/user/device/list", token)
		if r.Code != 200 || r.HTTPStatus != 200 {
			t.Fatalf("list status=%d code=%d", r.HTTPStatus, r.Code)
		}
		var rows []deviceInfo
		if err := json.Unmarshal(r.Data, &rows); err != nil {
			t.Fatal(err)
		}
		return rows
	}
	snapshot := map[string]any{
		"hardware":         map[string]any{"chip_model": "任意芯片值", "board_model": "任意开发板值"},
		"firmware_version": "1.4.2",
		"firmware_family":  "  Team/Repo  ", "build_number": 0,
		"profiles": map[string]any{
			"stream": map[string]any{"up_audio_mt": []string{"pcm"}, "up_video_mt": []string{}, "camera_rotation": 0, "hor_mirror": false, "no_video": true,
				"up_audio_streamid": 0, "up_video_streamid": 2, "down_audio_streamid": 3, "down_video_streamid": 15},
			"call": map[string]any{"down_audio_mt": []string{"opus", "amr"}, "audio_rate": 16000, "no_video": true},
			"voip": map[string]any{"up_audio_mt": "alaw", "down_audio_mt": "amr", "up_video_mt": "h264", "audio_rate": 8000, "audio_channels": 1, "camera_rotation": 90, "no_video": true},
		}}
	if r := post(map[string]any{"firmware_version": "unknown", "profiles": map[string]any{"stream": map[string]any{}}}); r.Code != 200 {
		t.Fatalf("initial report with unknown version: %+v", r)
	}
	var storedVersion bool
	if err := s.sqlDB.Get(&storedVersion, `SELECT JSON_CONTAINS_PATH(profile,'one','$.firmware_version') FROM device_profile WHERE device_id=?`, device); err != nil || storedVersion {
		t.Fatalf("initial invalid version persisted: present=%v err=%v", storedVersion, err)
	}
	for i := 0; i < 2; i++ {
		r := post(snapshot)
		if r.HTTPStatus != 200 || r.Code != 200 {
			t.Fatalf("report attempt %d: %+v", i, r)
		}
	}
	var storedNoVideo bool
	if err := s.sqlDB.Get(&storedNoVideo, `SELECT JSON_CONTAINS_PATH(profile,'one','$.stream.no_video','$.call.no_video','$.voip.no_video') FROM device_profile WHERE device_id=?`, device); err != nil || storedNoVideo {
		t.Fatalf("no_video persisted: present=%v err=%v", storedNoVideo, err)
	}
	// With no Device consumer in this suite a missing projection is unknown.
	unknown := s.usrGET(t, "/v1/user/device/list", ownerToken)
	if unknown.HTTPStatus != 503 || unknown.Code != 503 || len(unknown.Data) != 0 {
		t.Fatalf("unknown presence exposed as a list: %+v", unknown)
	}
	key := "online:sn_" + device
	if err := s.rdb.Set(context.Background(), key, "1", time.Minute).Err(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.rdb.Del(context.Background(), key) })
	rows := list(ownerToken)
	if len(rows) != 1 || rows[0].DeviceID != device {
		t.Fatalf("owner devices=%+v", rows)
	}
	if rows[0].BuildNumber == nil || *rows[0].BuildNumber != 0 || rows[0].FirmwareFamily == nil || *rows[0].FirmwareFamily != "Team/Repo" {
		t.Fatal("firmware metadata missing", rows[0])
	}
	profiles := rows[0].Profiles
	if rows[0].Hardware == nil || rows[0].Hardware.ChipModel == nil || rows[0].Hardware.BoardModel == nil ||
		*rows[0].Hardware.ChipModel != "任意芯片值" || *rows[0].Hardware.BoardModel != "任意开发板值" ||
		rows[0].FirmwareVersion == nil || *rows[0].FirmwareVersion != "1.4.2" {
		t.Fatalf("metadata not projected: %+v", rows[0])
	}
	for key, want := range map[string]string{"up_audio_streamid": "0", "up_video_streamid": "2", "down_audio_streamid": "3", "down_video_streamid": "15"} {
		if got := string(profiles["stream"][key]); got != want {
			t.Fatalf("%s=%s, want %s", key, got, want)
		}
	}
	if string(profiles["stream"]["hor_mirror"]) != "false" || string(profiles["stream"]["camera_rotation"]) != "0" {
		t.Fatal("explicit values lost", profiles)
	}
	if string(profiles["voip"]["up_audio_mt"]) != `"alaw"` || string(profiles["voip"]["down_audio_mt"]) != `"amr"` ||
		string(profiles["voip"]["voip_room_type"]) != `"video"` || profiles["voip"]["down_video_mt"] != nil {
		t.Fatal("VoIP profile projection invalid", profiles)
	}
	var formats []string
	_ = json.Unmarshal(profiles["call"]["down_audio_mt"], &formats)
	if len(formats) != 2 || formats[0] != "opus" || formats[1] != "amr" {
		t.Fatal("codec preference changed", formats)
	}
	if len(list(otherToken)) != 0 {
		t.Fatal("other owner can see device profile")
	}
	for _, family := range []string{strings.Repeat("界", 129), "a\u0000b"} {
		r := post(map[string]any{"profiles": map[string]any{"call": map[string]any{"audio_rate": 8000}}, "firmware_family": family})
		if r.HTTPStatus != 400 || r.Code != 40000 {
			t.Fatal("invalid firmware family accepted", r)
		}
	}
	for _, input := range []map[string]any{{"profiles": map[string]any{"call": map[string]any{"audio_rate": 8000}}}, {"profiles": map[string]any{"call": map[string]any{"audio_rate": 8000}}, "firmware_family": "   "}} {
		if r := post(input); r.Code != 200 {
			t.Fatal(r)
		}
		got := list(ownerToken)[0]
		want := "Team/Repo"
		if _, ok := input["firmware_family"]; ok {
			want = ""
		}
		if got.FirmwareFamily == nil || *got.FirmwareFamily != want || got.BuildNumber == nil || *got.BuildNumber != 0 {
			t.Fatalf("partial report lost metadata: %+v", got)
		}
	}
	for _, tc := range []struct {
		reported, wantVersion string
		sendBuild             bool
		wantBuild             uint32
	}{
		{"1.2.0+build.112", "1.4.2", false, 0},
		{"1.2.0+build.112", "1.4.2", true, 113},
		{"1.2.123", "1.2.123", false, 113},
	} {
		input := map[string]any{"firmware_version": tc.reported, "profiles": snapshot["profiles"]}
		if tc.sendBuild {
			input["build_number"] = tc.wantBuild
		}
		if r := post(input); r.Code != 200 {
			t.Fatalf("report %q: %+v", tc.reported, r)
		}
		got := list(ownerToken)[0]
		if got.FirmwareVersion == nil || *got.FirmwareVersion != tc.wantVersion || got.BuildNumber == nil || *got.BuildNumber != tc.wantBuild {
			t.Fatalf("metadata for %q: %+v", tc.reported, got)
		}
	}
	for _, version := range []any{"1.2.0xxxx.xx", "1.4+20260929", "", nil, 42, true, []string{}, map[string]any{}} {
		input := map[string]any{"firmware_version": version, "profiles": map[string]any{"stream": map[string]any{"camera_rotation": 90}}}
		if r := post(input); r.HTTPStatus != 200 || r.Code != 200 {
			t.Fatalf("invalid version %v blocked report: %+v", version, r)
		}
		got := list(ownerToken)[0]
		if got.FirmwareVersion == nil || *got.FirmwareVersion != "1.2.123" || got.BuildNumber == nil || *got.BuildNumber != 113 ||
			string(got.Profiles["stream"]["camera_rotation"]) != "90" {
			t.Fatalf("invalid version %v: %+v", version, got)
		}
	}
	var count int
	if err := s.sqlDB.Get(&count, `SELECT COUNT(*) FROM device_profile WHERE device_id=?`, device); err != nil || count != 1 {
		t.Fatalf("duplicate report rows=%d err=%v", count, err)
	}
	if err := s.sqlDB.Get(&count, `SELECT COUNT(*) FROM information_schema.tables WHERE table_schema=DATABASE() AND table_name='device_media_profile'`); err != nil || count != 0 {
		t.Fatal("obsolete table exists", count, err)
	}
	var before string
	_ = s.sqlDB.Get(&before, `SELECT profile FROM device_profile WHERE device_id=?`, device)
	invalid := post(map[string]any{"profiles": map[string]any{"stream": map[string]any{"device_key": "not-allowed"}}})
	if invalid.HTTPStatus != 400 || invalid.Code != 40000 {
		t.Fatal("invalid field accepted", invalid)
	}
	var after string
	_ = s.sqlDB.Get(&after, `SELECT profile FROM device_profile WHERE device_id=?`, device)
	if after != before {
		t.Fatal("invalid report partially committed")
	}
	denied := doPost(t, s.devSrv.URL+"/v1/device/profile", ownerToken, snapshot)
	if denied.HTTPStatus != 401 || denied.Code != 401 {
		t.Fatal("user token accepted for device report", denied)
	}
	cleared := post(map[string]any{"profiles": map[string]any{"stream": map[string]any{}, "voip": map[string]any{}}})
	if cleared.Code != 200 {
		t.Fatal(cleared)
	}
	profiles = list(ownerToken)[0].Profiles
	voip := profiles["voip"]
	if len(profiles["stream"]) != 0 || len(profiles["call"]) == 0 || len(voip) != 3 ||
		string(voip["has_camera"]) != "false" || string(voip["has_screen"]) != "false" ||
		string(voip["voip_room_type"]) != `"voice"` {
		t.Fatal("scene replacement/fallback semantics broken", profiles)
	}
	if _, err := s.sqlDB.Exec(`UPDATE device_bind SET user_id=0,unbind_time=NOW() WHERE device_id=?`, device); err != nil {
		t.Fatal(err)
	}
	unbound := post(snapshot)
	if unbound.HTTPStatus != 410 || unbound.Code != 6006 {
		t.Fatal("unbound report accepted", unbound)
	}
	if len(list(ownerToken)) != 0 {
		t.Fatal("unbound device visible")
	}
	var audit struct {
		Created time.Time `db:"created_at"`
		Updated time.Time `db:"updated_at"`
	}
	if err := s.sqlDB.Get(&audit, `SELECT created_at,updated_at FROM device_profile WHERE device_id=?`, device); err != nil {
		t.Fatal(err)
	}
	if audit.Created.IsZero() || audit.Updated.Before(audit.Created) {
		t.Fatal("invalid audit timestamps", audit)
	}
}
