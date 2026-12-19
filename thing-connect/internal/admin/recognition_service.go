package admin

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"thing-connect/internal/objstore"
	r "thing-connect/internal/recognition"
)

var ErrRecognitionStorageRequired = errors.New("为声音检测设置原声留存天数大于 0 前，请先在服务配置中启用 AI 识别私有对象存储")

type RecognitionMutation struct {
	DeviceID            string
	Allowed             bool
	Limit               int64
	MonthlyAudioSeconds *int64
	MonthlyImageLimit   *int64
	ExpectedRevision    int64
	Audit               AuditEvent
}

type RecognitionSchemeMutation struct {
	Scheme         r.Scheme
	Action         string
	Revision       int64
	StorageEnabled bool
	Audit          AuditEvent
}

type RecognitionRecordFilter struct {
	DeviceID string
	UserID   int64
	Pipeline string
	SchemeID string
	Status   string
	Cursor   int64
}

type RecognitionAdminRecord struct {
	ID              int64            `json:"id"`
	PublicID        string           `json:"public_id"`
	DeviceID        string           `json:"device_id"`
	UserID          int64            `json:"user_id"`
	Pipeline        string           `json:"pipeline"`
	PrimarySchemeID string           `json:"primary_scheme_id"`
	MediaType       string           `json:"media_type"`
	MediaCount      int              `json:"media_count"`
	FileBytes       int64            `json:"file_bytes"`
	DurationMS      int64            `json:"duration_ms"`
	Status          string           `json:"status"`
	OwnerOnly       bool             `json:"owner_only"`
	Task            r.Task           `json:"task"`
	Calls           []map[string]any `json:"calls"`
	// Media lists image metadata (never URLs) for image_batch_llm records.
	Media []r.MediaView `json:"media,omitempty"`
}

type RecognitionRecordPage struct {
	Items      []RecognitionAdminRecord `json:"items"`
	NextCursor *int64                   `json:"next_cursor"`
}

type RecognitionReprocessMutation struct {
	TaskID int64
	Audit  AuditEvent
}

type RecognitionAdminStore interface {
	State(context.Context, string) (r.State, error)
	Update(context.Context, RecognitionMutation) (r.State, error)
	Schemes(context.Context) ([]r.Scheme, error)
	SaveScheme(context.Context, RecognitionSchemeMutation) (r.Scheme, error)
	Records(context.Context, RecognitionRecordFilter) (RecognitionRecordPage, error)
	RecordMedia(context.Context, int64, int64) (r.MediaRecord, bool, error)
	ReprocessRecord(context.Context, RecognitionReprocessMutation) (RecognitionAdminRecord, error)
}

type RecognitionService struct {
	store          RecognitionAdminStore
	storageEnabled func(context.Context) bool
	storageClient  func(context.Context) (*objstore.Client, error)
	auditor        func(context.Context, AuditEvent) error
}

func NewRecognitionService(s RecognitionAdminStore) *RecognitionService {
	return &RecognitionService{store: s}
}

func (s *RecognitionService) SetStorageChecker(fn func(context.Context) bool) {
	s.storageEnabled = fn
}

func (s *RecognitionService) SetStorageClient(fn func(context.Context) (*objstore.Client, error)) {
	s.storageClient = fn
}

func (s *RecognitionService) SetAuditor(fn func(context.Context, AuditEvent) error) {
	s.auditor = fn
}

func (s *RecognitionService) State(c context.Context, id string) (r.State, error) {
	return s.store.State(c, id)
}

func (s *RecognitionService) Update(c context.Context, id string, on bool, limit int64, monthlyAudioSeconds, monthlyImageLimit *int64, rev int64, meta BoardRequestMeta) (r.State, error) {
	if strings.TrimSpace(id) == "" || !validBoardMeta(meta) || rev < 0 || limit < 0 || limit > 1000000 {
		return r.State{}, r.ErrInvalid
	}
	if monthlyAudioSeconds != nil && (*monthlyAudioSeconds < 0 || *monthlyAudioSeconds > 10000000) {
		return r.State{}, r.ErrInvalid
	}
	if monthlyImageLimit != nil && (*monthlyImageLimit < 0 || *monthlyImageLimit > 10000000) {
		return r.State{}, r.ErrInvalid
	}
	a := boardAudit(meta, "device.recognition.write", id, "", "")
	a.Resource = "device"
	return s.store.Update(c, RecognitionMutation{
		DeviceID:            id,
		Allowed:             on,
		Limit:               limit,
		MonthlyAudioSeconds: monthlyAudioSeconds,
		MonthlyImageLimit:   monthlyImageLimit,
		ExpectedRevision:    rev,
		Audit:               a,
	})
}

func (s *RecognitionService) Schemes(c context.Context) ([]r.Scheme, error) {
	return s.store.Schemes(c)
}

