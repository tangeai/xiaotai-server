package adminmysql

import (
	"bytes"
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jmoiron/sqlx"

	a "thing-connect/internal/admin"
	r "thing-connect/internal/recognition"
	m "thing-connect/internal/store/mysql"
)

type RecognitionStore struct{ db *sqlx.DB }

func NewRecognitionStore(db *sqlx.DB) *RecognitionStore { return &RecognitionStore{db} }

func (s *RecognitionStore) State(c context.Context, id string) (r.State, error) {
	var uid int64
	e := s.db.GetContext(c, &uid, `SELECT user_id FROM device_bind WHERE device_id=?`, id)
	if errors.Is(e, sql.ErrNoRows) {
		return r.State{}, a.ErrNotFound
	}
	if e != nil {
		return r.State{}, e
	}
	return m.NewRecognitionStore(s.db).State(c, r.Actor{UserID: uid}, id)
}

func (s *RecognitionStore) Update(c context.Context, v a.RecognitionMutation) (r.State, error) {
	tx, e := s.db.BeginTxx(c, nil)
	if e != nil {
		return r.State{}, e
	}
	defer tx.Rollback()
	var bind string
	e = tx.GetContext(c, &bind, `SELECT CONCAT(id,':',binding_revision) FROM device_bind WHERE device_id=? AND user_id>0 FOR UPDATE`, v.DeviceID)
	if errors.Is(e, sql.ErrNoRows) {
		return r.State{}, a.ErrNotFound
	}
	if e != nil {
		return r.State{}, e
	}
	p := r.DefaultPolicy()
	var row struct {
		Bind string `db:"bind_id"`
		Raw  string `db:"policy"`
	}
	e = tx.GetContext(c, &row, `SELECT bind_id,policy FROM recognition_device WHERE device_id=? FOR UPDATE`, v.DeviceID)
	if e != nil && !errors.Is(e, sql.ErrNoRows) {
		return r.State{}, e
	}
	if e == nil && row.Bind == bind {
		if e = json.Unmarshal([]byte(row.Raw), &p); e != nil {
			return r.State{}, e
		}
	}
	if p.Revision != v.ExpectedRevision {
		return r.State{}, a.ErrConflict
	}
	before, _ := json.Marshal(p)
	p.Allowed = v.Allowed
	p.MonthlyLimit = v.Limit
	if v.MonthlyAudioSeconds != nil {
		p.MonthlyAudioSeconds = *v.MonthlyAudioSeconds
	}
	if v.MonthlyImageLimit != nil {
		p.MonthlyImageLimit = *v.MonthlyImageLimit
	}
	p.Revision++
	after, _ := json.Marshal(p)
	_, e = tx.ExecContext(c, `INSERT INTO recognition_device(device_id,bind_id,policy) VALUES(?,?,?) ON DUPLICATE KEY UPDATE bind_id=VALUES(bind_id),policy=VALUES(policy)`, v.DeviceID, bind, string(after))
	if e != nil {
		return r.State{}, e
	}
	payload, _ := json.Marshal(map[string]any{"type": "recognition_config_changed", "event_id": fmt.Sprintf("recognition-config-%s-%s-%d", v.DeviceID, bind, p.Revision), "channel": "recognition", "payload": map[string]any{"code": 200, "msg": "ok", "data": map[string]any{"device_id": v.DeviceID, "revision": p.Revision}}})
	if _, e = tx.ExecContext(c, `INSERT INTO recognition_outbox(device_id,bind_id,payload,next_at) VALUES(?,?,?,UTC_TIMESTAMP(6))`, v.DeviceID, bind, string(payload)); e != nil {
		return r.State{}, e
	}
	v.Audit.Before = string(before)
	v.Audit.After = string(after)
	if e = insertAuditTx(c, tx, v.Audit); e != nil {
		return r.State{}, e
	}
	if e = tx.Commit(); e != nil {
		return r.State{}, e
	}
	return s.State(c, v.DeviceID)
}

