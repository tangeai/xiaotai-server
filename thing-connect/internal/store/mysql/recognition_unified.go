package mysql

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"path"
	"strings"
	"time"

	"github.com/jmoiron/sqlx"

	r "thing-connect/internal/recognition"
)

func negotiateAudioFormats(schemes []r.Scheme, caps *r.DeviceCapabilities) (*r.AudioFormatSpec, []r.AudioFormatSpec) {
	oggLimit := r.DefaultOGGMaxBytes
	wavLimit := r.DefaultWAVMaxBytes
	if len(schemes) > 0 {
		oggLimit = 0
		wavLimit = 0
		for _, s := range schemes {
			s = s.Normalize()
			if s.Limits.FormatLimits != nil {
				if s.Limits.FormatLimits.OGG > oggLimit {
					oggLimit = s.Limits.FormatLimits.OGG
				}
				if s.Limits.FormatLimits.WAV > wavLimit {
					wavLimit = s.Limits.FormatLimits.WAV
				}
			}
		}
	}
	supported := []r.AudioFormatSpec{}
	if oggLimit > 0 {
		supported = append(supported, r.AudioFormatSpec{Codec: "opus", Container: "ogg", SampleRateHz: 16000, Channels: 1, MaxFileBytes: oggLimit})
	}
	if wavLimit > 0 {
		supported = append(supported, r.AudioFormatSpec{Codec: "pcm_s16le", Container: "wav", SampleRateHz: 16000, Channels: 1, MaxFileBytes: wavLimit})
	}
	if caps == nil || len(caps.AudioFormats) == 0 {
		if len(supported) == 0 {
			return nil, nil
		}
		pref := supported[0]
		return &pref, supported
	}
	accepted := []r.AudioFormatSpec{}
	for _, want := range supported {
		for _, dev := range caps.AudioFormats {
			if strings.EqualFold(dev.Codec, want.Codec) && strings.EqualFold(dev.Container, want.Container) &&
				dev.SampleRateHz == want.SampleRateHz && dev.Channels == want.Channels {
				accepted = append(accepted, want)
				break
			}
		}
	}
	if len(accepted) == 0 {
		return nil, nil
	}
	pref := accepted[0]
	return &pref, accepted
}

// negotiateImageFormats returns, per container, the strictest limits across
// the bound image schemes, so a device that respects them satisfies whichever
// scheme it picks. Containers the device did not declare are dropped when the
// device reported image formats at all.
func negotiateImageFormats(schemes []r.Scheme, caps *r.DeviceCapabilities) []r.ImageFormatSpec {
	if len(schemes) == 0 {
		return nil
	}
	out := []r.ImageFormatSpec{}
	for _, container := range []string{r.ContainerJPEG, r.ContainerPNG, r.ContainerWebP} {
		spec := r.ImageFormatSpec{Container: container}
		ok := true
		for i, sc := range schemes {
			sc = sc.Normalize()
			if sc.Vision == nil || !sc.Vision.AllowsContainer(container) {
				ok = false
				break
			}
			if i == 0 || sc.Limits.MaxFileBytes < spec.MaxFileBytes {
				spec.MaxFileBytes = sc.Limits.MaxFileBytes
			}
			if i == 0 || sc.Limits.MaxBatchFiles < spec.MaxBatchFiles {
				spec.MaxBatchFiles = sc.Limits.MaxBatchFiles
			}
			if i == 0 || sc.Limits.MaxBatchBytes < spec.MaxBatchBytes {
				spec.MaxBatchBytes = sc.Limits.MaxBatchBytes
			}
		}
		if !ok {
			continue
		}
		if caps != nil && len(caps.ImageFormats) > 0 {
			declared := false
			for _, d := range caps.ImageFormats {
				if strings.EqualFold(d.Container, container) {
					declared = true
					break
				}
			}
			if !declared {
				continue
			}
		}
		out = append(out, spec)
	}
	return out
}

