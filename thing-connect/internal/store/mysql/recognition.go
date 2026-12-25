package mysql

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"sync/atomic"
	"time"

	"github.com/jmoiron/sqlx"

	r "thing-connect/internal/recognition"
)

type RecognitionStore struct {
	outcomes outcomeCounts
	db       *sqlx.DB
	alarm    atomic.Int64
	source   atomic.Pointer[sourcePolicy]
}

func NewRecognitionStore(db *sqlx.DB) *RecognitionStore { return &RecognitionStore{db: db} }

func recID() string {
	var b [16]byte
	if _, e := rand.Read(b[:]); e != nil {
		panic(e)
	}
	return hex.EncodeToString(b[:])
}

func recJSON(v any) string { b, _ := json.Marshal(v); return string(b) }

func asUTC(t time.Time) time.Time {
	if t.IsZero() {
		return t
	}
	return time.Date(t.Year(), t.Month(), t.Day(), t.Hour(), t.Minute(), t.Second(), t.Nanosecond(), time.UTC)
}

func asUTCPtr(t *time.Time) *time.Time {
	if t == nil {
		return nil
	}
	u := asUTC(*t)
	return &u
}

func normalizeMediaUTC(m *r.MediaRecord) {
	m.ExpiresAt = asUTCPtr(m.ExpiresAt)
	m.PurgedAt = asUTCPtr(m.PurgedAt)
	m.CreatedAt = asUTC(m.CreatedAt)
}

// recDeviceAccess locks device_bind and verifies actor access, returning
// (bindID, ownerUserID, isOwner, err). Device actors are treated as owner for
// their own current binding; shared guests have isOwner=false.
func recDeviceAccess(ctx context.Context, tx *sqlx.Tx, a r.Actor, id string) (string, int64, bool, error) {
	var v struct {
		ID   string `db:"id"`
		User int64  `db:"user_id"`
	}
	e := tx.GetContext(ctx, &v, `SELECT CONCAT(id,':',binding_revision) AS id,user_id FROM device_bind WHERE device_id=? FOR UPDATE`, id)
	if errors.Is(e, sql.ErrNoRows) {
		if a.DeviceID == id && id != "" {
			return "", 0, false, r.ErrUnbound
		}
		return "", 0, false, r.ErrForbidden
	}
	if e != nil {
		return "", 0, false, e
	}
	if v.User <= 0 && a.DeviceID == id && id != "" {
		return "", 0, false, r.ErrUnbound
	}
	if v.User <= 0 || a.DeviceID != "" && a.DeviceID != id {
		return "", 0, false, r.ErrForbidden
	}
	isOwner := true
	if a.DeviceID == "" && a.UserID != v.User {
		allowed, err := lockDeviceShare(ctx, tx, id, a.UserID)
		if err != nil {
			return "", 0, false, err
		}
		if !allowed {
			return "", 0, false, r.ErrForbidden
		}
		isOwner = false
	}
	return v.ID, v.User, isOwner, nil
}

func recPolicyAndCaps(ctx context.Context, tx *sqlx.Tx, id string, bind string) (r.Policy, *r.DeviceCapabilities, error) {
	p := r.DefaultPolicy()
	var row struct {
		Bind         string         `db:"bind_id"`
		JSON         string         `db:"policy"`
		Capabilities sql.NullString `db:"capabilities"`
	}
	e := tx.GetContext(ctx, &row, `SELECT bind_id,policy,capabilities FROM recognition_device WHERE device_id=? FOR UPDATE`, id)
	if e == nil && row.Bind == bind {
		if e = json.Unmarshal([]byte(row.JSON), &p); e != nil {
			return p, nil, e
		}
		var caps *r.DeviceCapabilities
		if row.Capabilities.Valid && row.Capabilities.String != "" && row.Capabilities.String != "null" {
			var parsed r.DeviceCapabilities
			if json.Unmarshal([]byte(row.Capabilities.String), &parsed) == nil {
				caps = &parsed
			}
		}
		return p, caps, nil
	}
	if e != nil && !errors.Is(e, sql.ErrNoRows) {
		return p, nil, e
	}
	// New binding resets device policy and negotiated capabilities cleanly.
	_, e = tx.ExecContext(ctx, `INSERT INTO recognition_device(device_id,bind_id,policy,capabilities) VALUES(?,?,?,NULL) ON DUPLICATE KEY UPDATE bind_id=VALUES(bind_id),policy=VALUES(policy),capabilities=NULL`, id, bind, recJSON(p))
	return p, nil, e
}

func recPolicy(ctx context.Context, tx *sqlx.Tx, id string, bind string) (r.Policy, error) {
	p, _, err := recPolicyAndCaps(ctx, tx, id, bind)
	return p, err
}

func recSchemes(ctx context.Context, tx *sqlx.Tx, b []r.Binding, strict bool) ([]r.Scheme, error) {
	out := []r.Scheme{}
	for _, v := range b {
		var row struct {
			Raw     string `db:"snapshot"`
			Enabled bool   `db:"enabled"`
		}
		e := tx.GetContext(ctx, &row, `SELECT v.snapshot,s.enabled FROM recognition_scheme_version v JOIN recognition_scheme s ON s.id=v.scheme_id WHERE v.scheme_id=? AND v.version=? FOR SHARE`, v.ID, v.Version)
		if errors.Is(e, sql.ErrNoRows) {
			return nil, r.ErrConflict
		}
		if e != nil {
			return nil, e
		}
		var scheme r.Scheme
		if e = json.Unmarshal([]byte(row.Raw), &scheme); e != nil {
			return nil, e
		}
		if strict && !row.Enabled {
			return nil, r.ErrConflict
		}
		scheme = scheme.Normalize()
		scheme.Enabled = row.Enabled
		out = append(out, scheme)
	}
	return out, nil
}

// recLatestSchemes resolves each bound scheme_id to its latest published
// snapshot (recognition_scheme.version) so newly published admin changes take
// effect automatically for devices already bound to the scheme.
func recLatestSchemes(ctx context.Context, tx *sqlx.Tx, b []r.Binding, strict bool) ([]r.Scheme, error) {
	out := []r.Scheme{}
	for _, v := range b {
		var row struct {
			Raw     string `db:"snapshot"`
			Enabled bool   `db:"enabled"`
		}
		e := tx.GetContext(ctx, &row, `SELECT v.snapshot,s.enabled FROM recognition_scheme s JOIN recognition_scheme_version v ON v.scheme_id=s.id AND v.version=s.version WHERE s.id=? FOR SHARE`, v.ID)
		if errors.Is(e, sql.ErrNoRows) {
			return nil, r.ErrConflict
		}
		if e != nil {
			return nil, e
		}
		var scheme r.Scheme
		if e = json.Unmarshal([]byte(row.Raw), &scheme); e != nil {
			return nil, e
		}
		if strict && !row.Enabled {
			return nil, r.ErrConflict
		}
		scheme = scheme.Normalize()
		scheme.Enabled = row.Enabled
		out = append(out, scheme)
	}
	return out, nil
}