func (s *RecognitionStore) Schemes(c context.Context) ([]r.Scheme, error) {
	var rows []struct {
		ID        string `db:"id"`
		Revision  int64  `db:"revision"`
		Version   int64  `db:"version"`
		Enabled   bool   `db:"enabled"`
		Pipeline  string `db:"pipeline"`
		MediaType string `db:"media_type"`
		Raw       string `db:"draft"`
	}
	if e := s.db.SelectContext(c, &rows, `SELECT id,revision,version,enabled,pipeline,media_type,draft FROM recognition_scheme ORDER BY updated_at DESC LIMIT 200`); e != nil {
		return nil, e
	}
	out := []r.Scheme{}
	for _, x := range rows {
		var v r.Scheme
		if e := json.Unmarshal([]byte(x.Raw), &v); e != nil {
			return nil, e
		}
		v.ID = x.ID
		v.Revision = x.Revision
		v.Version = x.Version
		v.Enabled = x.Enabled
		if v.Pipeline == "" {
			v.Pipeline = x.Pipeline
		}
		if v.MediaType == "" {
			v.MediaType = x.MediaType
		}
		out = append(out, v.Normalize())
	}
	return out, nil
}

func (s *RecognitionStore) SaveScheme(c context.Context, m a.RecognitionSchemeMutation) (r.Scheme, error) {
	tx, e := s.db.BeginTxx(c, nil)
	if e != nil {
		return r.Scheme{}, e
	}
	defer tx.Rollback()
	v := m.Scheme.Normalize()
	var old struct {
		Revision  int64  `db:"revision"`
		Version   int64  `db:"version"`
		Enabled   bool   `db:"enabled"`
		Pipeline  string `db:"pipeline"`
		MediaType string `db:"media_type"`
		Raw       string `db:"draft"`
	}
	if v.ID == "" {
		if m.Action != "save" || m.Revision != 0 {
			return v, a.ErrConflict
		}
		var b [16]byte
		if _, e = rand.Read(b[:]); e != nil {
			return v, e
		}
		v.ID = hex.EncodeToString(b[:])
		v.Enabled = false
		v.Version = 0
	} else {
		e = tx.GetContext(c, &old, `SELECT revision,version,enabled,pipeline,media_type,draft FROM recognition_scheme WHERE id=? FOR UPDATE`, v.ID)
		if errors.Is(e, sql.ErrNoRows) {
			return v, a.ErrNotFound
		}
		if e != nil {
			return v, e
		}
		if old.Revision != m.Revision {
			return v, a.ErrConflict
		}
		if m.Action != "save" {
			id := v.ID
			enabled := v.Enabled
			if e = json.Unmarshal([]byte(old.Raw), &v); e != nil {
				return v, e
			}
			v.ID = id
			v.Enabled = enabled
			if v.Pipeline == "" {
				v.Pipeline = old.Pipeline
			}
			if v.MediaType == "" {
				v.MediaType = old.MediaType
			}
			v = v.Normalize()
		} else {
			// Pipeline is immutable after scheme creation.
			if old.Pipeline != "" && v.EffectivePipeline() != old.Pipeline {
				return v, r.ErrInvalid
			}
			v.Enabled = old.Enabled
		}
		v.Version = old.Version
	}
	v.Revision = m.Revision + 1
	if m.Action == "save" && v.EffectivePipeline() == r.PipelineImageBatchLLM && v.Vision != nil {
		v.Vision.SchemaVersion = nextSchemaVersion(old.Raw, v.Vision.OutputSchema)
	}
	if m.Action == "save" || m.Action == "publish" {
		if e = r.ValidateScheme(v); e != nil {
			return v, e
		}
		if !m.StorageEnabled && v.EffectivePipeline() == r.PipelineAudioDirect && v.EffectiveRetention().MediaDays > 0 {
			return v, a.ErrRecognitionStorageRequired
		}
		if m.Action == "publish" || v.Version == 0 {
			v.Enabled = true
		}
		v.Version++
		raw, _ := json.Marshal(v)
		if _, e = tx.ExecContext(c, `INSERT INTO recognition_scheme_version(scheme_id,version,snapshot) VALUES(?,?,?)`, v.ID, v.Version, string(raw)); e != nil {
			return v, e
		}
	}
	if m.Action == "status" && v.Version == 0 {
		return v, r.ErrInvalid
	}
	raw, _ := json.Marshal(v)
	_, e = tx.ExecContext(c, `INSERT INTO recognition_scheme(id,revision,version,enabled,pipeline,media_type,draft) VALUES(?,?,?,?,?,?,?) ON DUPLICATE KEY UPDATE revision=VALUES(revision),version=VALUES(version),enabled=VALUES(enabled),pipeline=VALUES(pipeline),media_type=VALUES(media_type),draft=VALUES(draft)`,
		v.ID, v.Revision, v.Version, v.Enabled, v.EffectivePipeline(), v.EffectiveMediaType(), string(raw))
	if e != nil {
		return v, e
	}
	m.Audit.ResourceID = v.ID
	m.Audit.Before = old.Raw
	m.Audit.After = string(raw)
	if e = insertAuditTx(c, tx, m.Audit); e != nil {
		return v, e
	}
	return v, tx.Commit()
}