// Negotiate persists device capabilities on recognition_device and returns
// negotiated pipeline formats and limits.
func (s *RecognitionStore) Negotiate(ctx context.Context, a r.Actor, id string, req r.NegotiateRequest, rt r.NegotiateRuntime) (r.NegotiateResponse, error) {
	tx, err := s.db.BeginTxx(ctx, nil)
	if err != nil {
		return r.NegotiateResponse{}, err
	}
	defer tx.Rollback()
	bind, _, _, err := recDeviceAccess(ctx, tx, a, id)
	if err != nil {
		return r.NegotiateResponse{}, err
	}
	p, err := recPolicy(ctx, tx, id, bind)
	if err != nil {
		return r.NegotiateResponse{}, err
	}
	now := time.Now().UTC()
	caps := r.DeviceCapabilities{
		Pipelines:    append([]string(nil), req.Pipelines...),
		AudioFormats: append([]r.AudioFormatSpec(nil), req.AudioFormats...),
		ImageFormats: append([]r.ImageFormatSpec(nil), req.ImageFormats...),
		UpdatedAt:    &now,
	}
	if _, err := tx.ExecContext(ctx, `UPDATE recognition_device SET capabilities=? WHERE device_id=?`, recJSON(caps), id); err != nil {
		return r.NegotiateResponse{}, err
	}
	schemes, err := recLatestSchemes(ctx, tx, p.Schemes, false)
	if err != nil && !errors.Is(err, r.ErrConflict) {
		return r.NegotiateResponse{}, err
	}
	usage, err := recUsage(ctx, tx, id)
	if err != nil {
		return r.NegotiateResponse{}, err
	}
	resp := r.NegotiateResponse{
		ConfigRevision: p.Revision,
		Pipelines:      map[string]r.NegotiatePipelineResult{},
	}
	for _, pipe := range req.Pipelines {
		var matched []r.Scheme
		var refs []r.NegotiateSchemeRef
		allEnabled := true
		for _, sc := range schemes {
			if sc.EffectivePipeline() == pipe {
				matched = append(matched, sc)
				refs = append(refs, r.NegotiateSchemeRef{SchemeID: sc.ID, SchemeVersion: sc.Version, Name: sc.Name})
				if !sc.Enabled {
					allEnabled = false
				}
			}
		}
		switch pipe {
		case r.PipelineAudioASRLLM:
			pref, accepted := negotiateAudioFormats(matched, &caps)
			enabled := p.Enabled && p.Allowed && len(matched) > 0 && allEnabled &&
				rt.StorageEnabled && rt.APIReady &&
				usage.Used+1 <= p.MonthlyLimit && usage.AudioSeconds < p.MonthlyAudioSeconds &&
				len(accepted) > 0
			resp.Pipelines[pipe] = r.NegotiatePipelineResult{
				EffectiveEnabled: enabled,
				Schemes:          refs,
				Preferred:        pref,
				Accepted:         accepted,
			}
		case r.PipelineImageBatchLLM:
			accepted := negotiateImageFormats(matched, &caps)
			enabled := p.Enabled && p.Allowed && len(matched) > 0 && allEnabled &&
				rt.StorageEnabled && rt.VisionReady &&
				usage.Used+1 <= p.MonthlyLimit && usage.ImageCount < p.MonthlyImageLimit &&
				len(accepted) > 0
			resp.Pipelines[pipe] = r.NegotiatePipelineResult{
				EffectiveEnabled: enabled,
				Schemes:          refs,
				AcceptedImages:   accepted,
			}
		case r.PipelineAudioDirect:
			enabled := p.Enabled && p.Allowed && len(matched) > 0 && allEnabled && rt.APIReady && usage.Used+int64(len(matched)) <= p.MonthlyLimit
			resp.Pipelines[pipe] = r.NegotiatePipelineResult{
				EffectiveEnabled: enabled,
				Schemes:          refs,
			}
		}
	}
	return resp, tx.Commit()
}