func recUsage(ctx context.Context, tx *sqlx.Tx, id string) (r.Usage, error) {
	u := r.Usage{Month: time.Now().UTC().Format("2006-01")}
	var agg struct {
		Used         int64 `db:"used"`
		AudioSeconds int64 `db:"audio_seconds"`
		Images       int64 `db:"images"`
	}
	e := tx.GetContext(ctx, &agg, `SELECT COALESCE(SUM(units),0) AS used, COALESCE(SUM(CASE WHEN pipeline='audio_asr_llm' THEN CEIL(duration_ms/1000) ELSE 0 END),0) AS audio_seconds, COALESCE(SUM(CASE WHEN pipeline='image_batch_llm' THEN media_count ELSE 0 END),0) AS images FROM recognition_task WHERE device_id=? AND month=? AND charged=TRUE`, id, u.Month)
	if e != nil {
		return u, e
	}
	u.Used = agg.Used
	u.AudioSeconds = agg.AudioSeconds
	u.ImageCount = agg.Images

	var rows []struct {
		Usage sql.NullString `db:"usage_json"`
		Stage string         `db:"stage"`
	}
	e = tx.SelectContext(ctx, &rows, `SELECT c.usage_json,c.stage FROM recognition_call c JOIN recognition_task t ON t.id=c.task_id WHERE t.device_id=? AND t.month=?`, id, u.Month)
	for _, v := range rows {
		var usage r.CallUsage
		if !v.Usage.Valid || json.Unmarshal([]byte(v.Usage.String), &usage) != nil {
			u.Unknown++
			continue
		}
		switch v.Stage {
		case "analysis":
			if usage.Input == nil || usage.Output == nil {
				u.Unknown++
			}
			if usage.Input != nil {
				u.InputTokens += *usage.Input
			}
			if usage.Output != nil {
				u.OutputTokens += *usage.Output
			}
		case "summary":
			u.SummaryCalls++
			if usage.Input == nil || usage.Output == nil {
				u.Unknown++
			}
			if usage.Input != nil {
				u.InputTokens += *usage.Input
			}
			if usage.Output != nil {
				u.OutputTokens += *usage.Output
			}
		case "tts":
			if usage.Characters == nil {
				u.Unknown++
			} else {
				u.TTSCharacters += *usage.Characters
			}
		case "asr":
			u.ASRCalls++
		case r.StageVision, r.StageVisionRepair:
			if v.Stage == r.StageVision {
				u.VisionCalls++
			}
			if usage.Input == nil || usage.Output == nil {
				u.Unknown++
			}
			if usage.Input != nil {
				u.InputTokens += *usage.Input
			}
			if usage.Output != nil {
				u.OutputTokens += *usage.Output
			}
		}
	}
	return u, e
}

func recState(ctx context.Context, tx *sqlx.Tx, id string, bind string, isOwner bool, isDevice bool) (r.State, error) {
	p, caps, e := recPolicyAndCaps(ctx, tx, id, bind)
	if e != nil {
		return r.State{}, e
	}
	v := r.State{
		Policy:  p,
		Limits:  r.Limits{MaxFileBytes: r.DefaultDirectMaxBytes, MaxAudioSeconds: r.DefaultDirectMaxSeconds},
		Schemes: []r.Scheme{},
		IsOwner: isOwner,
	}
	if !isDevice {
		v.Capabilities = caps
	}
	schemes, e := recLatestSchemes(ctx, tx, p.Schemes, false)
	if e != nil && !errors.Is(e, r.ErrConflict) {
		return v, e
	}
	schemesValid := e == nil

	var directSchemes []r.Scheme
	var asrSchemes []r.Scheme
	var imageSchemes []r.Scheme
	visibleBindings := make([]r.Binding, 0, len(p.Schemes))
	directBindings := make([]r.Binding, 0, len(p.Schemes))
	for _, x := range schemes {
		if !isOwner && !x.GuestSelectable() {
			continue
		}
		if !isDevice {
			v.Schemes = append(v.Schemes, r.UserScheme(x))
			visibleBindings = append(visibleBindings, r.Binding{ID: x.ID, Version: x.Version})
		}
		switch x.EffectivePipeline() {
		case r.PipelineAudioDirect:
			directSchemes = append(directSchemes, x)
			if isDevice {
				v.Schemes = append(v.Schemes, r.PublicScheme(x))
				directBindings = append(directBindings, r.Binding{ID: x.ID, Version: x.Version})
			}
		case r.PipelineAudioASRLLM:
			asrSchemes = append(asrSchemes, x)
		case r.PipelineImageBatchLLM:
			imageSchemes = append(imageSchemes, x)
		}
	}
	// Legacy firmware (e.g. xiaotai-esp32) enforces a 2048-byte HTTP body cap on
	// GET /v1/recognition/config and counts policy.schemes as audio_direct units
	// per upload. Keep device top-level policy.schemes and schemes strictly
	// scoped to audio_direct; new pipelines are exposed via compact pipelines.*
	// summaries and negotiated in full via POST /v1/recognition/device/negotiate.
	if isDevice {
		v.Policy.Schemes = directBindings
	} else if schemesValid || !isOwner {
		v.Policy.Schemes = visibleBindings
	}

	// Backward-compatibility invariant: top-level upload_limits and effective_enabled
	// strictly aggregate ONLY audio_direct schemes so enabling 24 MiB / unlimited-duration
	// meeting notes or image schemes never breaks legacy sound-detection firmware.
	directEnabled := schemesValid && p.Enabled && p.Allowed && len(directSchemes) > 0
	for _, x := range directSchemes {
		if !x.Enabled {
			directEnabled = false
		}
		if x.Limits.MaxFileBytes > 0 && x.Limits.MaxFileBytes < v.Limits.MaxFileBytes {
			v.Limits.MaxFileBytes = x.Limits.MaxFileBytes
		}
		if x.Limits.MaxAudioSeconds > 0 && x.Limits.MaxAudioSeconds < v.Limits.MaxAudioSeconds {
			v.Limits.MaxAudioSeconds = x.Limits.MaxAudioSeconds
		}
	}

	v.Usage, e = recUsage(ctx, tx, id)
	if e != nil {
		return v, e
	}
	v.EffectiveEnabled = directEnabled && v.Usage.Used+int64(len(directSchemes)) <= p.MonthlyLimit

	// Build unified per-pipeline summary. For device /config requests, omit
	// redundant audio_direct metadata, unselected pipelines, and verbose format
	// negotiation arrays (returned by POST /v1/recognition/device/negotiate) so
	// the full HTTP response stays comfortably within legacy firmware's 2048-byte cap.
	pipelines := map[string]r.PipelineState{}
	if !isDevice {
		directRefs := make([]r.NegotiateSchemeRef, 0, len(directSchemes))
		for _, x := range directSchemes {
			directRefs = append(directRefs, r.NegotiateSchemeRef{SchemeID: x.ID, SchemeVersion: x.Version, Name: x.Name})
		}
		directLimitsCopy := v.Limits
		pipelines[r.PipelineAudioDirect] = r.PipelineState{
			EffectiveEnabled: v.EffectiveEnabled,
			Schemes:          directRefs,
			Limits:           &directLimitsCopy,
		}
	}

	if !isDevice || len(asrSchemes) > 0 {
		asrEnabled := schemesValid && p.Enabled && p.Allowed && len(asrSchemes) > 0 && v.Usage.Used+1 <= p.MonthlyLimit && v.Usage.AudioSeconds < p.MonthlyAudioSeconds
		asrRefs := make([]r.NegotiateSchemeRef, 0, len(asrSchemes))
		for _, x := range asrSchemes {
			if !x.Enabled {
				asrEnabled = false
			}
			asrRefs = append(asrRefs, r.NegotiateSchemeRef{SchemeID: x.ID, SchemeVersion: x.Version, Name: x.Name})
		}
		ps := r.PipelineState{
			EffectiveEnabled: asrEnabled,
			Schemes:          asrRefs,
		}
		if !isDevice {
			ps.Preferred, ps.Accepted = negotiateAudioFormats(asrSchemes, caps)
		}
		pipelines[r.PipelineAudioASRLLM] = ps
	}
	if !isDevice || len(imageSchemes) > 0 {
		imageEnabled := schemesValid && p.Enabled && p.Allowed && len(imageSchemes) > 0 &&
			v.Usage.Used+1 <= p.MonthlyLimit && v.Usage.ImageCount < p.MonthlyImageLimit
		imageRefs := make([]r.NegotiateSchemeRef, 0, len(imageSchemes))
		for _, x := range imageSchemes {
			if !x.Enabled {
				imageEnabled = false
			}
			imageRefs = append(imageRefs, r.NegotiateSchemeRef{SchemeID: x.ID, SchemeVersion: x.Version, Name: x.Name})
		}
		acceptedImages := negotiateImageFormats(imageSchemes, caps)
		ps := r.PipelineState{
			EffectiveEnabled: imageEnabled && len(acceptedImages) > 0,
			Schemes:          imageRefs,
		}
		if !isDevice {
			ps.AcceptedImages = acceptedImages
		}
		pipelines[r.PipelineImageBatchLLM] = ps
	}
	if len(pipelines) > 0 {
		v.Pipelines = pipelines
	}
	return v, nil
}