// nextSchemaVersion returns the frozen output-schema version for a saved image
// scheme: 1 for a new scheme, unchanged while the output schema is identical,
// and incremented whenever it differs so every historical task stays readable
// against the exact schema it was produced with.
func nextSchemaVersion(previousDraft string, schema r.FormatSpec) int64 {
	var prev r.Scheme
	if previousDraft == "" || json.Unmarshal([]byte(previousDraft), &prev) != nil || prev.Vision == nil {
		return 1
	}
	prev = prev.Normalize()
	oldSchema, _ := json.Marshal(prev.Vision.OutputSchema)
	newSchema, _ := json.Marshal(schema)
	if bytes.Equal(oldSchema, newSchema) {
		return prev.Vision.SchemaVersion
	}
	return prev.Vision.SchemaVersion + 1
}

// Records returns cursor-paginated (50/page) recognition records for Admin
// troubleshooting while redacting private audio URLs, transcripts, and meeting
// summary bodies for owner_only records.
func (s *RecognitionStore) Records(c context.Context, f a.RecognitionRecordFilter) (a.RecognitionRecordPage, error) {
	where := []string{`t.status NOT IN ('uploading','discarded')`}
	args := []any{}
	if f.Cursor > 0 {
		where = append(where, `t.id<?`)
		args = append(args, f.Cursor)
	}
	if f.DeviceID != "" {
		where = append(where, `t.device_id=?`)
		args = append(args, f.DeviceID)
	}
	if f.UserID > 0 {
		where = append(where, `t.user_id=?`)
		args = append(args, f.UserID)
	}
	if f.Pipeline != "" {
		where = append(where, `t.pipeline=?`)
		args = append(args, f.Pipeline)
	}
	if f.SchemeID != "" {
		where = append(where, `(t.primary_scheme_id=? OR JSON_CONTAINS(JSON_EXTRACT(t.snapshot,'$.task.results[*].scheme_id'),JSON_QUOTE(?)))`)
		args = append(args, f.SchemeID, f.SchemeID)
	}
	if f.Status != "" {
		where = append(where, `t.status=?`)
		args = append(args, f.Status)
	}

	var rows []struct {
		ID              int64          `db:"id"`
		PublicID        sql.NullString `db:"public_id"`
		DeviceID        string         `db:"device_id"`
		UserID          int64          `db:"user_id"`
		Pipeline        string         `db:"pipeline"`
		PrimarySchemeID string         `db:"primary_scheme_id"`
		MediaType       string         `db:"media_type"`
		MediaCount      int            `db:"media_count"`
		FileBytes       int64          `db:"file_bytes"`
		DurationMS      int64          `db:"duration_ms"`
		Status          string         `db:"status"`
		Raw             string         `db:"snapshot"`
	}
	query := `SELECT t.id,t.public_id,t.device_id,t.user_id,t.pipeline,t.primary_scheme_id,t.media_type,t.media_count,t.file_bytes,t.duration_ms,t.status,t.snapshot FROM recognition_task t WHERE ` +
		strings.Join(where, " AND ") + ` ORDER BY t.id DESC LIMIT 50`
	if e := s.db.SelectContext(c, &rows, query, args...); e != nil {
		return a.RecognitionRecordPage{}, e
	}

	items := make([]a.RecognitionAdminRecord, 0, len(rows))
	for _, row := range rows {
		var snap r.Snapshot
		if e := json.Unmarshal([]byte(row.Raw), &snap); e != nil {
			return a.RecognitionRecordPage{}, e
		}
		if row.PublicID.Valid && snap.Task.PublicID == "" {
			snap.Task.PublicID = row.PublicID.String
		}
		ownerOnly := snapshotOwnerOnly(snap)
		task := snap.PublicTask()
		if ownerOnly {
			task = redactOwnerOnlyTaskForAdmin(task)
		}
		var media []r.MediaView
		if row.Pipeline == r.PipelineImageBatchLLM {
			var mediaErr error
			if media, mediaErr = s.imageMediaViews(c, row.ID); mediaErr != nil {
				return a.RecognitionRecordPage{}, mediaErr
			}
		}

		calls := []map[string]any{}
		rr, e := s.db.QueryxContext(c, `SELECT item_id,stage,status,usage_json,started_at,finished_at FROM recognition_call WHERE task_id=? ORDER BY id`, row.ID)
		if e != nil {
			return a.RecognitionRecordPage{}, e
		}
		for rr.Next() {
			var v struct {
				Item     string         `db:"item_id"`
				Stage    string         `db:"stage"`
				Status   string         `db:"status"`
				Usage    sql.NullString `db:"usage_json"`
				Started  sql.NullTime   `db:"started_at"`
				Finished sql.NullTime   `db:"finished_at"`
			}
			if e = rr.StructScan(&v); e != nil {
				rr.Close()
				return a.RecognitionRecordPage{}, e
			}
			var u any
			if v.Usage.Valid {
				if e = json.Unmarshal([]byte(v.Usage.String), &u); e != nil {
					rr.Close()
					return a.RecognitionRecordPage{}, e
				}
			}
			calls = append(calls, map[string]any{"item_id": v.Item, "stage": v.Stage, "status": v.Status, "usage": u, "started_at": v.Started.Time, "finished_at": v.Finished.Time})
		}
		e = rr.Err()
		rr.Close()
		if e != nil {
			return a.RecognitionRecordPage{}, e
		}

		items = append(items, a.RecognitionAdminRecord{
			ID:              row.ID,
			PublicID:        row.PublicID.String,
			DeviceID:        row.DeviceID,
			UserID:          row.UserID,
			Pipeline:        row.Pipeline,
			PrimarySchemeID: row.PrimarySchemeID,
			MediaType:       row.MediaType,
			MediaCount:      row.MediaCount,
			FileBytes:       row.FileBytes,
			DurationMS:      row.DurationMS,
			Status:          task.Status,
			OwnerOnly:       ownerOnly,
			Task:            task,
			Calls:           calls,
			Media:           media,
		})
	}
	var next *int64
	if len(items) == 50 {
		v := items[len(items)-1].ID
		next = &v
	}
	return a.RecognitionRecordPage{Items: items, NextCursor: next}, nil
}