// PrepareLongUpload transactionally validates idempotency, policy revision,
// scheme enablement, per-format byte limits, monthly count and audio-second quotas,
// then reserves an 'uploading' task and recognition_media row.
func (s *RecognitionStore) PrepareLongUpload(ctx context.Context, a r.Actor, id string, req r.LongUploadRequest, durationMS int64, storageScope string, keyPrefix string) (r.PrepareLongUploadResult, error) {
	tx, err := s.db.BeginTxx(ctx, nil)
	if err != nil {
		return r.PrepareLongUploadResult{}, err
	}
	defer tx.Rollback()

	bind, ownerUserID, _, err := recDeviceAccess(ctx, tx, a, id)
	if err != nil {
		return r.PrepareLongUploadResult{}, err
	}
	p, err := recPolicy(ctx, tx, id, bind)
	if err != nil {
		return r.PrepareLongUploadResult{}, err
	}
	var existing recRow
	err = tx.GetContext(ctx, &existing, `SELECT id,public_id,bind_id,pipeline,fingerprint,config_revision,status,snapshot FROM recognition_task WHERE device_id=? AND request_id=?`, id, req.ID)
	if err == nil {
		if existing.Status == "uploading" {
			return r.PrepareLongUploadResult{}, r.ErrConflict
		}
		if existing.Bind != bind || existing.Fingerprint != req.SHA256 || existing.ConfigRevision != req.Revision || existing.Pipeline != r.PipelineAudioASRLLM {
			return r.PrepareLongUploadResult{}, r.ErrConflict
		}
		v, decErr := recDecode(existing)
		if decErr != nil {
			return r.PrepareLongUploadResult{}, decErr
		}
		if v.Task.PrimarySchemeID != "" && v.Task.PrimarySchemeID != req.SchemeID {
			return r.PrepareLongUploadResult{}, r.ErrConflict
		}
		return r.PrepareLongUploadResult{TaskKey: existing.ID, Task: v.PublicTask(), Fresh: false}, tx.Commit()
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return r.PrepareLongUploadResult{}, err
	}

	if err := r.ValidatePolicy(p, req.Revision); err != nil {
		return r.PrepareLongUploadResult{}, err
	}
	var targetBinding *r.Binding
	for i := range p.Schemes {
		if p.Schemes[i].ID == req.SchemeID {
			targetBinding = &p.Schemes[i]
			break
		}
	}
	if targetBinding == nil {
		return r.PrepareLongUploadResult{}, r.ErrConflict
	}
	matched, err := recLatestSchemes(ctx, tx, []r.Binding{*targetBinding}, true)
	if err != nil {
		return r.PrepareLongUploadResult{}, err
	}
	scheme := matched[0].Normalize()
	if scheme.EffectivePipeline() != r.PipelineAudioASRLLM {
		return r.PrepareLongUploadResult{}, r.ErrInvalid
	}

	// Enforce per-scheme and per-format byte caps (duration is unlimited).
	if req.FileBytes > scheme.Limits.MaxFileBytes {
		return r.PrepareLongUploadResult{}, r.ErrTooLarge
	}
	if fl := scheme.Limits.FormatLimits; fl != nil {
		var maxFormat int64
		switch req.Container {
		case "ogg":
			maxFormat = fl.OGG
		case "wav":
			maxFormat = fl.WAV
		}
		if maxFormat <= 0 {
			return r.PrepareLongUploadResult{}, r.ErrUnsupportedMedia
		}
		if req.FileBytes > maxFormat {
			return r.PrepareLongUploadResult{}, r.ErrTooLarge
		}
	}

	usage, err := recUsage(ctx, tx, id)
	if err != nil {
		return r.PrepareLongUploadResult{}, err
	}
	now := time.Now().UTC()
	publicID := recID()
	snap, err := r.NewASRSnapshot(id, publicID, req, p, scheme, usage, durationMS, now)
	if err != nil {
		return r.PrepareLongUploadResult{}, err
	}

	var resultExpires any
	if snap.Task.ResultExpiresAt != nil {
		resultExpires = utcStamp(*snap.Task.ResultExpiresAt)
	}
	res, err := tx.ExecContext(ctx, `INSERT INTO recognition_task(public_id,device_id,user_id,request_id,bind_id,pipeline,primary_scheme_id,media_type,media_count,file_bytes,duration_ms,fingerprint,config_revision,month,units,charged,status,snapshot,media,next_at,result_expires_at,created_at) VALUES(?,?,?,?,?,?,?,?,?,?,?, ?,?,?,1,TRUE,'uploading',?,NULL,NULL,?,?)`,
		publicID, id, ownerUserID, req.ID, bind, r.PipelineAudioASRLLM, scheme.ID, "audio", 1, req.FileBytes, durationMS, req.SHA256, req.Revision, usage.Month, recJSON(snap), resultExpires, utcStamp(now))
	if err != nil {
		return r.PrepareLongUploadResult{}, err
	}
	taskKey, err := res.LastInsertId()
	if err != nil {
		return r.PrepareLongUploadResult{}, err
	}

	mimeType := "audio/ogg"
	if req.Container == "wav" {
		mimeType = "audio/wav"
	}
	ret := scheme.EffectiveRetention()
	expiresAt := now
	if ret.MediaDays > 0 {
		expiresAt = now.Add(time.Duration(ret.MediaDays) * 24 * time.Hour)
	}
	prefix := strings.Trim(strings.TrimSpace(keyPrefix), "/")
	parts := []string{}
	if prefix != "" {
		parts = append(parts, prefix)
	}
	parts = append(parts, r.PipelineAudioASRLLM, now.Format("20060102"), id, publicID, "source", "01."+req.Container)
	objectKey := path.Join(parts...)

	mediaRes, err := tx.ExecContext(ctx, `INSERT INTO recognition_media(task_id,role,item_id,seq,media_type,container,codec,mime_type,storage_scope,object_key,file_bytes,sha256,duration_ms,width,height,expires_at,created_at) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,0,0,?,?)`,
		taskKey, r.MediaRoleSource, "", 1, "audio", req.Container, req.AudioFormat, mimeType, storageScope, objectKey, req.FileBytes, req.SHA256, durationMS, utcStamp(expiresAt), utcStamp(now))
	if err != nil {
		return r.PrepareLongUploadResult{}, err
	}
	mediaID, _ := mediaRes.LastInsertId()
	media := r.MediaRecord{
		ID:           mediaID,
		TaskID:       taskKey,
		Role:         r.MediaRoleSource,
		ItemID:       "",
		Seq:          1,
		MediaType:    "audio",
		Container:    req.Container,
		Codec:        req.AudioFormat,
		MimeType:     mimeType,
		StorageScope: storageScope,
		ObjectKey:    objectKey,
		FileBytes:    req.FileBytes,
		SHA256:       req.SHA256,
		DurationMS:   durationMS,
		ExpiresAt:    &expiresAt,
		CreatedAt:    now,
	}
	if err := tx.Commit(); err != nil {
		return r.PrepareLongUploadResult{}, err
	}
	return r.PrepareLongUploadResult{TaskKey: taskKey, Task: snap.PublicTask(), Media: media, Fresh: true}, nil
}