func (s *RecognitionStore) State(c context.Context, a r.Actor, id string) (r.State, error) {
	tx, e := s.db.BeginTxx(c, nil)
	if e != nil {
		return r.State{}, e
	}
	defer tx.Rollback()
	b, _, isOwner, e := recDeviceAccess(c, tx, a, id)
	if e != nil {
		return r.State{}, e
	}
	v, e := recState(c, tx, id, b, isOwner, a.DeviceID != "")
	if e != nil {
		return v, e
	}
	return v, tx.Commit()
}

func recEvent(c context.Context, tx *sqlx.Tx, id string, bind string, kind string, data any) error {
	body := map[string]any{"type": kind, "channel": "recognition", "event_id": recID(), "payload": map[string]any{"code": 200, "msg": "ok", "data": data}}
	_, e := tx.ExecContext(c, `INSERT INTO recognition_outbox(device_id,bind_id,payload,next_at) VALUES(?,?,?,UTC_TIMESTAMP(6))`, id, bind, recJSON(body))
	return e
}

// Preserve hidden sound settings, including the device-wide switch. A guest
// turning off the last shared scheme must not switch off a private one.
func guestSelection(on bool, chosen, latest []r.Scheme, wasOn bool, existing []r.Scheme) (bool, []r.Binding, error) {
	selected := make([]r.Binding, 0, len(chosen))
	for i, sc := range chosen {
		if !sc.GuestSelectable() || !latest[i].GuestSelectable() {
			return false, nil, r.ErrForbidden
		}
		if on {
			selected = append(selected, r.Binding{ID: sc.ID, Version: sc.Version})
		}
	}
	for _, sc := range existing {
		if !sc.GuestSelectable() {
			if !wasOn && on {
				// A disabled private scheme cannot be enabled by a shared user.
				return false, nil, r.ErrForbidden
			}
			selected = append(selected, r.Binding{ID: sc.ID, Version: sc.Version})
			on = wasOn
		}
	}
	if len(selected) > r.MaxTypes {
		return false, nil, r.ErrInvalid
	}
	return on, selected, nil
}

func (s *RecognitionStore) SetSelection(c context.Context, a r.Actor, id string, on bool, b []r.Binding, rev int64) (r.State, error) {
	tx, e := s.db.BeginTxx(c, nil)
	if e != nil {
		return r.State{}, e
	}
	defer tx.Rollback()
	bind, _, isOwner, e := recDeviceAccess(c, tx, a, id)
	if e != nil {
		return r.State{}, e
	}
	p, e := recPolicy(c, tx, id, bind)
	if e != nil {
		return r.State{}, e
	}
	if p.Revision != rev {
		return r.State{}, r.ErrConflict
	}
	chosen, e := recSchemes(c, tx, b, on)
	if e != nil {
		return r.State{}, e
	}
	if !isOwner {
		// Uploads resolve the latest published scheme, even if the caller saw
		// an older version when opening the page.
		latest, err := recLatestSchemes(c, tx, b, on)
		if err != nil {
			return r.State{}, err
		}
		existing, err := recLatestSchemes(c, tx, p.Schemes, false)
		if err != nil {
			return r.State{}, err
		}
		on, b, err = guestSelection(on, chosen, latest, p.Enabled, existing)
		if err != nil {
			return r.State{}, err
		}
	}
	p.Enabled = on
	p.Schemes = b
	if p.Schemes == nil {
		p.Schemes = []r.Binding{}
	}
	p.Revision++
	if _, e = tx.ExecContext(c, `UPDATE recognition_device SET policy=? WHERE device_id=?`, recJSON(p), id); e != nil {
		return r.State{}, e
	}
	if e = recEvent(c, tx, id, bind, "recognition_config_changed", map[string]any{"device_id": id, "revision": p.Revision}); e != nil {
		return r.State{}, e
	}
	v, e := recState(c, tx, id, bind, isOwner, false)
	if e != nil {
		return v, e
	}
	return v, tx.Commit()
}