func (s *RecognitionStore) ReprocessRecord(c context.Context, mut a.RecognitionReprocessMutation) (a.RecognitionAdminRecord, error) {
	tx, e := s.db.BeginTxx(c, nil)
	if e != nil {
		return a.RecognitionAdminRecord{}, e
	}
	defer tx.Rollback()

	var row struct {
		ID              int64          `db:"id"`
		PublicID        sql.NullString `db:"public_id"`
		DeviceID        string         `db:"device_id"`
		UserID          int64          `db:"user_id"`
		BindID          string         `db:"bind_id"`
		Pipeline        string         `db:"pipeline"`
		PrimarySchemeID string         `db:"primary_scheme_id"`
		MediaType       string         `db:"media_type"`
		MediaCount      int            `db:"media_count"`
		FileBytes       int64          `db:"file_bytes"`
		DurationMS      int64          `db:"duration_ms"`
		Status          string         `db:"status"`
		Raw             string         `db:"snapshot"`
		Media           []byte         `db:"media"`
	}
	e = tx.GetContext(c, &row, `SELECT id,public_id,device_id,user_id,bind_id,pipeline,primary_scheme_id,media_type,media_count,file_bytes,duration_ms,status,snapshot,media FROM recognition_task WHERE id=? FOR UPDATE`, mut.TaskID)
	if errors.Is(e, sql.ErrNoRows) {
		return a.RecognitionAdminRecord{}, r.ErrNotFound
	}
	if e != nil {
		return a.RecognitionAdminRecord{}, e
	}

	var ownerCount int
	if e = tx.GetContext(c, &ownerCount, `SELECT COUNT(*) FROM device_bind WHERE CONCAT(id,':',binding_revision)=? AND device_id=? AND user_id>0`, row.BindID, row.DeviceID); e != nil {
		return a.RecognitionAdminRecord{}, e
	}
	if ownerCount == 0 {
		return a.RecognitionAdminRecord{}, a.ErrConflict
	}

	var snap r.Snapshot
	if e = json.Unmarshal([]byte(row.Raw), &snap); e != nil {
		return a.RecognitionAdminRecord{}, e
	}
	if row.PublicID.Valid && snap.Task.PublicID == "" {
		snap.Task.PublicID = row.PublicID.String
	}

	// Load latest scheme definitions (draft reflects the latest saved prompt & FormatSpec).
	schemeIDs := make([]string, 0, len(snap.Task.Results))
	seen := map[string]bool{}
	for _, item := range snap.Task.Results {
		if item.SchemeID != "" && !seen[item.SchemeID] {
			seen[item.SchemeID] = true
			schemeIDs = append(schemeIDs, item.SchemeID)
		}
	}
	latestSchemes := make(map[string]r.Scheme, len(schemeIDs))
	if len(schemeIDs) > 0 {
		q, args, err := sqlx.In(`SELECT id,revision,version,enabled,pipeline,media_type,draft FROM recognition_scheme WHERE id IN (?)`, schemeIDs)
		if err != nil {
			return a.RecognitionAdminRecord{}, err
		}
		var srows []struct {
			ID        string `db:"id"`
			Revision  int64  `db:"revision"`
			Version   int64  `db:"version"`
			Enabled   bool   `db:"enabled"`
			Pipeline  string `db:"pipeline"`
			MediaType string `db:"media_type"`
			Raw       string `db:"draft"`
		}
		if e = tx.SelectContext(c, &srows, tx.Rebind(q), args...); e != nil {
			return a.RecognitionAdminRecord{}, e
		}
		for _, sr := range srows {
			var sc r.Scheme
			if e = json.Unmarshal([]byte(sr.Raw), &sc); e != nil {
				return a.RecognitionAdminRecord{}, e
			}
			sc.ID = sr.ID
			sc.Revision = sr.Revision
			sc.Version = sr.Version
			sc.Enabled = sr.Enabled
			if sc.Pipeline == "" {
				sc.Pipeline = sr.Pipeline
			}
			if sc.MediaType == "" {
				sc.MediaType = sr.MediaType
			}
			latestSchemes[sr.ID] = sc.Normalize()
		}
	}

	hasSourceMedia := len(row.Media) > 0
	if !hasSourceMedia {
		var mediaCount int
		if e = tx.GetContext(c, &mediaCount, `SELECT COUNT(*) FROM recognition_media WHERE task_id=? AND role='source' AND purged_at IS NULL`, row.ID); e != nil {
			return a.RecognitionAdminRecord{}, e
		}
		hasSourceMedia = mediaCount > 0
	}
	hasTranscript := false
	if len(snap.Task.Results) > 0 {
		var segCount int
		if e = tx.GetContext(c, &segCount, `SELECT COUNT(*) FROM recognition_transcript_segment WHERE task_id=? AND item_id=?`, row.ID, snap.Task.Results[0].ID); e != nil {
			return a.RecognitionAdminRecord{}, e
		}
		hasTranscript = segCount > 0
	}

	beforeAudit, _ := json.Marshal(map[string]any{"status": row.Status, "revision": snap.Task.Revision})
	if e = snap.Reprocess(latestSchemes, hasSourceMedia, hasTranscript); e != nil {
		return a.RecognitionAdminRecord{}, e
	}
	encoded, e := json.Marshal(snap)
	if e != nil {
		return a.RecognitionAdminRecord{}, e
	}
	if _, e = tx.ExecContext(c, `UPDATE recognition_task SET status=?,snapshot=?,lease='',lease_until=NULL,external_task_id='',attempts=0,next_at=UTC_TIMESTAMP(6) WHERE id=?`,
		snap.Task.Status, string(encoded), row.ID); e != nil {
		return a.RecognitionAdminRecord{}, e
	}
	afterAudit, _ := json.Marshal(map[string]any{
		"status":            snap.Task.Status,
		"revision":          snap.Task.Revision,
		"reused_transcript": hasTranscript,
		"pipeline":          row.Pipeline,
	})
	mut.Audit.Before = string(beforeAudit)
	mut.Audit.After = string(afterAudit)
	if e = insertAuditTx(c, tx, mut.Audit); e != nil {
		return a.RecognitionAdminRecord{}, e
	}
	if e = tx.Commit(); e != nil {
		return a.RecognitionAdminRecord{}, e
	}

	ownerOnly := snapshotOwnerOnly(snap)
	task := snap.PublicTask()
	if ownerOnly {
		task = redactOwnerOnlyTaskForAdmin(task)
	}
	return a.RecognitionAdminRecord{
		ID:              row.ID,
		PublicID:        row.PublicID.String,
		DeviceID:        row.DeviceID,
		UserID:          row.UserID,
		Pipeline:        row.Pipeline,
		PrimarySchemeID: row.PrimarySchemeID,
		MediaType:       row.MediaType,
		MediaCount:      row.MediaCount,
		FileBytes:       row.FileBytes,
		DurationMS:      row.DurationMS,
		Status:          task.Status,
		OwnerOnly:       ownerOnly,
		Task:            task,
		Calls:           []map[string]any{},
	}, nil
}