// imageDeviceContext reads the trusted device facts injected into image prompts.
// The platform stores no device location; only the user-set name and the
// device-reported board model are available.
func imageDeviceContext(ctx context.Context, tx *sqlx.Tx, id string, now time.Time) r.ImageContext {
	c := r.ImageContext{ReceivedAt: now}
	var name string
	if err := tx.GetContext(ctx, &name, `SELECT device_name FROM device_bind WHERE device_id=?`, id); err == nil {
		c.DeviceName = strings.TrimSpace(name)
	}
	var board sql.NullString
	if err := tx.GetContext(ctx, &board, `SELECT JSON_UNQUOTE(JSON_EXTRACT(profile,'$.hardware.board_model')) FROM device_profile WHERE device_id=?`, id); err == nil && board.Valid && board.String != "null" {
		c.DeviceType = strings.TrimSpace(board.String)
	}
	return c
}

// resolveImageScheme picks the target image scheme from the device's bindings.
// An empty schemeID selects the first bound, enabled image scheme.
func resolveImageScheme(ctx context.Context, tx *sqlx.Tx, p r.Policy, schemeID string) (r.Scheme, error) {
	if schemeID != "" {
		var target *r.Binding
		for i := range p.Schemes {
			if p.Schemes[i].ID == schemeID {
				target = &p.Schemes[i]
				break
			}
		}
		if target == nil {
			return r.Scheme{}, r.ErrConflict
		}
		matched, err := recLatestSchemes(ctx, tx, []r.Binding{*target}, true)
		if err != nil {
			return r.Scheme{}, err
		}
		sc := matched[0].Normalize()
		if sc.EffectivePipeline() != r.PipelineImageBatchLLM {
			return r.Scheme{}, r.ErrInvalid
		}
		return sc, nil
	}
	all, err := recLatestSchemes(ctx, tx, p.Schemes, false)
	if err != nil {
		return r.Scheme{}, err
	}
	for _, sc := range all {
		if sc.EffectivePipeline() == r.PipelineImageBatchLLM && sc.Enabled {
			return sc.Normalize(), nil
		}
	}
	return r.Scheme{}, r.ErrConflict
}

// PrepareImageBatchUpload transactionally validates idempotency, the policy
// revision, scheme limits and both monthly quotas, then reserves an 'uploading'
// task with one recognition_media row per image. Nothing is written when any
// check fails, so rejected batches never cost quota.
func (s *RecognitionStore) PrepareImageBatchUpload(ctx context.Context, a r.Actor, id string, req r.ImageBatchPrepare, storageScope string, keyPrefix string) (r.PrepareImageBatchResult, error) {
	tx, err := s.db.BeginTxx(ctx, nil)
	if err != nil {
		return r.PrepareImageBatchResult{}, err
	}
	defer tx.Rollback()

	bind, ownerUserID, _, err := recDeviceAccess(ctx, tx, a, id)
	if err != nil {
		return r.PrepareImageBatchResult{}, err
	}
	p, err := recPolicy(ctx, tx, id, bind)
	if err != nil {
		return r.PrepareImageBatchResult{}, err
	}
	var existing recRow
	err = tx.GetContext(ctx, &existing, `SELECT id,public_id,bind_id,pipeline,fingerprint,config_revision,status,snapshot FROM recognition_task WHERE device_id=? AND request_id=?`, id, req.ID)
	if err == nil {
		if existing.Status == "uploading" {
			return r.PrepareImageBatchResult{}, r.ErrConflict
		}
		if existing.Bind != bind || existing.Fingerprint != req.Fingerprint || existing.ConfigRevision != req.Revision || existing.Pipeline != r.PipelineImageBatchLLM {
			return r.PrepareImageBatchResult{}, r.ErrConflict
		}
		v, decErr := recDecode(existing)
		if decErr != nil {
			return r.PrepareImageBatchResult{}, decErr
		}
		if (req.SchemeID != "" && v.Task.PrimarySchemeID != req.SchemeID) || v.Task.Question != req.Question || v.Task.Trigger != req.Trigger {
			return r.PrepareImageBatchResult{}, r.ErrConflict
		}
		return r.PrepareImageBatchResult{TaskKey: existing.ID, Task: v.PublicTask(), Fresh: false}, tx.Commit()
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return r.PrepareImageBatchResult{}, err
	}

	if err := r.ValidatePolicy(p, req.Revision); err != nil {
		return r.PrepareImageBatchResult{}, err
	}
	scheme, err := resolveImageScheme(ctx, tx, p, req.SchemeID)
	if err != nil {
		return r.PrepareImageBatchResult{}, err
	}
	usage, err := recUsage(ctx, tx, id)
	if err != nil {
		return r.PrepareImageBatchResult{}, err
	}
	now := time.Now().UTC()
	publicID := recID()
	snap, err := r.NewImageSnapshot(id, publicID, r.ImageSnapshotRequest{
		ID: req.ID, Revision: req.Revision, Question: req.Question, Trigger: req.Trigger,
		Uploads: req.Uploads, Context: imageDeviceContext(ctx, tx, id, now),
	}, p, scheme, usage, now)
	if err != nil {
		return r.PrepareImageBatchResult{}, err
	}

	var resultExpires any
	if snap.Task.ResultExpiresAt != nil {
		resultExpires = utcStamp(*snap.Task.ResultExpiresAt)
	}
	res, err := tx.ExecContext(ctx, `INSERT INTO recognition_task(public_id,device_id,user_id,request_id,bind_id,pipeline,primary_scheme_id,media_type,media_count,file_bytes,duration_ms,fingerprint,config_revision,month,units,charged,status,snapshot,media,next_at,result_expires_at,created_at) VALUES(?,?,?,?,?,?,?,?,?,?,0,?,?,?,1,TRUE,'uploading',?,NULL,NULL,?,?)`,
		publicID, id, ownerUserID, req.ID, bind, r.PipelineImageBatchLLM, scheme.ID, "image", len(req.Uploads), snap.Task.FileBytes, req.Fingerprint, req.Revision, usage.Month, recJSON(snap), resultExpires, utcStamp(now))
	if err != nil {
		return r.PrepareImageBatchResult{}, err
	}
	taskKey, err := res.LastInsertId()
	if err != nil {
		return r.PrepareImageBatchResult{}, err
	}

	expiresAt := now
	if ret := scheme.EffectiveRetention(); ret.MediaDays > 0 {
		expiresAt = now.Add(time.Duration(ret.MediaDays) * 24 * time.Hour)
	}
	prefix := strings.Trim(strings.TrimSpace(keyPrefix), "/")
	media := make([]r.MediaRecord, 0, len(req.Uploads))
	for _, u := range req.Uploads {
		parts := []string{}
		if prefix != "" {
			parts = append(parts, prefix)
		}
		parts = append(parts, r.PipelineImageBatchLLM, now.Format("20060102"), id, publicID, "source", fmt.Sprintf("%02d.%s", u.Seq, r.ImageExt(u.Container)))
		objectKey := path.Join(parts...)
		mres, err := tx.ExecContext(ctx, `INSERT INTO recognition_media(task_id,role,item_id,seq,media_type,container,codec,mime_type,storage_scope,object_key,file_bytes,sha256,duration_ms,width,height,expires_at,created_at) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,0,?,?,?,?)`,
			taskKey, r.MediaRoleSource, "", u.Seq, "image", u.Container, "", u.MimeType, storageScope, objectKey, u.Bytes, u.SHA256, u.Width, u.Height, utcStamp(expiresAt), utcStamp(now))
		if err != nil {
			return r.PrepareImageBatchResult{}, err
		}
		mediaID, _ := mres.LastInsertId()
		exp := expiresAt
		media = append(media, r.MediaRecord{
			ID: mediaID, TaskID: taskKey, Role: r.MediaRoleSource, Seq: u.Seq, MediaType: "image",
			Container: u.Container, MimeType: u.MimeType, StorageScope: storageScope, ObjectKey: objectKey,
			FileBytes: u.Bytes, SHA256: u.SHA256, Width: u.Width, Height: u.Height, ExpiresAt: &exp, CreatedAt: now,
		})
	}
	if err := tx.Commit(); err != nil {
		return r.PrepareImageBatchResult{}, err
	}
	return r.PrepareImageBatchResult{TaskKey: taskKey, Task: snap.PublicTask(), Media: media, Fresh: true}, nil
}