func (s *RecognitionStore) Types(c context.Context) ([]r.Scheme, error) {
	var raws []string
	e := s.db.SelectContext(c, &raws, `SELECT v.snapshot FROM recognition_scheme s JOIN recognition_scheme_version v ON v.scheme_id=s.id AND v.version=s.version WHERE s.enabled=TRUE ORDER BY s.id LIMIT 200`)
	out := []r.Scheme{}
	for _, raw := range raws {
		var v r.Scheme
		if e = json.Unmarshal([]byte(raw), &v); e != nil {
			return nil, e
		}
		out = append(out, v.Normalize())
	}
	return out, e
}

type recSnapshot = r.Snapshot
type recRow struct {
	ID             int64          `db:"id"`
	PublicID       sql.NullString `db:"public_id"`
	DeviceID       string         `db:"device_id"`
	Bind           string         `db:"bind_id"`
	Pipeline       string         `db:"pipeline"`
	Fingerprint    string         `db:"fingerprint"`
	ConfigRevision int64          `db:"config_revision"`
	Status         string         `db:"status"`
	Snapshot       string         `db:"snapshot"`
	Lease          string         `db:"lease"`
	ExternalTaskID string         `db:"external_task_id"`
	Attempts       int            `db:"attempts"`
	Media          []byte         `db:"media"`
	CreatedAt      time.Time      `db:"created_at"`
}

func recDecode(row recRow) (recSnapshot, error) {
	var v recSnapshot
	e := json.Unmarshal([]byte(row.Snapshot), &v)
	if e == nil && row.PublicID.Valid && v.Task.PublicID == "" {
		v.Task.PublicID = row.PublicID.String
	}
	return v, e
}

func (s *RecognitionStore) Submit(c context.Context, a r.Actor, id string, req r.Request, hash string) (r.Task, bool, error) {
	return s.SubmitDirectWithMedia(c, a, id, req, hash, nil)
}

// SubmitDirectWithMedia atomically submits an audio_direct task. When media is
// non-nil, source audio lives in private OSS (recognition_media) and
// recognition_task.media is stored as NULL; otherwise legacy BLOB fallback is used.
func (s *RecognitionStore) SubmitDirectWithMedia(c context.Context, a r.Actor, id string, req r.Request, hash string, media *r.MediaRecord) (r.Task, bool, error) {
	tx, e := s.db.BeginTxx(c, nil)
	if e != nil {
		return r.Task{}, false, e
	}
	defer tx.Rollback()
	bind, ownerUserID, _, e := recDeviceAccess(c, tx, a, id)
	if e != nil {
		return r.Task{}, false, e
	}
	p, e := recPolicy(c, tx, id, bind)
	if e != nil {
		return r.Task{}, false, e
	}
	var row recRow
	e = tx.GetContext(c, &row, `SELECT id,public_id,bind_id,fingerprint,config_revision,snapshot FROM recognition_task WHERE device_id=? AND request_id=?`, id, req.ID)
	if e == nil {
		if row.Bind != bind || row.Fingerprint != hash || row.ConfigRevision != req.Revision {
			return r.Task{}, false, r.ErrConflict
		}
		v, e := recDecode(row)
		return v.PublicTask(), false, e
	}
	if !errors.Is(e, sql.ErrNoRows) {
		return r.Task{}, false, e
	}
	if req.RejectNew {
		return r.Task{}, false, r.ErrUnavailable
	}
	if e = r.ValidatePolicy(p, req.Revision); e != nil {
		return r.Task{}, false, e
	}
	allSchemes, e := recLatestSchemes(c, tx, p.Schemes, false)
	if e != nil {
		return r.Task{}, false, e
	}
	// Legacy POST /v1/recognition/requests (no scheme_id) executes ONLY selected
	// audio_direct schemes; disabling an audio_asr_llm or image_batch_llm scheme
	// must not reject legacy sound-detection uploads.
	var directSchemes []r.Scheme
	for _, sc := range allSchemes {
		if sc.EffectivePipeline() == r.PipelineAudioDirect {
			if !sc.Enabled {
				return r.Task{}, false, r.ErrConflict
			}
			directSchemes = append(directSchemes, sc)
		}
	}
	u, e := recUsage(c, tx, id)
	if e != nil {
		return r.Task{}, false, e
	}
	now := time.Now().UTC()
	v, e := r.NewSnapshot(id, req, p, directSchemes, u, now)
	if e != nil {
		return r.Task{}, false, e
	}
	publicID := recID()
	v.Task.PublicID = publicID

	maxMediaDays := 0
	maxResultDays := 0
	hasFiniteResult := false
	for _, sc := range directSchemes {
		ret := sc.EffectiveRetention()
		if ret.MediaDays > maxMediaDays {
			maxMediaDays = ret.MediaDays
		}
		if ret.ResultDays > 0 {
			hasFiniteResult = true
			if ret.ResultDays > maxResultDays {
				maxResultDays = ret.ResultDays
			}
		}
	}
	// Without OSS, audio_direct with media_days > 0 must not write long-lived BLOBs to MySQL.
	if media == nil && maxMediaDays > 0 {
		return r.Task{}, false, r.ErrStorageDisabled
	}
	var resultExpires any
	if hasFiniteResult && maxResultDays > 0 {
		t := now.Add(time.Duration(maxResultDays) * 24 * time.Hour)
		v.Task.ResultExpiresAt = &t
		resultExpires = utcStamp(t)
	}
	var blob any
	if media == nil {
		blob = req.Data
	}
	res, e := tx.ExecContext(c, `INSERT INTO recognition_task(public_id,device_id,user_id,request_id,bind_id,pipeline,primary_scheme_id,media_type,media_count,file_bytes,duration_ms,fingerprint,config_revision,month,units,charged,status,snapshot,media,next_at,result_expires_at,created_at) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,TRUE,'queued',?,?,UTC_TIMESTAMP(6),?,?)`,
		publicID, id, ownerUserID, req.ID, bind, r.PipelineAudioDirect, v.Task.PrimarySchemeID, "audio", 1, v.Task.FileBytes, v.Task.DurationMS, hash, req.Revision, u.Month, len(directSchemes), recJSON(v), blob, resultExpires, utcStamp(v.Task.CreatedAt))
	if e != nil {
		return r.Task{}, false, e
	}
	if media != nil {
		taskID, err := res.LastInsertId()
		if err != nil {
			return r.Task{}, false, err
		}
		expiresAt := now
		if maxMediaDays > 0 {
			expiresAt = now.Add(time.Duration(maxMediaDays) * 24 * time.Hour)
		}
		if _, err := tx.ExecContext(c, `INSERT INTO recognition_media(task_id,role,item_id,seq,media_type,container,codec,mime_type,storage_scope,object_key,file_bytes,sha256,duration_ms,width,height,expires_at,created_at) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,0,0,?,?)`,
			taskID, r.MediaRoleSource, "", 1, "audio", media.Container, media.Codec, media.MimeType, media.StorageScope, media.ObjectKey, media.FileBytes, media.SHA256, media.DurationMS, utcStamp(expiresAt), utcStamp(now)); err != nil {
			return r.Task{}, false, err
		}
	}
	return v.Task, true, tx.Commit()
}