func snapshotOwnerOnly(snap r.Snapshot) bool {
	if snap.Task.Pipeline == r.PipelineAudioASRLLM {
		return true
	}
	for _, sc := range snap.Schemes {
		if sc.Normalize().OwnerOnly {
			return true
		}
	}
	return false
}

// RecordMedia loads one source media row and whether its task is owner-only.
func (s *RecognitionStore) RecordMedia(c context.Context, taskID, mediaID int64) (r.MediaRecord, bool, error) {
	var snapRaw string
	err := s.db.GetContext(c, &snapRaw, `SELECT snapshot FROM recognition_task WHERE id=? AND status NOT IN ('uploading','discarded')`, taskID)
	if errors.Is(err, sql.ErrNoRows) {
		return r.MediaRecord{}, false, a.ErrNotFound
	}
	if err != nil {
		return r.MediaRecord{}, false, err
	}
	var snap r.Snapshot
	if err := json.Unmarshal([]byte(snapRaw), &snap); err != nil {
		return r.MediaRecord{}, false, err
	}
	var m r.MediaRecord
	err = s.db.GetContext(c, &m, `SELECT id,task_id,role,item_id,seq,media_type,container,codec,mime_type,storage_scope,object_key,file_bytes,sha256,duration_ms,width,height,expires_at,purged_at,created_at FROM recognition_media WHERE id=? AND task_id=?`, mediaID, taskID)
	if errors.Is(err, sql.ErrNoRows) {
		return r.MediaRecord{}, false, a.ErrNotFound
	}
	if err != nil {
		return r.MediaRecord{}, false, err
	}
	if m.ExpiresAt != nil {
		t := time.Date(m.ExpiresAt.Year(), m.ExpiresAt.Month(), m.ExpiresAt.Day(), m.ExpiresAt.Hour(), m.ExpiresAt.Minute(), m.ExpiresAt.Second(), m.ExpiresAt.Nanosecond(), time.UTC)
		m.ExpiresAt = &t
	}
	return m, snapshotOwnerOnly(snap), nil
}

