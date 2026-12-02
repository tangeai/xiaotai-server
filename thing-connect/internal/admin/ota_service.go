package admin

import (
	"context"
	"errors"
	"io"
	"strings"
	"time"

	"github.com/google/uuid"

	"thing-connect/internal/ota"
)

type OTAFilter struct {
	Board, Chip, Status string
	Page, Size          int
}

var ErrOTAFamilyRollout = errors.New("请确认所有设备服务实例均已升级并上报固件来源匹配能力，再重试发布")

type OTAFleet interface {
	DeviceServersSupportOTAFamily(context.Context) (bool, error)
}

type OTACommandStore interface {
	ReleaseFamily(context.Context, string, int64) (string, error)
	Releases(context.Context, OTAFilter) ([]ota.Release, int, error)
	Devices(context.Context, OTAFilter) ([]ota.DeviceState, int, error)
	Create(context.Context, ota.Release, AuditEvent) error
	UpdateDraft(context.Context, ota.Release, int64, AuditEvent) error
	SetStatus(context.Context, string, string, int64, AuditEvent) error
	Delete(context.Context, string, int64, AuditEvent) error
}

type OTANotifier interface {
	Notify(context.Context, string) error
}

type OTAAuditor interface {
	Audit(context.Context, AuditEvent) error
}

type OTAService struct {
	fleet    OTAFleet
	store    OTACommandStore
	notifier OTANotifier
	audit    OTAAuditor
}

func NewOTAService(store OTACommandStore, n OTANotifier, a OTAAuditor, fleet OTAFleet) *OTAService {
	if store == nil || n == nil || a == nil || fleet == nil {
		panic("missing OTA admin dependency")
	}
	return &OTAService{store: store, notifier: n, audit: a, fleet: fleet}
}

func otaAudit(meta BoardRequestMeta, action, id string) (AuditEvent, error) {
	if !validBoardMeta(meta) || len(meta.Reason) > 255 {
		return AuditEvent{}, ota.ErrInvalid
	}
	a := boardAudit(meta, "ota."+action, id, "", "")
	a.Resource = "ota_firmware"
	return a, nil
}

func (s *OTAService) Save(ctx context.Context, id string, r ota.Release, rev int64, m BoardRequestMeta) (ota.Release, error) {
	if err := r.Validate(); err != nil {
		return ota.Release{}, err
	}
	create := id == ""
	action := "update"
	if create {
		id = uuid.NewString()
		action = "create"
	} else if rev < 1 {
		return ota.Release{}, ota.ErrInvalid
	}
	a, err := otaAudit(m, action, id)
	if err != nil {
		return ota.Release{}, err
	}
	r.ID = id
	r.PublishStatus = "draft"
	if create {
		r.Revision = 1
		err = s.store.Create(ctx, r, a)
	} else {
		r.Revision = rev + 1
		err = s.store.UpdateDraft(ctx, r, rev, a)
	}
	return r, err
}

func (s *OTAService) Status(ctx context.Context, id, status string, rev int64, m BoardRequestMeta) error {
	if rev < 1 {
		return ota.ErrInvalid
	}
	switch status {
	case "draft", "canary", "published", "offline":
	default:
		return ota.ErrInvalid
	}
	a, err := otaAudit(m, "status", id)
	if err != nil {
		return err
	}
	if status == "canary" || status == "published" {
		family, err := s.store.ReleaseFamily(ctx, id, rev)
		if err != nil {
			return err
		}
		if family != "" {
			supported, err := s.fleet.DeviceServersSupportOTAFamily(ctx)
			if err != nil || !supported {
				return ErrOTAFamilyRollout
			}
		}
	}
	a.After = marshalSafe(map[string]string{"publish_status": status})
	return s.store.SetStatus(ctx, id, status, rev, a)
}

func (s *OTAService) Delete(ctx context.Context, id string, rev int64, m BoardRequestMeta) error {
	if rev < 1 {
		return ota.ErrInvalid
	}
	a, err := otaAudit(m, "delete", id)
	if err != nil {
		return err
	}
	return s.store.Delete(ctx, id, rev, a)
}

func (s *OTAService) Notify(ctx context.Context, id string, m BoardRequestMeta) error {
	if !ota.ValidDeviceID(id) {
		return ota.ErrInvalid
	}
	a, err := otaAudit(m, "notify.request", id)
	if err != nil {
		return err
	}
	a.Resource = "device"
	if err = s.audit.Audit(ctx, a); err != nil {
		return err
	}
	err = s.notifier.Notify(ctx, id)
	a.Action = "ota.notify.result"
	a.Success = err == nil
	if err != nil {
		switch {
		case errors.Is(err, ota.ErrOffline):
			a.HTTPStatus = 409
		case errors.Is(err, ota.ErrUnbound):
			a.HTTPStatus = 410
		case errors.Is(err, ota.ErrTimeout):
			a.HTTPStatus = 504
		default:
			a.HTTPStatus = 502
		}
	}
	return errors.Join(err, s.audit.Audit(ctx, a))
}

func (s *OTAService) Releases(ctx context.Context, q OTAFilter) ([]ota.Release, int, error) {
	if !validOTAFilter(q) {
		return nil, 0, ota.ErrInvalid
	}
	return s.store.Releases(ctx, q)
}

func (s *OTAService) Devices(ctx context.Context, q OTAFilter) ([]ota.DeviceState, int, error) {
	if !validOTAFilter(q) {
		return nil, 0, ota.ErrInvalid
	}
	return s.store.Devices(ctx, q)
}

func validOTAFilter(q OTAFilter) bool {
	return q.Page >= 1 && q.Page <= 10000000 && q.Size >= 1 && q.Size <= 100 && len(strings.TrimSpace(q.Board)) <= 480 && len(q.Chip) <= 320
}

func (s *OTAService) Upload(ctx context.Context, bucket OTAFileStore, name string, data io.Reader, meta BoardRequestMeta) (UploadedFirmware, error) {
	a, err := otaAudit(meta, "upload", "")
	if err != nil {
		return UploadedFirmware{}, err
	}
	result, err := bucket.Save(ctx, name, data)
	if err != nil {
		return UploadedFirmware{}, err
	}
	a.ResourceID = result.SHA256
	return result, s.audit.Audit(ctx, a)
}

func (s *OTAService) authorizeUpload(ctx context.Context, b *otaBucket, name string, size int64, digest string, meta BoardRequestMeta) (firmwareForm, error) {
	audit, err := otaAudit(meta, "authorize_upload", digest)
	if err != nil {
		return firmwareForm{}, err
	}
	form, err := b.prepare(ctx, name, size, digest, time.Now())
	if err != nil {
		return firmwareForm{}, err
	}
	return form, s.audit.Audit(ctx, audit)
}