// User and legacy request paths must authorize the same records before
// pagination. Existing shared records keep their visibility. Meeting notes
// and private images become visible only from the current share claim onward.
// A grant without a claim time never unlocks previously private content.
const visibleRecognitionTask = ` FROM recognition_task t
  JOIN device_bind d ON d.device_id=t.device_id AND CONCAT(d.id,':',d.binding_revision)=t.bind_id AND d.user_id>0
  WHERE t.status NOT IN ('uploading','discarded')
    AND (t.result_expires_at IS NULL OR t.result_expires_at>UTC_TIMESTAMP(6))
    AND (d.user_id=? OR EXISTS (
        SELECT 1 FROM device_shares s
        JOIN users owner ON owner.id=s.owner_id AND owner.status=1
        JOIN users recipient ON recipient.id=s.claimed_by AND recipient.status=1
        WHERE ` + currentShareBinding + ` AND s.claimed_by=? AND (
            (t.pipeline IN ('audio_asr_llm','image_batch_llm') AND t.created_at>=s.claimed_at)
            OR (t.pipeline<>'audio_asr_llm' AND NOT EXISTS (
                SELECT 1 FROM JSON_TABLE(t.snapshot,'$.schemes[*]' COLUMNS(oo BOOLEAN PATH '$.owner_only')) jt WHERE jt.oo=TRUE
            ))
        )
    ))`

func (s *RecognitionStore) owned(c context.Context, a r.Actor, id, rid string) (recRow, recSnapshot, error) {
	tx, e := s.db.BeginTxx(c, nil)
	if e != nil {
		return recRow{}, recSnapshot{}, e
	}
	defer tx.Rollback()
	bind, owner, _, e := recDeviceAccess(c, tx, a, id)
	if e != nil {
		return recRow{}, recSnapshot{}, e
	}
	var row recRow
	user := a.UserID
	if a.DeviceID != "" {
		user = owner
	}
	e = tx.GetContext(c, &row, `SELECT t.id,t.public_id,t.bind_id,t.pipeline,t.fingerprint,t.config_revision,t.status,t.snapshot`+
		visibleRecognitionTask+` AND t.device_id=? AND t.request_id=? AND t.bind_id=?`, user, user, id, rid, bind)
	if errors.Is(e, sql.ErrNoRows) {
		e = r.ErrNotFound
	}
	if e != nil {
		return row, recSnapshot{}, e
	}
	v, e := recDecode(row)
	if e != nil {
		return row, recSnapshot{}, e
	}
	return row, v, nil
}

func (s *RecognitionStore) Get(c context.Context, a r.Actor, id, rid string) (r.Task, error) {
	_, v, e := s.owned(c, a, id, rid)
	if e != nil {
		return r.Task{}, e
	}
	return v.PublicTask(), nil
}

func (s *RecognitionStore) Audio(c context.Context, a r.Actor, id, rid, item string) ([]byte, error) {
	_, legacy, err := s.AudioMedia(c, a, id, rid, item)
	return legacy, err
}

// AudioMedia returns the OSS recognition_media row for TTS audio if stored in
// OSS, or falls back to legacy recognition_audio BLOB bytes.
func (s *RecognitionStore) AudioMedia(c context.Context, a r.Actor, id, rid, item string) (*r.MediaRecord, []byte, error) {
	row, v, e := s.owned(c, a, id, rid)
	if e != nil {
		return nil, nil, e
	}
	ready := false
	for _, x := range v.Task.Results {
		if x.ID == item && x.Speech.Status == "ready" {
			ready = true
		}
	}
	if !ready {
		return nil, nil, r.ErrNotFound
	}
	var m r.MediaRecord
	err := s.db.GetContext(c, &m, `SELECT m.id,m.task_id,m.role,m.item_id,m.seq,m.media_type,m.container,m.codec,m.mime_type,m.storage_scope,m.object_key,m.file_bytes,m.sha256,m.duration_ms,m.width,m.height,m.expires_at,m.purged_at,m.created_at FROM recognition_media m JOIN recognition_task t ON t.id=m.task_id JOIN device_bind d ON CONCAT(d.id,':',d.binding_revision)=t.bind_id AND d.device_id=t.device_id WHERE m.task_id=? AND m.role=? AND m.item_id=? AND m.purged_at IS NULL AND m.object_key<>'' LIMIT 1`, row.ID, r.MediaRoleTTSAudio, item)
	if err == nil {
		return &m, nil, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return nil, nil, err
	}
	var b []byte
	e = s.db.GetContext(c, &b, `SELECT a.data FROM recognition_audio a JOIN recognition_task t ON t.id=a.task_id JOIN device_bind d ON CONCAT(d.id,':',d.binding_revision)=t.bind_id AND d.device_id=t.device_id WHERE a.task_id=? AND a.item_id=?`, row.ID, item)
	if errors.Is(e, sql.ErrNoRows) {
		e = r.ErrNotFound
	}
	return nil, b, e
}

func (s *RecognitionStore) List(c context.Context, a r.Actor, id string, cursor int64) ([]r.Task, error) {
	tx, e := s.db.BeginTxx(c, nil)
	if e != nil {
		return nil, e
	}
	defer tx.Rollback()
	bind, owner, _, e := recDeviceAccess(c, tx, a, id)
	if e != nil {
		return nil, e
	}
	user := a.UserID
	if a.DeviceID != "" {
		user = owner
	}
	var rows []recRow
	e = tx.SelectContext(c, &rows, `SELECT t.id,t.public_id,t.snapshot`+
		visibleRecognitionTask+` AND t.device_id=? AND t.bind_id=? AND t.id>? ORDER BY t.id LIMIT 50`, user, user, id, bind, cursor)
	if e != nil {
		return nil, e
	}
	out := []r.Task{}
	for _, row := range rows {
		v, e := recDecode(row)
		if e != nil {
			return nil, e
		}
		task := v.PublicTask()
		task.Cursor = row.ID
		out = append(out, task)
	}
	return out, nil
}

