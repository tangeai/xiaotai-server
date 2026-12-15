package admin

import (
	"context"
	"errors"
	"strconv"
	"strings"

	r "thing-connect/internal/recognition"
)

var ErrRecognitionStorageRequired = errors.New("为声音检测设置原声留存天数大于 0 前，请先在服务配置中启用 AI 识别私有对象存储")

type RecognitionMutation struct {
	DeviceID            string
	Allowed             bool
	Limit               int64
	MonthlyAudioSeconds *int64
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
	ReprocessRecord(context.Context, RecognitionReprocessMutation) (RecognitionAdminRecord, error)
}

type RecognitionService struct {
	store          RecognitionAdminStore
	storageEnabled func(context.Context) bool
}

func NewRecognitionService(s RecognitionAdminStore) *RecognitionService {
	return &RecognitionService{store: s}
}

func (s *RecognitionService) SetStorageChecker(fn func(context.Context) bool) {
	s.storageEnabled = fn
}

func (s *RecognitionService) State(c context.Context, id string) (r.State, error) {
	return s.store.State(c, id)
}

func (s *RecognitionService) Update(c context.Context, id string, on bool, limit int64, monthlyAudioSeconds *int64, rev int64, meta BoardRequestMeta) (r.State, error) {
	if strings.TrimSpace(id) == "" || !validBoardMeta(meta) || rev < 0 || limit < 0 || limit > 1000000 {
		return r.State{}, r.ErrInvalid
	}
	if monthlyAudioSeconds != nil && (*monthlyAudioSeconds < 0 || *monthlyAudioSeconds > 10000000) {
		return r.State{}, r.ErrInvalid
	}
	a := boardAudit(meta, "device.recognition.write", id, "", "")
	a.Resource = "device"
	return s.store.Update(c, RecognitionMutation{
		DeviceID:            id,
		Allowed:             on,
		Limit:               limit,
		MonthlyAudioSeconds: monthlyAudioSeconds,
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