// FinalizeLongUpload transitions an 'uploading' placeholder to 'queued' on OSS
// success, or marks it 'discarded' and releases quota/request_id on failure.
func (s *RecognitionStore) FinalizeLongUpload(ctx context.Context, taskKey int64, success bool) (r.Task, error) {
	tx, err := s.db.BeginTxx(ctx, nil)
	if err != nil {
		return r.Task{}, err
	}
	defer tx.Rollback()

	if !success {
		res, err := tx.ExecContext(ctx, `UPDATE recognition_task SET status='discarded',charged=FALSE,request_id=CONCAT('!',public_id) WHERE id=? AND status='uploading'`, taskKey)
		if err != nil {
			return r.Task{}, err
		}
		// Objects of a discarded reservation must not wait for the retention period.
		if n, _ := res.RowsAffected(); n == 1 {
			if err := expireTaskMedia(ctx, tx, taskKey); err != nil {
				return r.Task{}, err
			}
		}
		return r.Task{}, tx.Commit()
	}

	res, err := tx.ExecContext(ctx, `UPDATE recognition_task SET status='queued',next_at=UTC_TIMESTAMP(6) WHERE id=? AND status='uploading'`, taskKey)
	if err != nil {
		return r.Task{}, err
	}
	if n, _ := res.RowsAffected(); n != 1 {
		return r.Task{}, r.ErrConflict
	}
	var row recRow
	if err := tx.GetContext(ctx, &row, `SELECT id,public_id,snapshot FROM recognition_task WHERE id=?`, taskKey); err != nil {
		return r.Task{}, err
	}
	v, err := recDecode(row)
	if err != nil {
		return r.Task{}, err
	}
	return v.PublicTask(), tx.Commit()
}

// DeviceSegments returns paginated transcript segments (100/page) for a device's task.
func (s *RecognitionStore) DeviceSegments(ctx context.Context, a r.Actor, id, rid string, cursor int) ([]r.TranscriptSegment, error) {
	row, v, err := s.owned(ctx, a, id, rid)
	if err != nil {
		return nil, err
	}
	if v.Task.Pipeline != r.PipelineAudioASRLLM {
		return []r.TranscriptSegment{}, nil
	}
	var segs []r.TranscriptSegment
	err = s.db.SelectContext(ctx, &segs, `SELECT seq,speaker_id,start_ms,end_ms,content FROM recognition_transcript_segment WHERE task_id=? AND item_id='item_1' AND seq>? ORDER BY seq LIMIT 100`, row.ID, cursor)
	if segs == nil {
		segs = []r.TranscriptSegment{}
	}
	return segs, err
}