// imageMediaViews returns per-image metadata (no object keys or URLs).
func (s *RecognitionStore) imageMediaViews(c context.Context, taskID int64) ([]r.MediaView, error) {
	var rows []r.MediaRecord
	if e := s.db.SelectContext(c, &rows, `SELECT id,task_id,role,item_id,seq,media_type,container,codec,mime_type,storage_scope,object_key,file_bytes,sha256,duration_ms,width,height,expires_at,purged_at,created_at FROM recognition_media WHERE task_id=? AND role='source' ORDER BY seq`, taskID); e != nil {
		return nil, e
	}
	now := time.Now().UTC()
	out := make([]r.MediaView, 0, len(rows))
	for _, m := range rows {
		var exp *time.Time
		if m.ExpiresAt != nil {
			t := time.Date(m.ExpiresAt.Year(), m.ExpiresAt.Month(), m.ExpiresAt.Day(), m.ExpiresAt.Hour(), m.ExpiresAt.Minute(), m.ExpiresAt.Second(), m.ExpiresAt.Nanosecond(), time.UTC)
			exp = &t
		}
		avail := m.PurgedAt == nil && m.ObjectKey != "" && (exp == nil || exp.After(now))
		out = append(out, r.MediaView{MediaID: m.ID, Role: m.Role, Seq: m.Seq, MediaType: m.MediaType, Container: m.Container, MimeType: m.MimeType, FileBytes: m.FileBytes, Width: m.Width, Height: m.Height, ExpiresAt: exp, Available: avail})
	}
	return out, nil
}

// redactOwnerOnlyTaskForAdmin enforces the admin privacy boundary: administrators
// can inspect stage statuses and model usage calls, but NEVER audio URLs,
// transcripts, meeting summary contents, image results or the user's question.
func redactOwnerOnlyTaskForAdmin(task r.Task) r.Task {
	task.Question = ""
	results := make([]r.Item, len(task.Results))
	copy(results, task.Results)
	for i := range results {
		results[i].Result = nil
		results[i].Speech.URL = ""
		if results[i].SummaryStage != nil {
			ss := *results[i].SummaryStage
			ss.StructuredResult = nil
			results[i].SummaryStage = &ss
		}
		if results[i].Vision != nil {
			vs := *results[i].Vision
			vs.FallbackText = ""
			results[i].Vision = &vs
		}
	}
	task.Results = results
	return task
}
