package mysql_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/golang-jwt/jwt/v5"

	"thing-connect/internal/admin"
	r "thing-connect/internal/recognition"
	"thing-connect/internal/recognitionprovider"
	m "thing-connect/internal/store/mysql"
	adminmysql "thing-connect/internal/store/mysql/admin"
	mysqlmigrate "thing-connect/internal/store/mysql/migrate"
	rechandler "thing-connect/recognition-server/handler"
)

// rcPolicyBytes mirrors xiaotai-esp32's RC_POLICY_BYTES (2048 bytes) hard cap
// on the entire GET /v1/recognition/config HTTP response body.
const rcPolicyBytes = 2048

type stubCompatVisionProvider struct{}

func (stubCompatVisionProvider) AnalyzeImages(context.Context, r.Config, r.VisionRequest) (json.RawMessage, r.CallUsage, error) {
	return nil, r.CallUsage{}, nil
}

func (stubCompatVisionProvider) RepairVisionOutput(context.Context, r.Config, r.VisionRequest, []byte, string) (json.RawMessage, r.CallUsage, error) {
	return nil, r.CallUsage{}, nil
}

func signRecognitionJWT(t *testing.T, secret string, claims jwt.MapClaims) string {
	t.Helper()
	cp := jwt.MapClaims{"exp": time.Now().Add(time.Hour).Unix()}
	for k, v := range claims {
		cp[k] = v
	}
	tok, err := jwt.NewWithClaims(jwt.SigningMethodHS256, cp).SignedString([]byte(secret))
	if err != nil {
		t.Fatalf("sign jwt: %v", err)
	}
	return "Bearer " + tok
}