func (s *RecognitionService) SaveScheme(c context.Context, v r.Scheme, action string, rev int64, meta BoardRequestMeta) (r.Scheme, error) {
	if !validBoardMeta(meta) || rev < 0 {
		return v, r.ErrInvalid
	}
	if action != "save" && action != "publish" && action != "status" {
		return v, r.ErrInvalid
	}
	storageOK := true
	if s.storageEnabled != nil {
		storageOK = s.storageEnabled(c)
	}
	if action == "save" {
		v = v.Normalize()
		if e := r.ValidateScheme(v); e != nil {
			return v, e
		}
		if v.EffectivePipeline() == r.PipelineAudioDirect && v.EffectiveRetention().MediaDays > 0 && !storageOK {
			return v, ErrRecognitionStorageRequired
		}
	}
	a := boardAudit(meta, "recognition.write", v.ID, "", "")
	a.Resource = "recognition_scheme"
	return s.store.SaveScheme(c, RecognitionSchemeMutation{Scheme: v, Action: action, Revision: rev, StorageEnabled: storageOK, Audit: a})
}

func (s *RecognitionService) Records(c context.Context, filter RecognitionRecordFilter) (RecognitionRecordPage, error) {
	if filter.Cursor < 0 || filter.UserID < 0 {
		return RecognitionRecordPage{}, r.ErrInvalid
	}
	if filter.Pipeline != "" && filter.Pipeline != r.PipelineAudioDirect && filter.Pipeline != r.PipelineAudioASRLLM && filter.Pipeline != r.PipelineImageBatchLLM {
		return RecognitionRecordPage{}, r.ErrInvalid
	}
	return s.store.Records(c, filter)
}

func (s *RecognitionService) ReprocessRecord(c context.Context, taskID int64, meta BoardRequestMeta) (RecognitionAdminRecord, error) {
	if strings.TrimSpace(meta.Reason) == "" {
		meta.Reason = "管理后台触发重新识别"
	}
	if taskID <= 0 || !validBoardMeta(meta) {
		return RecognitionAdminRecord{}, r.ErrInvalid
	}
	a := boardAudit(meta, "recognition.reprocess", strconv.FormatInt(taskID, 10), "", "")
	a.Resource = "recognition_task"
	return s.store.ReprocessRecord(c, RecognitionReprocessMutation{TaskID: taskID, Audit: a})
}

// RecordMediaURL issues a short-lived signed image URL for Admin inspection of
// non-owner-only image_batch_llm records. Owner-only records are strictly denied.
// Every issued URL is audited (actor, task_id, media_id) without recording the URL.
func (s *RecognitionService) RecordMediaURL(c context.Context, taskID, mediaID int64, meta BoardRequestMeta) (r.MediaURLResult, error) {
	if taskID <= 0 || mediaID <= 0 {
		return r.MediaURLResult{}, r.ErrInvalid
	}
	media, ownerOnly, err := s.store.RecordMedia(c, taskID, mediaID)
	if err != nil {
		return r.MediaURLResult{}, err
	}
	if ownerOnly {
		return r.MediaURLResult{}, r.ErrForbidden
	}
	if media.MediaType != "image" || media.Role != r.MediaRoleSource {
		return r.MediaURLResult{}, r.ErrNotFound
	}
	now := time.Now().UTC()
	if media.PurgedAt != nil || media.ObjectKey == "" || (media.ExpiresAt != nil && !media.ExpiresAt.After(now)) {
		return r.MediaURLResult{}, r.ErrMediaUnavailable
	}
	if s.storageClient == nil {
		return r.MediaURLResult{}, r.ErrStorageDisabled
	}
	client, err := s.storageClient(c)
	if err != nil || client == nil || !client.Enabled() {
		return r.MediaURLResult{}, r.ErrStorageDisabled
	}
	if media.StorageScope != "" && media.StorageScope != client.Scope() {
		return r.MediaURLResult{}, r.ErrMediaUnavailable
	}
	ttl := time.Duration(client.Config().SignedURLTTLSeconds) * time.Second
	if ttl <= 0 {
		ttl = 5 * time.Minute
	}
	u, exp, err := client.PresignGet(c, media.ObjectKey, ttl, "")
	if err != nil {
		return r.MediaURLResult{}, err
	}
	if s.auditor != nil {
		if strings.TrimSpace(meta.Reason) == "" {
			meta.Reason = "管理后台查看非主绑隐私识图原图"
		}
		detail, _ := json.Marshal(map[string]any{
			"task_id":  taskID,
			"media_id": mediaID,
			"seq":      media.Seq,
		})
		a := boardAudit(meta, "recognition.media.view", strconv.FormatInt(taskID, 10), "", string(detail))
		a.Resource = "recognition_task"
		if err := s.auditor(c, a); err != nil {
			return r.MediaURLResult{}, err
		}
	}
	return r.MediaURLResult{
		URL:       u,
		ExpiresAt: exp,
		Filename:  fmt.Sprintf("image-%d-%02d.%s", taskID, media.Seq, r.ImageExt(media.Container)),
		MimeType:  media.MimeType,
	}, nil
}