func recSave(c context.Context, tx *sqlx.Tx, row recRow, v recSnapshot, emitNotify bool, nextAt *time.Time, externalTaskID *string, bumpAttempts bool, resetAttempts bool) error {
	v.Task.Revision++
	var nextVal any
	if nextAt != nil {
		nextVal = utcStamp(*nextAt)
	}
	ext := row.ExternalTaskID
	if externalTaskID != nil {
		ext = *externalTaskID
	}
	attempts := row.Attempts
	if resetAttempts {
		attempts = 0
	} else if bumpAttempts {
		attempts++
	}
	_, e := tx.ExecContext(c, `UPDATE recognition_task SET status=?,snapshot=?,lease='',lease_until=NULL,external_task_id=?,attempts=?,next_at=?,media=IF(? IN ('queued','processing'),media,NULL) WHERE id=?`,
		v.Task.Status, recJSON(v), ext, attempts, nextVal, v.Task.Status, row.ID)
	if e != nil {
		return e
	}
	if emitNotify {
		return recEvent(c, tx, v.Task.DeviceID, row.Bind, "recognition_result", v.PublicTask())
	}
	return nil
}

func (s *RecognitionStore) Claim(c context.Context) (*r.Work, error) {
	return s.ClaimStagePool(c, "")
}

// ClaimStagePool leases one due stage matching pool ("fast", "async", or "" for any).
func (s *RecognitionStore) ClaimStagePool(c context.Context, pool string) (*r.Work, error) {
	tx, e := s.db.BeginTxx(c, claimTx)
	if e != nil {
		return nil, e
	}
	defer tx.Rollback()

	query := `SELECT id,public_id,device_id,bind_id,pipeline,fingerprint,config_revision,status,snapshot,external_task_id,attempts,media,created_at FROM recognition_task WHERE status IN ('queued','processing') AND lease='' AND (next_at IS NULL OR next_at<=UTC_TIMESTAMP(6))`
	switch pool {
	case r.PoolAsync:
		query += ` AND pipeline='audio_asr_llm' AND COALESCE(JSON_UNQUOTE(JSON_EXTRACT(snapshot,'$.task.results[0].asr.status')),'') IN ('queued','polling')`
	case r.PoolVision:
		query += ` AND pipeline='image_batch_llm'`
	case r.PoolFast:
		query += ` AND pipeline<>'image_batch_llm' AND (pipeline<>'audio_asr_llm' OR COALESCE(JSON_UNQUOTE(JSON_EXTRACT(snapshot,'$.task.results[0].asr.status')),'')='succeeded')`
	}
	query += ` ORDER BY id LIMIT 1 FOR UPDATE SKIP LOCKED`

	var row recRow
	e = tx.GetContext(c, &row, query)
	if errors.Is(e, sql.ErrNoRows) {
		return nil, r.ErrNotFound
	}
	if e != nil {
		return nil, e
	}
	v, e := recDecode(row)
	if e != nil {
		return nil, e
	}
	var ownerCount int
	e = tx.GetContext(c, &ownerCount, `SELECT COUNT(*) FROM device_bind WHERE CONCAT(id,':',binding_revision)=? AND device_id=? AND user_id>0`, row.Bind, v.Task.DeviceID)
	if e != nil {
		return nil, e
	}
	if ownerCount == 0 {
		v.Cancel()
		if e = recSave(c, tx, row, v, true, nil, nil, false, false); e != nil {
			return nil, e
		}
		if e = tx.Commit(); e != nil {
			return nil, e
		}
		return nil, r.ErrClaimCancelled
	}

	for i := range v.Task.Results {
		x := &v.Task.Results[i]
		stage := v.NextStage(i)
		if stage == "" {
			continue
		}
		if pool != "" && r.StagePool(stage) != pool {
			continue
		}
		// Once ASR has been submitted externally, allow polling to finish even if scheme was disabled.
		if stage != "asr_poll" {
			var enabled bool
			e = tx.GetContext(c, &enabled, `SELECT enabled FROM recognition_scheme WHERE id=?`, x.SchemeID)
			if e != nil {
				return nil, e
			}
			if !enabled {
				v.DisableItem(i)
				if e = recSave(c, tx, row, v, true, nil, nil, false, false); e != nil {
					return nil, e
				}
				if e = tx.Commit(); e != nil {
					return nil, e
				}
				return nil, r.ErrClaimCancelled
			}
		}
		lease := recID()
		leaseSec := 120
		switch stage {
		case "asr_submit", "asr_poll":
			leaseSec = 65
		case "summary":
			leaseSec = 270
		case r.StageVision:
			leaseSec = r.VisionLeaseSeconds
		}
		v.Start(i, stage)
		_, e = tx.ExecContext(c, `UPDATE recognition_task SET status='processing',snapshot=?,lease=?,lease_until=DATE_ADD(UTC_TIMESTAMP(6),INTERVAL ? SECOND) WHERE id=?`,
			recJSON(v), lease, leaseSec, row.ID)
		if e != nil {
			return nil, e
		}
		switch stage {
		case "analysis", "tts", "summary", r.StageVision:
			_, e = tx.ExecContext(c, `INSERT INTO recognition_call(task_id,item_id,stage,status,started_at) VALUES(?,?,?,'processing',UTC_TIMESTAMP(6)) ON DUPLICATE KEY UPDATE status='processing',started_at=UTC_TIMESTAMP(6),finished_at=NULL`, row.ID, x.ID, stage)
			if e != nil {
				return nil, e
			}
		case "asr_submit":
			_, e = tx.ExecContext(c, `INSERT INTO recognition_call(task_id,item_id,stage,status,started_at) VALUES(?,?,'asr','processing',UTC_TIMESTAMP(6)) ON DUPLICATE KEY UPDATE status='processing',started_at=UTC_TIMESTAMP(6),finished_at=NULL`, row.ID, x.ID)
			if e != nil {
				return nil, e
			}
		}

		var mediaRows []r.MediaRecord
		if stage == "analysis" || stage == "asr_submit" || stage == r.StageVision {
			if err := tx.SelectContext(c, &mediaRows, `SELECT id,task_id,role,item_id,seq,media_type,container,codec,mime_type,storage_scope,object_key,file_bytes,sha256,duration_ms,width,height,expires_at,purged_at,created_at FROM recognition_media WHERE task_id=? AND purged_at IS NULL ORDER BY seq`, row.ID); err != nil {
				return nil, err
			}
		}
		var segments []r.TranscriptSegment
		if stage == "summary" {
			if err := tx.SelectContext(c, &segments, `SELECT seq,speaker_id,start_ms,end_ms,content FROM recognition_transcript_segment WHERE task_id=? AND item_id=? ORDER BY seq`, row.ID, x.ID); err != nil {
				return nil, err
			}
		}
		pipeline := row.Pipeline
		if pipeline == "" {
			pipeline = v.Schemes[i].EffectivePipeline()
		}
		w := &r.Work{
			TaskKey:        row.ID,
			PublicID:       row.PublicID.String,
			DeviceID:       v.Task.DeviceID,
			Pipeline:       pipeline,
			ItemIndex:      i,
			Item:           *x,
			Scheme:         v.Schemes[i].Normalize(),
			Data:           row.Media,
			Media:          mediaRows,
			Stage:          stage,
			ExternalTaskID: row.ExternalTaskID,
			Attempts:       row.Attempts,
			CreatedAt:      asUTC(row.CreatedAt),
			InternalResult: v.Internal[i],
			Segments:       segments,
			Lease:          lease,
			Question:       v.Task.Question,
			Trigger:        v.Task.Trigger,
		}
		if v.Context != nil {
			w.Context = *v.Context
		}
		return w, tx.Commit()
	}

	v.Aggregate()
	if e = recSave(c, tx, row, v, true, nil, nil, false, false); e != nil {
		return nil, e
	}
	if e = tx.Commit(); e != nil {
		return nil, e
	}
	return nil, r.ErrNotFound
}