// UserRecords queries unified recognition records across the user's owned and
// shared devices with server-side cursor pagination (50/page, id < cursor ORDER BY id DESC),
// strictly enforcing owner_only isolation, active binding generation, and result expiry.
func (s *RecognitionStore) UserRecords(ctx context.Context, userID int64, f r.RecordFilter) ([]r.Task, error) {
	args := []any{userID, userID}
	where := []string{
		`t.status NOT IN ('uploading','discarded')`,
		`(t.result_expires_at IS NULL OR t.result_expires_at>UTC_TIMESTAMP(6))`,
		`(d.user_id=? OR (EXISTS (SELECT 1 FROM device_shares sh WHERE sh.device_id=d.device_id AND sh.binding_id=d.id AND sh.binding_revision=d.binding_revision AND sh.claimed_by=?) AND t.pipeline<>'audio_asr_llm' AND NOT EXISTS (SELECT 1 FROM JSON_TABLE(t.snapshot,'$.schemes[*]' COLUMNS(oo BOOLEAN PATH '$.owner_only')) jt WHERE jt.oo=TRUE)))`,
	}
	if f.Cursor > 0 {
		where = append(where, `t.id<?`)
		args = append(args, f.Cursor)
	}
	if f.DeviceID != "" {
		where = append(where, `t.device_id=?`)
		args = append(args, f.DeviceID)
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
	if f.MinDurationMS != nil {
		where = append(where, `t.duration_ms>=?`)
		args = append(args, *f.MinDurationMS)
	}
	if f.MaxDurationMS != nil {
		where = append(where, `t.duration_ms<=?`)
		args = append(args, *f.MaxDurationMS)
	}
	if f.StartTime != nil {
		where = append(where, `t.created_at>=?`)
		args = append(args, utcStamp(*f.StartTime))
	}
	if f.EndTime != nil {
		where = append(where, `t.created_at<=?`)
		args = append(args, utcStamp(*f.EndTime))
	}

	query := `SELECT t.id,t.public_id,t.snapshot FROM recognition_task t JOIN device_bind d ON d.device_id=t.device_id AND CONCAT(d.id,':',d.binding_revision)=t.bind_id AND d.user_id>0 WHERE ` +
		strings.Join(where, " AND ") + ` ORDER BY t.id DESC LIMIT 50`

	var rows []recRow
	if err := s.db.SelectContext(ctx, &rows, query, args...); err != nil {
		return nil, err
	}
	out := make([]r.Task, 0, len(rows))
	for _, row := range rows {
		v, err := recDecode(row)
		if err != nil {
			return nil, err
		}
		task := v.PublicTask()
		task.Cursor = row.ID
		out = append(out, task)
	}
	return out, nil
}

func (s *RecognitionStore) loadAuthorizedUserRecord(ctx context.Context, userID int64, publicID string) (recRow, recSnapshot, r.SchemeCapabilities, error) {
	var row struct {
		recRow
		OwnerID int64 `db:"owner_user_id"`
	}
	err := s.db.GetContext(ctx, &row, `SELECT t.id,t.public_id,t.device_id,t.bind_id,t.pipeline,t.status,t.snapshot,t.created_at,d.user_id AS owner_user_id FROM recognition_task t JOIN device_bind d ON d.device_id=t.device_id AND CONCAT(d.id,':',d.binding_revision)=t.bind_id AND d.user_id>0 WHERE t.public_id=? AND t.status NOT IN ('uploading','discarded') AND (t.result_expires_at IS NULL OR t.result_expires_at>UTC_TIMESTAMP(6))`, publicID)
	if errors.Is(err, sql.ErrNoRows) {
		return recRow{}, recSnapshot{}, r.SchemeCapabilities{}, r.ErrNotFound
	}
	if err != nil {
		return recRow{}, recSnapshot{}, r.SchemeCapabilities{}, err
	}
	v, err := recDecode(row.recRow)
	if err != nil {
		return recRow{}, recSnapshot{}, r.SchemeCapabilities{}, err
	}
	if row.OwnerID != userID {
		// Check share access; reject owner_only records strictly.
		if snapshotOwnerOnly(v) {
			return recRow{}, recSnapshot{}, r.SchemeCapabilities{}, r.ErrNotFound
		}
		var shared int
		err = s.db.GetContext(ctx, &shared, `SELECT COUNT(*) FROM device_shares sh JOIN device_bind d ON d.id=sh.binding_id AND d.binding_revision=sh.binding_revision WHERE sh.device_id=? AND sh.claimed_by=? AND CONCAT(d.id,':',d.binding_revision)=?`, row.DeviceID, userID, row.Bind)
		if err != nil {
			return recRow{}, recSnapshot{}, r.SchemeCapabilities{}, err
		}
		if shared == 0 {
			return recRow{}, recSnapshot{}, r.SchemeCapabilities{}, r.ErrNotFound
		}
	}
	caps := s.latestSchemeCapabilities(ctx, v)
	return row.recRow, v, caps, nil
}

// latestSchemeCapabilities reads the latest published scheme capabilities so
// administrators can toggle playback/download/export permissions immediately.
func (s *RecognitionStore) latestSchemeCapabilities(ctx context.Context, v recSnapshot) r.SchemeCapabilities {
	if len(v.Schemes) == 0 {
		return r.SchemeCapabilities{}
	}
	fallback := v.Schemes[0].Normalize().EffectiveCapabilities()
	var raw string
	err := s.db.GetContext(ctx, &raw, `SELECT v.snapshot FROM recognition_scheme s JOIN recognition_scheme_version v ON v.scheme_id=s.id AND v.version=s.version WHERE s.id=?`, v.Schemes[0].ID)
	if err != nil {
		return fallback
	}
	var latest r.Scheme
	if json.Unmarshal([]byte(raw), &latest) != nil {
		return fallback
	}
	return latest.Normalize().EffectiveCapabilities()
}

func (s *RecognitionStore) UserRecordDetail(ctx context.Context, userID int64, publicID string) (r.RecordDetail, error) {
	row, v, caps, err := s.loadAuthorizedUserRecord(ctx, userID, publicID)
	if err != nil {
		return r.RecordDetail{}, err
	}
	var mediaRows []r.MediaRecord
	if err := s.db.SelectContext(ctx, &mediaRows, `SELECT id,task_id,role,item_id,seq,media_type,container,codec,mime_type,storage_scope,object_key,file_bytes,sha256,duration_ms,width,height,expires_at,purged_at,created_at FROM recognition_media WHERE task_id=? ORDER BY role,seq`, row.ID); err != nil {
		return r.RecordDetail{}, err
	}
	now := time.Now().UTC()
	views := make([]r.MediaView, 0, len(mediaRows))
	for i := range mediaRows {
		normalizeMediaUTC(&mediaRows[i])
		m := mediaRows[i]
		avail := m.PurgedAt == nil && m.ObjectKey != "" && (m.ExpiresAt == nil || m.ExpiresAt.After(now))
		views = append(views, r.MediaView{
			MediaID:    m.ID,
			Role:       m.Role,
			ItemID:     m.ItemID,
			Seq:        m.Seq,
			MediaType:  m.MediaType,
			Container:  m.Container,
			Codec:      m.Codec,
			MimeType:   m.MimeType,
			FileBytes:  m.FileBytes,
			DurationMS: m.DurationMS,
			Width:      m.Width,
			Height:     m.Height,
			ExpiresAt:  m.ExpiresAt,
			Available:  avail,
		})
	}
	return r.RecordDetail{
		Task:         v.PublicTask(),
		Media:        views,
		Capabilities: caps,
	}, nil
}

func (s *RecognitionStore) UserRecordSegments(ctx context.Context, userID int64, publicID string, cursor int) ([]r.TranscriptSegment, error) {
	row, v, _, err := s.loadAuthorizedUserRecord(ctx, userID, publicID)
	if err != nil {
		return nil, err
	}
	if v.Task.Pipeline != r.PipelineAudioASRLLM || len(v.Task.Results) == 0 || v.Task.Results[0].ASR == nil || v.Task.Results[0].ASR.Status != "succeeded" {
		return nil, r.ErrNotFound
	}
	var segs []r.TranscriptSegment
	err = s.db.SelectContext(ctx, &segs, `SELECT seq,speaker_id,start_ms,end_ms,content FROM recognition_transcript_segment WHERE task_id=? AND item_id='item_1' AND seq>? ORDER BY seq LIMIT 100`, row.ID, cursor)
	if segs == nil {
		segs = []r.TranscriptSegment{}
	}
	return segs, err
}

func (s *RecognitionStore) UserRecordMedia(ctx context.Context, userID int64, publicID string, mediaID int64, _ string) (r.MediaRecord, r.Task, r.SchemeCapabilities, error) {
	row, v, caps, err := s.loadAuthorizedUserRecord(ctx, userID, publicID)
	if err != nil {
		return r.MediaRecord{}, r.Task{}, r.SchemeCapabilities{}, err
	}
	var m r.MediaRecord
	err = s.db.GetContext(ctx, &m, `SELECT id,task_id,role,item_id,seq,media_type,container,codec,mime_type,storage_scope,object_key,file_bytes,sha256,duration_ms,width,height,expires_at,purged_at,created_at FROM recognition_media WHERE id=? AND task_id=?`, mediaID, row.ID)
	if errors.Is(err, sql.ErrNoRows) {
		return r.MediaRecord{}, r.Task{}, r.SchemeCapabilities{}, r.ErrNotFound
	}
	if err != nil {
		return r.MediaRecord{}, r.Task{}, r.SchemeCapabilities{}, err
	}
	normalizeMediaUTC(&m)
	return m, v.PublicTask(), caps, nil
}

func (s *RecognitionStore) UserRecordExport(ctx context.Context, userID int64, publicID string, _ string) (r.Task, []r.TranscriptSegment, r.SchemeCapabilities, error) {
	row, v, caps, err := s.loadAuthorizedUserRecord(ctx, userID, publicID)
	if err != nil {
		return r.Task{}, nil, r.SchemeCapabilities{}, err
	}
	if v.Task.Pipeline != r.PipelineAudioASRLLM || len(v.Task.Results) == 0 || v.Task.Results[0].ASR == nil || v.Task.Results[0].ASR.Status != "succeeded" {
		return r.Task{}, nil, r.SchemeCapabilities{}, r.ErrNotFound
	}
	var segs []r.TranscriptSegment
	if err := s.db.SelectContext(ctx, &segs, `SELECT seq,speaker_id,start_ms,end_ms,content FROM recognition_transcript_segment WHERE task_id=? AND item_id='item_1' ORDER BY seq`, row.ID); err != nil {
		return r.Task{}, nil, r.SchemeCapabilities{}, err
	}
	return v.PublicTask(), segs, caps, nil
}

// CleanStaleUploads discards 'uploading' placeholders older than 90 seconds,
// releasing their monthly quota and request_id idempotency slot.
func (s *RecognitionStore) CleanStaleUploads(ctx context.Context) error {
	tx, err := s.db.BeginTxx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var ids []int64
	if err := tx.SelectContext(ctx, &ids, `SELECT id FROM recognition_task WHERE status='uploading' AND created_at<UTC_TIMESTAMP(6)-INTERVAL 90 SECOND ORDER BY id LIMIT 50 FOR UPDATE SKIP LOCKED`); err != nil {
		return err
	}
	for _, id := range ids {
		if _, err := tx.ExecContext(ctx, `UPDATE recognition_task SET status='discarded',charged=FALSE,request_id=CONCAT('!',public_id) WHERE id=? AND status='uploading'`, id); err != nil {
			return err
		}
		if err := expireTaskMedia(ctx, tx, id); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// expireTaskMedia makes every unpurged media row of a task due for purge now.
func expireTaskMedia(ctx context.Context, tx *sqlx.Tx, taskKey int64) error {
	_, err := tx.ExecContext(ctx, `UPDATE recognition_media SET expires_at=UTC_TIMESTAMP(6) WHERE task_id=? AND purged_at IS NULL`, taskKey)
	return err
}

// CleanExpiredResults removes transcript segments for tasks whose result_expires_at has passed.
func (s *RecognitionStore) CleanExpiredResults(ctx context.Context) error {
	var ids []int64
	if err := s.db.SelectContext(ctx, &ids, `SELECT DISTINCT s.task_id FROM recognition_transcript_segment s JOIN recognition_task t ON t.id=s.task_id WHERE t.result_expires_at IS NOT NULL AND t.result_expires_at<=UTC_TIMESTAMP(6) LIMIT 50`); err != nil {
		return err
	}
	for _, taskID := range ids {
		if _, err := s.db.ExecContext(ctx, `DELETE FROM recognition_transcript_segment WHERE task_id=?`, taskID); err != nil {
			return err
		}
	}
	return nil
}

// DueMediaPurge selects media objects belonging to storageScope that are past
// expires_at and whose parent task is in a terminal state (with 24h grace for unknown).
func (s *RecognitionStore) DueMediaPurge(ctx context.Context, storageScope string, limit int) ([]r.MediaRecord, error) {
	if storageScope == "" {
		return nil, nil
	}
	if limit <= 0 || limit > 100 {
		limit = 50
	}
	var rows []r.MediaRecord
	err := s.db.SelectContext(ctx, &rows, `SELECT m.id,m.task_id,m.role,m.item_id,m.seq,m.media_type,m.container,m.codec,m.mime_type,m.storage_scope,m.object_key,m.file_bytes,m.sha256,m.duration_ms,m.width,m.height,m.expires_at,m.purged_at,m.created_at
		FROM recognition_media m
		JOIN recognition_task t ON t.id=m.task_id
		WHERE m.purged_at IS NULL
		  AND m.expires_at IS NOT NULL
		  AND m.expires_at<=UTC_TIMESTAMP(6)
		  AND m.storage_scope=?
		  AND (t.status IN ('succeeded','partial_failed','failed','cancelled','discarded')
		       OR (t.status='unknown' AND COALESCE(t.lease_until,t.created_at)<=UTC_TIMESTAMP(6)-INTERVAL 24 HOUR))
		ORDER BY m.expires_at, m.id
		LIMIT ?`, storageScope, limit)
	for i := range rows {
		normalizeMediaUTC(&rows[i])
	}
	return rows, err
}

// MarkMediaPurged atomically marks an OSS object deleted comparing the snapshot
// object_key so a stale purge cannot clear a newer upload.
func (s *RecognitionStore) MarkMediaPurged(ctx context.Context, mediaID int64, objectKey string) error {
	_, err := s.db.ExecContext(ctx, `UPDATE recognition_media SET object_key='',purged_at=UTC_TIMESTAMP(6) WHERE id=? AND object_key=?`, mediaID, objectKey)
	return err
}

// Ensure compile-time conformance to UnifiedStore.
var _ r.UnifiedStore = (*RecognitionStore)(nil)