func TestDeviceConfigBackwardCompatMySQL(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	if err := mysqlmigrate.Migrate(db); err != nil {
		t.Fatalf("migrate core: %v", err)
	}
	if err := mysqlmigrate.MigrateAdmin(db); err != nil {
		t.Fatalf("migrate admin: %v", err)
	}

	adminStore := adminmysql.NewRecognitionStore(db)
	adminSvc := admin.NewRecognitionService(adminStore)
	adminSvc.SetStorageChecker(func(context.Context) bool { return true })
	meta := admin.BoardRequestMeta{
		Actor:  admin.AccessIdentity{UserID: 1, Roles: []string{"super_admin"}},
		Reason: "B1 设备配置兼容性契约测试",
	}

	// Seed owner, shared guest, and bound device.
	ownerID := seedUser(t, db)
	guestID := seedUser(t, db)
	devID, _ := seedPool(t, db)
	res, err := db.Exec(`INSERT INTO device_bind(device_id,user_id,device_name,bind_time) VALUES(?,?,?,NOW())`, devID, ownerID, "卧室音箱")
	if err != nil {
		t.Fatal(err)
	}
	bindDBID, _ := res.LastInsertId()
	shareDigest := sha256.Sum256([]byte("compat-share-" + devID))
	if _, err := db.Exec(`INSERT INTO device_shares(token_digest,binding_id,binding_revision,device_id,owner_id,expires_at,claimed_by) VALUES(?,?,1,?,?,?,?)`,
		shareDigest[:], bindDBID, devID, ownerID, time.Now().Add(time.Hour).Unix(), guestID); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = db.Exec(`DELETE FROM recognition_transcript_segment WHERE task_id IN (SELECT id FROM recognition_task WHERE device_id=?)`, devID)
		_, _ = db.Exec(`DELETE FROM recognition_media WHERE task_id IN (SELECT id FROM recognition_task WHERE device_id=?)`, devID)
		_, _ = db.Exec(`DELETE FROM recognition_call WHERE task_id IN (SELECT id FROM recognition_task WHERE device_id=?)`, devID)
		_, _ = db.Exec(`DELETE FROM recognition_outbox WHERE device_id=?`, devID)
		_, _ = db.Exec(`DELETE FROM recognition_task WHERE device_id=?`, devID)
		_, _ = db.Exec(`DELETE FROM recognition_device WHERE device_id=?`, devID)
		cleanBind(t, db, devID)
	})

	// Create 2 audio_direct schemes and 1 preset audio_asr_llm meeting scheme.
	direct1, err := adminSvc.SaveScheme(ctx, r.Scheme{
		Name:        "婴儿哭声检测",
		Description: "检测录音中是否有婴儿哭声",
		Pipeline:    r.PipelineAudioDirect,
		MediaType:   "audio",
		Model:       "qwen3-omni-flash",
		Prompt:      "检测婴儿哭声",
		OutputMode:  "text_audio",
		Voice:       "Cherry",
		Limits:      r.Limits{MaxFileBytes: 5 << 20, MaxAudioSeconds: 15},
		Retention:   &r.RetentionConfig{MediaDays: 0, ResultDays: 0},
	}, "save", 0, meta)
	if err != nil {
		t.Fatalf("save direct1: %v", err)
	}
	direct2, err := adminSvc.SaveScheme(ctx, r.Scheme{
		Name:        "异常吵闹检测",
		Description: "检测环境是否有持续剧烈吵闹或尖叫",
		Pipeline:    r.PipelineAudioDirect,
		MediaType:   "audio",
		Model:       "qwen3-omni-flash",
		Prompt:      "检测异常吵闹",
		OutputMode:  "text",
		Limits:      r.Limits{MaxFileBytes: 4 << 20, MaxAudioSeconds: 20},
		Retention:   &r.RetentionConfig{MediaDays: 0, ResultDays: 0},
	}, "save", 0, meta)
	if err != nil {
		t.Fatalf("save direct2: %v", err)
	}
	meetingDraft := r.DefaultMeetingScheme()
	meeting, err := adminSvc.SaveScheme(ctx, meetingDraft, "save", 0, meta)
	if err != nil {
		t.Fatalf("save meeting: %v", err)
	}
	t.Cleanup(func() {
		for _, id := range []string{direct1.ID, direct2.ID, meeting.ID} {
			_, _ = db.Exec(`DELETE FROM recognition_scheme_version WHERE scheme_id=?`, id)
			_, _ = db.Exec(`DELETE FROM recognition_scheme WHERE id=?`, id)
		}
	})

	// Enable all 3 preset image_batch_llm schemes (image-general, image-wiki, image-scene)
	// and restore their default disabled state on cleanup.
	allAdminSchemes, err := adminSvc.Schemes(ctx)
	if err != nil {
		t.Fatalf("list admin schemes: %v", err)
	}
	presetIDs := []string{r.ImageSchemeGeneralID, r.ImageSchemeWikiID, r.ImageSchemeSceneID}
	presetSchemes := map[string]r.Scheme{}
	for _, sc := range allAdminSchemes {
		for _, wantID := range presetIDs {
			if sc.ID == wantID {
				presetSchemes[wantID] = sc
			}
		}
	}
	origPresetEnabled := make(map[string]bool, len(presetIDs))
	for _, wantID := range presetIDs {
		sc, ok := presetSchemes[wantID]
		if !ok {
			t.Fatalf("missing preset image scheme %s", wantID)
		}
		origPresetEnabled[wantID] = sc.Enabled
	}
	t.Cleanup(func() {
		latest, listErr := adminSvc.Schemes(ctx)
		if listErr != nil {
			t.Errorf("cleanup list admin schemes: %v", listErr)
			return
		}
		for _, cur := range latest {
			orig, tracked := origPresetEnabled[cur.ID]
			if !tracked || cur.Enabled == orig {
				continue
			}
			cur.Enabled = orig
			if _, restoreErr := adminSvc.SaveScheme(ctx, cur, "status", cur.Revision, meta); restoreErr != nil {
				t.Errorf("cleanup restore preset %s enabled=%v: %v", cur.ID, orig, restoreErr)
			}
		}
	})
	for _, wantID := range presetIDs {
		sc := presetSchemes[wantID]
		if !sc.Enabled {
			sc.Enabled = true
			sc, err = adminSvc.SaveScheme(ctx, sc, "status", sc.Revision, meta)
			if err != nil {
				t.Fatalf("enable preset %s: %v", wantID, err)
			}
		}
		presetSchemes[wantID] = sc
	}

	// Wire real recognition.Service + HTTP handler.
	_, ossCfg := newMockS3(t, "rec-compat-test")
	recStore := m.NewRecognitionStore(db)
	prov := &fakeUnifiedProvider{exportClient: recognitionprovider.New()}
	cfg := r.DefaultConfig()
	cfg.APIKey = "test-main-key"
	svc := r.New(recStore, prov, cfg)
	svc.SetVisionProvider(stubCompatVisionProvider{})
	if err := svc.ConfigureStorage(ossCfg); err != nil {
		t.Fatal(err)
	}

	gin.SetMode(gin.TestMode)
	engine := gin.New()
	secret := "compat-test-jwt-secret-32-characters"
	rechandler.Register(engine, secret, svc)

	devAuth := signRecognitionJWT(t, secret, jwt.MapClaims{"device_id": devID})
	ownerAuth := signRecognitionJWT(t, secret, jwt.MapClaims{"user_id": ownerID})
	guestAuth := signRecognitionJWT(t, secret, jwt.MapClaims{"user_id": guestID})

	doJSON := func(method, path, auth, body string) *httptest.ResponseRecorder {
		t.Helper()
		var reader *strings.Reader
		if body != "" {
			reader = strings.NewReader(body)
		} else {
			reader = strings.NewReader("")
		}
		req := httptest.NewRequest(method, path, reader)
		req.Header.Set("Authorization", auth)
		if body != "" {
			req.Header.Set("Content-Type", "application/json")
		}
		w := httptest.NewRecorder()
		engine.ServeHTTP(w, req)
		return w
	}

	setSelectionHTTP := func(enabled bool, bindings []r.Binding, expectedRev int64) int64 {
		t.Helper()
		raw, _ := json.Marshal(map[string]any{
			"enabled":           enabled,
			"schemes":           bindings,
			"expected_revision": expectedRev,
		})
		w := doJSON(http.MethodPut, "/v1/recognition/devices/"+devID+"/config", ownerAuth, string(raw))
		if w.Code != http.StatusOK {
			t.Fatalf("PUT device config status=%d body=%s", w.Code, w.Body.String())
		}
		var env struct {
			Code int     `json:"code"`
			Data r.State `json:"data"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &env); err != nil || env.Code != 200 {
			t.Fatalf("decode PUT config: err=%v body=%s", err, w.Body.String())
		}
		return env.Data.Policy.Revision
	}

	// (b) Audio-direct-only device /config matches pre-#106 (6e299b2^) legacy contract fixture.
	rev := setSelectionHTTP(true, []r.Binding{{ID: direct1.ID, Version: direct1.Version}}, 0)
	t.Run("audio_direct only matches pre-106 legacy contract fixture", func(t *testing.T) {
		w := doJSON(http.MethodGet, "/v1/recognition/config", devAuth, "")
		if w.Code != http.StatusOK {
			t.Fatalf("GET /config status=%d body=%s", w.Code, w.Body.String())
		}
		rawBody := w.Body.Bytes()
		t.Logf("device /config (1 audio_direct only) size = %d bytes (limit %d)", len(rawBody), rcPolicyBytes)
		if len(rawBody) > rcPolicyBytes {
			t.Fatalf("audio_direct-only /config body %d bytes exceeds firmware RC_POLICY_BYTES=%d: %s", len(rawBody), rcPolicyBytes, rawBody)
		}

		// Fixed pre-#106 (6e299b2^) legacy contract fixture for audio_direct-only device.
		nowMonth := time.Now().UTC().Format("2006-01")
		wantLegacyFixture := map[string]any{
			"code": float64(200),
			"msg":  "ok",
			"data": map[string]any{
				"policy": map[string]any{
					"enabled":               true,
					"allowed":               true,
					"monthly_limit":         float64(r.DefaultMonthlyLimit),
					"monthly_audio_seconds": float64(r.DefaultMonthlyAudioSeconds),
					"monthly_image_limit":   float64(r.DefaultMonthlyImageLimit),
					"revision":              float64(rev),
					"schemes": []any{
						map[string]any{
							"scheme_id":      direct1.ID,
							"scheme_version": float64(direct1.Version),
						},
					},
				},
				"schemes": []any{
					map[string]any{
						"scheme_id":          direct1.ID,
						"scheme_version":     float64(direct1.Version),
						"revision":           float64(direct1.Revision),
						"name":               "婴儿哭声检测",
						"description":        "检测录音中是否有婴儿哭声",
						"pipeline":           r.PipelineAudioDirect,
						"media_type":         "audio",
						"output_schema_mode": r.OutputSchemaStandardAlert,
						"model":              "qwen3-omni-flash",
						"output_mode":        "text_audio",
						"voice":              "Cherry",
						"limits": map[string]any{
							"max_file_bytes":    float64(5 << 20),
							"max_audio_seconds": float64(15),
						},
						"retention": map[string]any{
							"media_days":  float64(0),
							"result_days": float64(0),
						},
						"enabled": true,
					},
				},
				"usage": map[string]any{
					"month":          nowMonth,
					"used":           float64(0),
					"audio_seconds":  float64(0),
					"input_tokens":   float64(0),
					"output_tokens":  float64(0),
					"unknown_calls":  float64(0),
					"tts_characters": float64(0),
					"image_count":    float64(0),
				},
				"effective_enabled": true,
				"upload_limits": map[string]any{
					"max_file_bytes":    float64(5 << 20),
					"max_audio_seconds": float64(15),
				},
				"is_owner": true,
			},
		}

		var got map[string]any
		if err := json.Unmarshal(rawBody, &got); err != nil {
			t.Fatalf("unmarshal /config: %v", err)
		}
		if !reflect.DeepEqual(got, wantLegacyFixture) {
			wantBytes, _ := json.Marshal(wantLegacyFixture)
			t.Fatalf("audio_direct-only /config diverged from legacy fixture:\ngot:  %s\nwant: %s", rawBody, wantBytes)
		}
		// Must not emit pipelines, image_batch_llm, or capabilities when only audio_direct is selected.
		dataObj := got["data"].(map[string]any)
		for _, forbidden := range []string{"pipelines", "capabilities"} {
			if _, exists := dataObj[forbidden]; exists {
				t.Fatalf("unexpected %q key in audio_direct-only device /config: %s", forbidden, rawBody)
			}
		}
	})

	// (a) Enable ALL 3 preset image schemes + preset meeting scheme + audio_direct.
	allBindings := []r.Binding{
		{ID: direct1.ID, Version: direct1.Version},
		{ID: meeting.ID, Version: meeting.Version},
		{ID: presetSchemes[r.ImageSchemeGeneralID].ID, Version: presetSchemes[r.ImageSchemeGeneralID].Version},
		{ID: presetSchemes[r.ImageSchemeWikiID].ID, Version: presetSchemes[r.ImageSchemeWikiID].Version},
		{ID: presetSchemes[r.ImageSchemeSceneID].ID, Version: presetSchemes[r.ImageSchemeSceneID].Version},
	}
	rev = setSelectionHTTP(true, allBindings, rev)

	// Verify recognition_config_changed MQTT outbox payload only carries {device_id, revision}
	// and never embeds scheme lists.
	t.Run("recognition_config_changed MQTT payload stays minimal", func(t *testing.T) {
		var payload string
		if err := db.Get(&payload, `SELECT payload FROM recognition_outbox WHERE device_id=? ORDER BY id DESC LIMIT 1`, devID); err != nil {
			t.Fatalf("query outbox: %v", err)
		}
		if len(payload) > 300 || strings.Contains(payload, "image-general") || strings.Contains(payload, "schemes") {
			t.Fatalf("unexpectedly large or polluted recognition_config_changed payload (%d bytes): %s", len(payload), payload)
		}
	})

	// Device calls POST /v1/recognition/device/negotiate so capabilities are persisted in DB,
	// and verifies negotiate returns full formats & schemes for meeting + image pipelines.
	t.Run("device negotiate returns full audio_asr_llm and image_batch_llm formats", func(t *testing.T) {
		negBody := `{"pipelines":["audio_asr_llm","image_batch_llm"],"audio_formats":[{"codec":"opus","container":"ogg","sample_rate_hz":16000,"channels":1},{"codec":"pcm_s16le","container":"wav","sample_rate_hz":16000,"channels":1}],"image_formats":[{"container":"jpeg"},{"container":"png"},{"container":"webp"}]}`
		w := doJSON(http.MethodPost, "/v1/recognition/device/negotiate", devAuth, negBody)
		if w.Code != http.StatusOK {
			t.Fatalf("negotiate status=%d body=%s", w.Code, w.Body.String())
		}
		var env struct {
			Code int                 `json:"code"`
			Data r.NegotiateResponse `json:"data"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &env); err != nil || env.Code != 200 {
			t.Fatalf("decode negotiate: err=%v body=%s", err, w.Body.String())
		}
		asrPipe := env.Data.Pipelines[r.PipelineAudioASRLLM]
		if !asrPipe.EffectiveEnabled || len(asrPipe.Schemes) != 1 || asrPipe.Preferred == nil || len(asrPipe.Accepted) != 2 {
			t.Fatalf("negotiate audio_asr_llm incomplete: %+v", asrPipe)
		}
		imgPipe := env.Data.Pipelines[r.PipelineImageBatchLLM]
		if !imgPipe.EffectiveEnabled || len(imgPipe.Schemes) != 3 || len(imgPipe.AcceptedImages) != 3 {
			t.Fatalf("negotiate image_batch_llm incomplete: %+v", imgPipe)
		}
	})

	t.Run("all preset image and meeting schemes enabled keeps device /config under 2048 bytes and audio_direct only", func(t *testing.T) {
		w := doJSON(http.MethodGet, "/v1/recognition/config", devAuth, "")
		if w.Code != http.StatusOK {
			t.Fatalf("GET /config status=%d body=%s", w.Code, w.Body.String())
		}
		rawBody := w.Body.Bytes()
		t.Logf("device /config (1 audio_direct + 1 meeting + 3 preset image, post-negotiate) size = %d bytes (limit %d)", len(rawBody), rcPolicyBytes)
		if len(rawBody) > rcPolicyBytes {
			t.Fatalf("device /config body %d bytes exceeds firmware RC_POLICY_BYTES=%d: %s", len(rawBody), rcPolicyBytes, rawBody)
		}

		var env struct {
			Code int     `json:"code"`
			Data r.State `json:"data"`
		}
		if err := json.Unmarshal(rawBody, &env); err != nil || env.Code != 200 {
			t.Fatalf("decode /config: err=%v body=%s", err, w.Body.String())
		}
		st := env.Data
		if len(st.Policy.Schemes) != 1 || st.Policy.Schemes[0].ID != direct1.ID {
			t.Fatalf("device policy.schemes must contain ONLY audio_direct, got: %+v", st.Policy.Schemes)
		}
		if len(st.Schemes) != 1 || st.Schemes[0].ID != direct1.ID || st.Schemes[0].EffectivePipeline() != r.PipelineAudioDirect {
			t.Fatalf("device top-level schemes must contain ONLY audio_direct, got: %+v", st.Schemes)
		}
		if !st.EffectiveEnabled || st.Limits.MaxFileBytes != 5<<20 || st.Limits.MaxAudioSeconds != 15 {
			t.Fatalf("device effective_enabled/upload_limits polluted: enabled=%v limits=%+v", st.EffectiveEnabled, st.Limits)
		}
		if st.Capabilities != nil {
			t.Fatalf("device /config must omit echoed capabilities to stay within 2048B budget: %+v", st.Capabilities)
		}
		if _, hasDirectPipe := st.Pipelines[r.PipelineAudioDirect]; hasDirectPipe {
			t.Fatalf("device /config should not duplicate audio_direct inside pipelines: %+v", st.Pipelines)
		}
		asrPipe, ok := st.Pipelines[r.PipelineAudioASRLLM]
		if !ok || !asrPipe.EffectiveEnabled || len(asrPipe.Schemes) != 1 || asrPipe.Schemes[0].SchemeID != meeting.ID || asrPipe.Preferred != nil || len(asrPipe.Accepted) != 0 {
			t.Fatalf("device pipelines.audio_asr_llm unexpected: %+v", asrPipe)
		}
		imgPipe, ok := st.Pipelines[r.PipelineImageBatchLLM]
		if !ok || !imgPipe.EffectiveEnabled || len(imgPipe.Schemes) != 3 || len(imgPipe.AcceptedImages) != 0 {
			t.Fatalf("device pipelines.image_batch_llm unexpected: %+v", imgPipe)
		}
	})

	// Verify scheme_count / quota calculation with monthly_limit=1:
	// with 1 audio_direct + 1 meeting + 3 image selected, used(0) + scheme_count(1) <= 1 MUST remain enabled.
	t.Run("monthly_limit=1 with 5 total schemes keeps audio_direct scheme_count=1 and effective_enabled=true", func(t *testing.T) {
		updated, err := adminSvc.Update(ctx, devID, true, 1, nil, nil, rev, meta)
		if err != nil {
			t.Fatalf("admin update monthly_limit=1: %v", err)
		}
		rev = updated.Policy.Revision
		w := doJSON(http.MethodGet, "/v1/recognition/config", devAuth, "")
		if w.Code != http.StatusOK || len(w.Body.Bytes()) > rcPolicyBytes {
			t.Fatalf("GET /config status=%d len=%d", w.Code, len(w.Body.Bytes()))
		}
		var env struct {
			Data r.State `json:"data"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &env); err != nil {
			t.Fatal(err)
		}
		if !env.Data.EffectiveEnabled || len(env.Data.Policy.Schemes) != 1 {
			t.Fatalf("expected effective_enabled=true and scheme_count=1, got enabled=%v schemes=%+v", env.Data.EffectiveEnabled, env.Data.Policy.Schemes)
		}
		// Restore monthly_limit=100.
		updated, err = adminSvc.Update(ctx, devID, true, 100, nil, nil, rev, meta)
		if err != nil {
			t.Fatalf("restore monthly_limit=100: %v", err)
		}
		rev = updated.Policy.Revision
	})

	// Two audio_direct schemes + 1 meeting + all 3 preset image schemes still fits under 2048 bytes.
	t.Run("2 audio_direct + 1 meeting + 3 preset image schemes stays under 2048 bytes", func(t *testing.T) {
		sixBindings := append([]r.Binding{{ID: direct1.ID, Version: direct1.Version}, {ID: direct2.ID, Version: direct2.Version}}, allBindings[1:]...)
		rev = setSelectionHTTP(true, sixBindings, rev)
		w := doJSON(http.MethodGet, "/v1/recognition/config", devAuth, "")
		if w.Code != http.StatusOK {
			t.Fatalf("GET /config status=%d body=%s", w.Code, w.Body.String())
		}
		rawBody := w.Body.Bytes()
		t.Logf("device /config (2 audio_direct + 1 meeting + 3 preset image) size = %d bytes (limit %d)", len(rawBody), rcPolicyBytes)
		if len(rawBody) > rcPolicyBytes {
			t.Fatalf("device /config body %d bytes exceeds RC_POLICY_BYTES=%d: %s", len(rawBody), rcPolicyBytes, rawBody)
		}
		var env struct {
			Data r.State `json:"data"`
		}
		if err := json.Unmarshal(rawBody, &env); err != nil {
			t.Fatal(err)
		}
		if len(env.Data.Policy.Schemes) != 2 || len(env.Data.Schemes) != 2 {
			t.Fatalf("expected 2 audio_direct schemes, got policy=%d schemes=%d", len(env.Data.Policy.Schemes), len(env.Data.Schemes))
		}
		if !env.Data.EffectiveEnabled || env.Data.Limits.MaxFileBytes != 4<<20 || env.Data.Limits.MaxAudioSeconds != 15 {
			t.Fatalf("unexpected limits for 2 audio_direct schemes: enabled=%v limits=%+v", env.Data.EffectiveEnabled, env.Data.Limits)
		}
	})

	// 0 audio_direct + 1 meeting + 3 preset image schemes: effective_enabled=false, policy.schemes=[], size <= 2048.
	t.Run("0 audio_direct + 1 meeting + 3 preset image keeps policy.schemes empty and effective_enabled=false", func(t *testing.T) {
		rev = setSelectionHTTP(true, allBindings[1:], rev)
		w := doJSON(http.MethodGet, "/v1/recognition/config", devAuth, "")
		if w.Code != http.StatusOK || len(w.Body.Bytes()) > rcPolicyBytes {
			t.Fatalf("GET /config status=%d len=%d", w.Code, len(w.Body.Bytes()))
		}
		var env struct {
			Data r.State `json:"data"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &env); err != nil {
			t.Fatal(err)
		}
		if env.Data.EffectiveEnabled || len(env.Data.Policy.Schemes) != 0 || len(env.Data.Schemes) != 0 {
			t.Fatalf("expected audio_direct disabled & empty, got enabled=%v policy=%+v schemes=%+v", env.Data.EffectiveEnabled, env.Data.Policy.Schemes, env.Data.Schemes)
		}
		if !env.Data.Pipelines[r.PipelineAudioASRLLM].EffectiveEnabled || !env.Data.Pipelines[r.PipelineImageBatchLLM].EffectiveEnabled {
			t.Fatalf("expected meeting and image pipelines enabled: %+v", env.Data.Pipelines)
		}
	})

	// Restore all 5 schemes (1 audio_direct + 1 meeting + 3 preset image) for user/admin and emergency-stop checks.
	rev = setSelectionHTTP(true, allBindings, rev)

	// (c) User-facing & Admin endpoints remain unchanged and return ALL scheme types,
	// full pipelines (including preferred/accepted/accepted_images), and capabilities.
	t.Run("user and admin endpoints continue to see all scheme types and full pipelines", func(t *testing.T) {
		w := doJSON(http.MethodGet, "/v1/recognition/devices/"+devID+"/config", ownerAuth, "")
		if w.Code != http.StatusOK {
			t.Fatalf("owner GET device config status=%d body=%s", w.Code, w.Body.String())
		}
		var ownerEnv struct {
			Code int     `json:"code"`
			Data r.State `json:"data"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &ownerEnv); err != nil || ownerEnv.Code != 200 {
			t.Fatalf("decode owner config: err=%v body=%s", err, w.Body.String())
		}
		st := ownerEnv.Data
		if len(st.Policy.Schemes) != 5 || len(st.Schemes) != 5 || !st.IsOwner {
			t.Fatalf("owner must see all 5 schemes: policy=%d schemes=%d isOwner=%v", len(st.Policy.Schemes), len(st.Schemes), st.IsOwner)
		}
		pipelinesSeen := map[string]int{}
		for _, sc := range st.Schemes {
			pipelinesSeen[sc.EffectivePipeline()]++
		}
		if pipelinesSeen[r.PipelineAudioDirect] != 1 || pipelinesSeen[r.PipelineAudioASRLLM] != 1 || pipelinesSeen[r.PipelineImageBatchLLM] != 3 {
			t.Fatalf("owner schemes pipeline breakdown unexpected: %+v", pipelinesSeen)
		}
		if st.Capabilities == nil || len(st.Capabilities.Pipelines) != 2 {
			t.Fatalf("owner must still see device capabilities: %+v", st.Capabilities)
		}
		if st.Pipelines[r.PipelineAudioDirect].Limits == nil || st.Pipelines[r.PipelineAudioASRLLM].Preferred == nil || len(st.Pipelines[r.PipelineAudioASRLLM].Accepted) != 2 || len(st.Pipelines[r.PipelineImageBatchLLM].AcceptedImages) != 3 {
			t.Fatalf("owner pipelines missing full details: %+v", st.Pipelines)
		}

		// User catalog /v1/recognition/types returns all enabled pipelines.
		wTypes := doJSON(http.MethodGet, "/v1/recognition/types", ownerAuth, "")
		if wTypes.Code != http.StatusOK {
			t.Fatalf("GET /types status=%d body=%s", wTypes.Code, wTypes.Body.String())
		}
		var typesEnv struct {
			Code int        `json:"code"`
			Data []r.Scheme `json:"data"`
		}
		if err := json.Unmarshal(wTypes.Body.Bytes(), &typesEnv); err != nil || typesEnv.Code != 200 {
			t.Fatalf("decode /types: err=%v body=%s", err, wTypes.Body.String())
		}
		typePipelines := map[string]int{}
		for _, sc := range typesEnv.Data {
			typePipelines[sc.EffectivePipeline()]++
			if sc.EffectivePipeline() != r.PipelineAudioDirect && sc.OwnerOnly {
				t.Fatalf("guest catalog hides %s", sc.ID)
			}
		}
		if typePipelines[r.PipelineAudioDirect] < 1 || typePipelines[r.PipelineAudioASRLLM] < 1 || typePipelines[r.PipelineImageBatchLLM] < 3 {
			t.Fatalf("GET /types missing pipeline types: %+v", typePipelines)
		}

		// The catalog and guest config must allow meeting notes and all preset image types.
		wGuest := doJSON(http.MethodGet, "/v1/recognition/devices/"+devID+"/config", guestAuth, "")
		if wGuest.Code != http.StatusOK {
			t.Fatalf("guest GET device config status=%d body=%s", wGuest.Code, wGuest.Body.String())
		}
		var guestEnv struct {
			Data r.State `json:"data"`
		}
		if err := json.Unmarshal(wGuest.Body.Bytes(), &guestEnv); err != nil {
			t.Fatal(err)
		}
		expectedGuestIDs := map[string]bool{}
		for _, sc := range st.Schemes {
			if !sc.OwnerOnly {
				expectedGuestIDs[sc.ID] = true
			}
		}
		gotGuestIDs := map[string]bool{}
		for _, sc := range guestEnv.Data.Schemes {
			gotGuestIDs[sc.ID] = true
		}
		if guestEnv.Data.IsOwner || len(guestEnv.Data.Policy.Schemes) != len(expectedGuestIDs) || !reflect.DeepEqual(gotGuestIDs, expectedGuestIDs) || !gotGuestIDs[direct1.ID] ||
			!gotGuestIDs[meeting.ID] || len(gotGuestIDs) != 5 ||
			len(guestEnv.Data.Pipelines[r.PipelineImageBatchLLM].Schemes) != 3 ||
			len(guestEnv.Data.Pipelines[r.PipelineAudioASRLLM].Schemes) != 1 {
			t.Fatalf("guest config unexpected: isOwner=%v got=%+v want=%+v", guestEnv.Data.IsOwner, gotGuestIDs, expectedGuestIDs)
		}

		// Admin State still sees all 5 schemes, full pipelines, and capabilities.
		adminSt, err := adminSvc.State(ctx, devID)
		if err != nil {
			t.Fatalf("admin State: %v", err)
		}
		if len(adminSt.Policy.Schemes) != 5 || len(adminSt.Schemes) != 5 || adminSt.Capabilities == nil || len(adminSt.Pipelines[r.PipelineImageBatchLLM].AcceptedImages) != 3 {
			t.Fatalf("admin State unexpected: policy=%d schemes=%d caps=%+v pipes=%+v", len(adminSt.Policy.Schemes), len(adminSt.Schemes), adminSt.Capabilities, adminSt.Pipelines)
		}
	})

	// Disabling an image_batch_llm scheme (emergency stop) must NOT reject legacy audio_direct uploads!
	t.Run("disabling image scheme does not break legacy audio_direct submit", func(t *testing.T) {
		gen := presetSchemes[r.ImageSchemeGeneralID]
		gen.Enabled = false
		gen, err = adminSvc.SaveScheme(ctx, gen, "status", gen.Revision, meta)
		if err != nil {
			t.Fatalf("disable image-general: %v", err)
		}
		presetSchemes[r.ImageSchemeGeneralID] = gen

		var body bytes.Buffer
		fw := multipart.NewWriter(&body)
		for k, val := range map[string]string{
			"request_id":      "compat-direct-after-img-disable",
			"config_revision": strconv.FormatInt(rev, 10),
			"media_type":      "audio",
			"audio_format":    "wav",
		} {
			_ = fw.WriteField(k, val)
		}
		part, _ := fw.CreateFormFile("files", "sound.wav")
		_, _ = part.Write(recWAV(2))
		_ = fw.Close()

		req := httptest.NewRequest(http.MethodPost, "/v1/recognition/requests", &body)
		req.Header.Set("Content-Type", fw.FormDataContentType())
		req.Header.Set("Authorization", devAuth)
		w := httptest.NewRecorder()
		engine.ServeHTTP(w, req)
		if w.Code != http.StatusAccepted {
			t.Fatalf("legacy audio_direct submit failed after disabling image scheme: status=%d body=%s", w.Code, w.Body.String())
		}
	})
}