func (s *RecognitionStore) Complete(c context.Context, done r.Completion) error {
	tx, e := s.db.BeginTxx(c, claimTx)
	if e != nil {
		return e
	}
	defer tx.Rollback()
	var row recRow
	e = tx.GetContext(c, &row, `SELECT id,public_id,device_id,bind_id,pipeline,snapshot,lease,external_task_id,attempts,created_at FROM recognition_task WHERE id=? FOR UPDATE`, done.Work.TaskKey)
	if e != nil {
		return e
	}
	if row.Lease != done.Work.Lease {
		return r.ErrConflict
	}
	v, e := recDecode(row)
	if e != nil {
		return e
	}
	x := &v.Task.Results[done.Work.ItemIndex]

	// Persist stage artifacts atomically before finalizing snapshot.
	if done.Work.Stage == "tts" && !done.Failed {
		if done.AudioMedia != nil {
			m := done.AudioMedia
			var exp any
			if m.ExpiresAt != nil {
				exp = utcStamp(*m.ExpiresAt)
			}
			if _, e = tx.ExecContext(c, `INSERT INTO recognition_media(task_id,role,item_id,seq,media_type,container,codec,mime_type,storage_scope,object_key,file_bytes,sha256,duration_ms,width,height,expires_at,created_at) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,0,0,?,?) ON DUPLICATE KEY UPDATE storage_scope=VALUES(storage_scope),object_key=VALUES(object_key),file_bytes=VALUES(file_bytes),sha256=VALUES(sha256),expires_at=VALUES(expires_at),purged_at=NULL`,
				row.ID, r.MediaRoleTTSAudio, x.ID, 1, "audio", m.Container, m.Codec, m.MimeType, m.StorageScope, m.ObjectKey, m.FileBytes, m.SHA256, m.DurationMS, exp, utcStamp(m.CreatedAt)); e != nil {
				return e
			}
		} else if len(done.Audio) > 0 {
			if _, e = tx.ExecContext(c, `INSERT INTO recognition_audio(task_id,item_id,data) VALUES(?,?,?)`, row.ID, x.ID, done.Audio); e != nil {
				return e
			}
		}
	}
	if done.Work.Stage == "asr_poll" && !done.Requeue && !done.Failed {
		if _, e = tx.ExecContext(c, `DELETE FROM recognition_transcript_segment WHERE task_id=? AND item_id=?`, row.ID, x.ID); e != nil {
			return e
		}
		for _, seg := range done.Segments {
			if _, e = tx.ExecContext(c, `INSERT INTO recognition_transcript_segment(task_id,item_id,seq,speaker_id,start_ms,end_ms,content) VALUES(?,?,?,?,?,?,?)`,
				row.ID, x.ID, seg.Seq, seg.SpeakerID, seg.StartMS, seg.EndMS, seg.Content); e != nil {
				return e
			}
		}
	}

	status := v.Complete(done)
	text, alarm := v.AlarmNotification(done.Work.ItemIndex, done.Work.Stage)
	var disposition string
	if alarm {
		var err error
		if disposition, err = s.recordAlarm(c, tx, v.Task.DeviceID, row.Bind, v.Task.ID+":alarm", text, v.Task.CreatedAt); err != nil {
			return err
		}
	}

	// Update recognition_call ledger.
	switch done.Work.Stage {
	case "analysis", "tts":
		_, e = tx.ExecContext(c, `UPDATE recognition_call SET status=?,usage_json=?,finished_at=UTC_TIMESTAMP(6) WHERE task_id=? AND item_id=? AND stage=?`, status, recJSON(done.Usage), row.ID, x.ID, done.Work.Stage)
	case "asr_submit":
		if done.Failed {
			_, e = tx.ExecContext(c, `UPDATE recognition_call SET status=?,usage_json=?,finished_at=UTC_TIMESTAMP(6) WHERE task_id=? AND item_id=? AND stage='asr'`, status, recJSON(done.Usage), row.ID, x.ID)
		}
	case "asr_poll":
		if !done.Requeue {
			_, e = tx.ExecContext(c, `UPDATE recognition_call SET status=?,usage_json=?,finished_at=UTC_TIMESTAMP(6) WHERE task_id=? AND item_id=? AND stage='asr'`, status, recJSON(done.Usage), row.ID, x.ID)
		}
	case "summary":
		if !done.Requeue {
			_, e = tx.ExecContext(c, `UPDATE recognition_call SET status=?,usage_json=?,finished_at=UTC_TIMESTAMP(6) WHERE task_id=? AND item_id=? AND stage='summary'`, status, recJSON(done.Usage), row.ID, x.ID)
		}
	case r.StageVision:
		if !done.Requeue {
			repairStatus := "failed"
			if done.Repaired {
				repairStatus = "succeeded"
			}
			if _, e = tx.ExecContext(c, `UPDATE recognition_call SET status=?,usage_json=?,finished_at=UTC_TIMESTAMP(6) WHERE task_id=? AND item_id=? AND stage=?`, status, recJSON(done.Usage), row.ID, x.ID, r.StageVision); e == nil && done.RepairUsage != nil {
				// The text-only correction is its own billable call.
				_, e = tx.ExecContext(c, `INSERT INTO recognition_call(task_id,item_id,stage,status,usage_json,started_at,finished_at) VALUES(?,?,?,?,?,UTC_TIMESTAMP(6),UTC_TIMESTAMP(6)) ON DUPLICATE KEY UPDATE status=VALUES(status),usage_json=VALUES(usage_json),finished_at=UTC_TIMESTAMP(6)`,
					row.ID, x.ID, r.StageVisionRepair, repairStatus, recJSON(*done.RepairUsage))
			}
		}
	}
	if e != nil {
		return e
	}

	// Determine MQTT notification emission, next_at, external_task_id, and attempts.
	emitNotify := true
	var extID *string
	bumpAttempts := false
	resetAttempts := false
	switch done.Work.Stage {
	case "asr_submit":
		emitNotify = done.Failed // Only notify on terminal submit failure; polling is silent.
		if !done.Failed {
			extID = &done.ExternalTaskID
			resetAttempts = true
		}
	case "asr_poll":
		if done.Requeue {
			emitNotify = false
			bumpAttempts = true
		} else {
			resetAttempts = true
			emitNotify = r.IsTerminalStatus(v.Task.Status)
		}
	case "summary", r.StageVision:
		if done.Requeue {
			emitNotify = false
			bumpAttempts = true
		} else {
			emitNotify = r.IsTerminalStatus(v.Task.Status)
		}
	}

	if e = recSave(c, tx, row, v, emitNotify, done.NextAt, extID, bumpAttempts, resetAttempts); e != nil {
		return e
	}
	if v.Task.Status != "queued" && v.Task.Status != "processing" {
		if _, e = tx.ExecContext(c, `UPDATE recognition_task SET media=NULL WHERE id=?`, row.ID); e != nil {
			return e
		}
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	if alarm {
		s.alarm.Add(1)
		if disposition != "" {
			s.outcomes.add("produced_"+disposition, 1)
		}
	}
	return nil
}

func (s *RecognitionStore) NotificationMetrics() map[string]int64 {
	m := s.outcomes.metrics("recognition_notification_")
	m["recognition_alarm_total"] = s.alarm.Load()
	return m
}

func (s *RecognitionStore) Recover(c context.Context) error {
	tx, e := s.db.BeginTxx(c, claimTx)
	if e != nil {
		return e
	}
	defer tx.Rollback()
	var rows []recRow
	e = tx.SelectContext(c, &rows, `SELECT id,public_id,device_id,bind_id,pipeline,snapshot,external_task_id,attempts,created_at FROM recognition_task WHERE status='processing' AND lease<>'' AND lease_until<UTC_TIMESTAMP(6) LIMIT 20 FOR UPDATE SKIP LOCKED`)
	if e != nil {
		return e
	}
	for _, row := range rows {
		v, e := recDecode(row)
		if e != nil {
			return e
		}
		v.Expire()
		if _, e = tx.ExecContext(c, `UPDATE recognition_call SET status='unknown',finished_at=UTC_TIMESTAMP(6) WHERE task_id=? AND status='processing'`, row.ID); e != nil {
			return e
		}
		if e = recSave(c, tx, row, v, true, nil, nil, false, false); e != nil {
			return e
		}
	}
	return tx.Commit()
}

// recognitionLeaseFormat keeps the microseconds of the DATETIME(6) next_at
// lease so the snapshot compares exactly.
const recognitionLeaseFormat = "%Y-%m-%d %H:%i:%s.%f"

// ClaimEvents honors next_at for both initial delivery and retries.
func (s *RecognitionStore) ClaimEvents(c context.Context, limit int, lease time.Duration) ([]r.Event, error) {
	tx, e := s.db.BeginTxx(c, claimTx)
	if e != nil {
		return nil, e
	}
	defer func() { _ = tx.Rollback() }()
	var ids []int64
	if e = tx.SelectContext(c, &ids, `SELECT o.id FROM recognition_outbox o JOIN device_bind d ON CONCAT(d.id,':',d.binding_revision)=o.bind_id AND d.device_id=o.device_id WHERE o.delivered=FALSE AND o.attempts<8 AND o.next_at<=UTC_TIMESTAMP(6) ORDER BY o.id LIMIT ? FOR UPDATE OF o SKIP LOCKED`, limit); e != nil {
		return nil, e
	}
	if len(ids) == 0 {
		return nil, tx.Commit()
	}
	q, args, e := sqlx.In(`UPDATE recognition_outbox SET attempts=attempts+1,next_at=TIMESTAMPADD(MICROSECOND,?,UTC_TIMESTAMP(6)) WHERE id IN (?)`, lease.Microseconds(), ids)
	if e != nil {
		return nil, e
	}
	if _, e = tx.ExecContext(c, tx.Rebind(q), args...); e != nil {
		return nil, e
	}
	var rows []struct {
		ID      int64  `db:"id"`
		Device  string `db:"device_id"`
		Payload []byte `db:"payload"`
		Lease   string `db:"lease"`
	}
	q, args, e = sqlx.In(`SELECT id,device_id,payload,DATE_FORMAT(next_at,'`+recognitionLeaseFormat+`') AS lease FROM recognition_outbox WHERE id IN (?) ORDER BY id`, ids)
	if e != nil {
		return nil, e
	}
	if e = tx.SelectContext(c, &rows, tx.Rebind(q), args...); e != nil {
		return nil, e
	}
	out := make([]r.Event, 0, len(rows))
	for _, v := range rows {
		out = append(out, r.Event{ID: v.ID, DeviceID: v.Device, Payload: v.Payload, Lease: v.Lease})
	}
	return out, tx.Commit()
}

func (s *RecognitionStore) Deliver(c context.Context, v r.Event, ok bool) (bool, error) {
	res, e := s.db.ExecContext(c, `UPDATE recognition_outbox SET delivered=?,next_at=CASE
		WHEN ? THEN next_at
		WHEN attempts>=8 THEN UTC_TIMESTAMP(6)
		ELSE TIMESTAMPADD(SECOND,1+FLOOR(RAND()*LEAST(300,POW(2,attempts-1))),UTC_TIMESTAMP(6))
		END WHERE id=? AND delivered=FALSE AND next_at=?`, ok, ok, v.ID, v.Lease)
	if e != nil {
		return false, e
	}
	n, e := res.RowsAffected()
	return n == 1, e
}
