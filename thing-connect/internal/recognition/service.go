package recognition

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"thing-connect/internal/objstore"
	"thing-connect/internal/workpoll"
)

var requestID = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)
var publicIDPattern = regexp.MustCompile(`^[0-9a-f]{32}$`)

type Service struct {
	store    Store
	unified  UnifiedStore
	provider Provider
	long     LongAudioProvider
	vision   VisionProvider
	notifier Notifier
	mu       sync.RWMutex
	config   Config
	storage  atomic.Pointer[objstore.Client]
	now      func() time.Time
}

func New(store Store, p Provider, c Config) *Service {
	s := &Service{store: store, provider: p, config: c, now: time.Now}
	if u, ok := store.(UnifiedStore); ok {
		s.unified = u
	}
	if lp, ok := p.(LongAudioProvider); ok {
		s.long = lp
	}
	if vp, ok := p.(VisionProvider); ok {
		s.vision = vp
	}
	disabled, _ := objstore.New(objstore.DefaultConfig())
	s.storage.Store(disabled)
	return s
}

func (s *Service) SetNotifier(n Notifier) { s.notifier = n }

func (s *Service) SetLongAudioProvider(lp LongAudioProvider) { s.long = lp }

// SetVisionProvider installs the multimodal model client used by image_batch_llm.
func (s *Service) SetVisionProvider(vp VisionProvider) { s.vision = vp }

func (s *Service) Configure(c Config) error {
	if e := c.Validate(); e != nil {
		return e
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.config = c
	return nil
}

// ConfigureStorage atomically replaces the private object storage client.
func (s *Service) ConfigureStorage(c objstore.Config) error {
	client, err := objstore.New(c)
	if err != nil {
		return err
	}
	s.storage.Store(client)
	return nil
}

func (s *Service) StorageClient() *objstore.Client { return s.storage.Load() }

func (s *Service) configCopy() Config { s.mu.RLock(); defer s.mu.RUnlock(); return s.config }

func (s *Service) State(c context.Context, a Actor, id string) (State, error) {
	v, e := s.store.State(c, a, id)
	if e != nil {
		return v, e
	}
	s.applyRuntimeAvailability(&v)
	return v, nil
}

func (s *Service) applyRuntimeAvailability(v *State) {
	cfg := s.configCopy()
	hasKey := strings.TrimSpace(cfg.APIKey) != ""
	hasASRKey := cfg.EffectiveASRAPIKey() != ""
	hasVisionKey := cfg.EffectiveVisionAPIKey() != ""
	hasStorage := s.StorageClient().Enabled()
	if !hasKey {
		v.EffectiveEnabled = false
	}
	for name, ps := range v.Pipelines {
		switch name {
		case PipelineAudioDirect:
			if !hasKey {
				ps.EffectiveEnabled = false
			}
		case PipelineAudioASRLLM:
			if !hasStorage || !hasASRKey || !hasKey {
				ps.EffectiveEnabled = false
			}
		case PipelineImageBatchLLM:
			if !hasStorage || !hasVisionKey || s.vision == nil {
				ps.EffectiveEnabled = false
			}
		}
		v.Pipelines[name] = ps
	}
}

func (s *Service) Types(c context.Context) ([]Scheme, error) {
	v, e := s.store.Types(c)
	for i := range v {
		v[i] = UserScheme(v[i])
	}
	return v, e
}

func (s *Service) SetSelection(c context.Context, a Actor, id string, on bool, b []Binding, rev int64) (State, error) {
	if a.UserID <= 0 || a.DeviceID != "" {
		return State{}, ErrForbidden
	}
	if rev < 0 || len(b) > MaxTypes || on && len(b) == 0 {
		return State{}, ErrInvalid
	}
	seen := map[string]bool{}
	for _, x := range b {
		if x.ID == "" || x.Version < 1 || seen[x.ID] {
			return State{}, ErrInvalid
		}
		seen[x.ID] = true
	}
	v, e := s.store.SetSelection(c, a, id, on, b, rev)
	if e != nil {
		return v, e
	}
	s.applyRuntimeAvailability(&v)
	return v, nil
}

// Negotiate validates device media capabilities, persists them on recognition_device,
// and returns negotiated format limits per requested pipeline.
func (s *Service) Negotiate(ctx context.Context, a Actor, id string, req NegotiateRequest) (NegotiateResponse, error) {
	if a.DeviceID != id || id == "" {
		return NegotiateResponse{}, ErrForbidden
	}
	if len(req.Pipelines) == 0 || len(req.Pipelines) > 8 {
		return NegotiateResponse{}, ErrInvalid
	}
	needsStorage := false
	for _, p := range req.Pipelines {
		switch p {
		case PipelineAudioASRLLM, PipelineImageBatchLLM:
			needsStorage = true
		case PipelineAudioDirect:
		default:
			return NegotiateResponse{}, ErrInvalid
		}
	}
	storageEnabled := s.StorageClient().Enabled()
	if needsStorage && !storageEnabled {
		return NegotiateResponse{}, ErrStorageDisabled
	}
	if s.unified == nil {
		return NegotiateResponse{}, ErrUnavailable
	}
	cfg := s.configCopy()
	return s.unified.Negotiate(ctx, a, id, req, NegotiateRuntime{
		StorageEnabled: storageEnabled,
		APIReady:       strings.TrimSpace(cfg.APIKey) != "" && cfg.EffectiveASRAPIKey() != "",
		VisionReady:    cfg.EffectiveVisionAPIKey() != "" && s.vision != nil,
	})
}

// Submit handles legacy audio_direct submissions (no explicit scheme_id).
func (s *Service) Submit(c context.Context, a Actor, id string, r Request) (Task, bool, error) {
	if a.DeviceID != id || id == "" {
		return Task{}, false, ErrForbidden
	}
	if !requestID.MatchString(r.ID) || r.Revision < 0 || r.MediaType != "audio" {
		return Task{}, false, ErrInvalid
	}
	data, err := prepareAudio(r)
	if err != nil {
		return Task{}, false, err
	}
	r.Data = data
	r.RejectNew = strings.TrimSpace(s.configCopy().APIKey) == ""
	sum := sha256.Sum256(r.Data)
	hash := hex.EncodeToString(sum[:])

	// When private OSS is configured and unified store is available, store source
	// audio in private OSS instead of MySQL MEDIUMBLOB.
	storage := s.StorageClient()
	if s.unified != nil && storage.Enabled() && !r.RejectNew {
		pubID := randomPublicID()
		now := s.now().UTC()
		key := storage.Key(PipelineAudioDirect, now.Format("20060102"), id, pubID, "source", "01.wav")
		uploadCtx, cancel := context.WithTimeout(c, 30*time.Second)
		putErr := storage.Put(uploadCtx, key, bytes.NewReader(r.Data), int64(len(r.Data)), "audio/wav")
		cancel()
		if putErr != nil {
			return Task{}, false, ErrUnavailable
		}
		media := &MediaRecord{
			Role:         MediaRoleSource,
			ItemID:       "",
			Seq:          1,
			MediaType:    "audio",
			Container:    "wav",
			Codec:        "pcm_s16le",
			MimeType:     "audio/wav",
			StorageScope: storage.Scope(),
			ObjectKey:    key,
			FileBytes:    int64(len(r.Data)),
			SHA256:       hash,
			DurationMS:   WAVDurationMS(r.Data),
			CreatedAt:    now,
		}
		task, fresh, err := s.unified.SubmitDirectWithMedia(c, a, id, r, hash, media)
		if err != nil || !fresh {
			// Best-effort cleanup of orphan OSS object when submission was rejected or replayed.
			delCtx, delCancel := context.WithTimeout(context.WithoutCancel(c), 5*time.Second)
			_ = storage.Delete(delCtx, key)
			delCancel()
		}
		return task, fresh, err
	}
	return s.store.Submit(c, a, id, r, hash)
}

// SubmitLongAudio handles explicit-scheme_id audio_asr_llm submissions with
// format verification, exact pure-Go duration measurement, transactional quota reservation,
// private OSS upload, and rollback-on-failure.
func (s *Service) SubmitLongAudio(ctx context.Context, a Actor, id string, req LongUploadRequest) (Task, bool, error) {
	if a.DeviceID != id || id == "" {
		return Task{}, false, ErrForbidden
	}
	if !requestID.MatchString(req.ID) || req.Revision < 0 || req.MediaType != "audio" || strings.TrimSpace(req.SchemeID) == "" || req.File == nil || req.FileBytes <= 0 {
		return Task{}, false, ErrInvalid
	}
	if req.FileBytes > MaxBatchMediaBytes {
		return Task{}, false, ErrTooLarge
	}
	storage := s.StorageClient()
	if !storage.Enabled() {
		return Task{}, false, ErrStorageDisabled
	}
	cfg := s.configCopy()
	if strings.TrimSpace(cfg.APIKey) == "" || cfg.EffectiveASRAPIKey() == "" {
		return Task{}, false, ErrUnavailable
	}
	if s.unified == nil || s.long == nil {
		return Task{}, false, ErrUnavailable
	}
	format, ok := normalizeLongAudioFormat(req.AudioFormat, req.Container, req.SampleRate, req.Channels)
	if !ok {
		return Task{}, false, ErrUnsupportedMedia
	}
	req.AudioFormat = format.Codec
	req.Container = format.Container
	req.SampleRate = format.SampleRateHz
	req.Channels = format.Channels

	durationMS, err := s.long.MeasureAudio(ctx, req.File, format)
	if err != nil {
		return Task{}, false, err
	}
	prep, err := s.unified.PrepareLongUpload(ctx, a, id, req, durationMS, storage.Scope(), storage.Config().KeyPrefix)
	if err != nil {
		return Task{}, false, err
	}
	if !prep.Fresh {
		return prep.Task, false, nil
	}

	if _, err := req.File.Seek(0, io.SeekStart); err != nil {
		_, _ = s.finalizeUpload(ctx, prep.TaskKey, false)
		return Task{}, false, ErrUnavailable
	}
	uploadCtx, cancel := context.WithTimeout(ctx, 45*time.Second)
	putErr := storage.Put(uploadCtx, prep.Media.ObjectKey, req.File, req.FileBytes, prep.Media.MimeType)
	cancel()
	if putErr != nil {
		_, _ = s.finalizeUpload(ctx, prep.TaskKey, false)
		return Task{}, false, ErrUnavailable
	}
	task, err := s.finalizeUpload(ctx, prep.TaskKey, true)
	if err != nil {
		delCtx, delCancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		_ = storage.Delete(delCtx, prep.Media.ObjectKey)
		delCancel()
		return Task{}, false, err
	}
	return task, true, nil
}

func (s *Service) finalizeUpload(ctx context.Context, taskKey int64, success bool) (Task, error) {
	fctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	return s.unified.FinalizeLongUpload(fctx, taskKey, success)
}

// SubmitImageBatch validates, sanitizes and stores one multi-image batch.
// Bad images are rejected before anything is reserved, so they never cost quota.
// The reservation, upload and finalize order mirrors SubmitLongAudio: any storage
// failure discards the reservation (releasing both quotas and the request id) and
// puts every possibly written object into the purge queue.
func (s *Service) SubmitImageBatch(ctx context.Context, a Actor, id string, req ImageBatchRequest) (Task, bool, error) {
	if a.DeviceID != id || id == "" {
		return Task{}, false, ErrForbidden
	}
	if !requestID.MatchString(req.ID) || req.Revision < 0 || len(req.Files) < 1 {
		return Task{}, false, ErrInvalid
	}
	question, err := NormalizeQuestion(req.Question)
	if err != nil {
		return Task{}, false, err
	}
	trigger, err := NormalizeTrigger(req.Trigger)
	if err != nil {
		return Task{}, false, err
	}
	storage := s.StorageClient()
	if !storage.Enabled() {
		return Task{}, false, ErrStorageDisabled
	}
	if s.unified == nil || s.vision == nil || s.configCopy().EffectiveVisionAPIKey() == "" {
		return Task{}, false, ErrUnavailable
	}
	uploads, err := PrepareImageUploads(req.Files)
	if err != nil {
		return Task{}, false, err
	}
	defer ReleaseImageUploads(uploads)

	prep, err := s.unified.PrepareImageBatchUpload(ctx, a, id, ImageBatchPrepare{
		ID: req.ID, Revision: req.Revision, SchemeID: strings.TrimSpace(req.SchemeID),
		Question: question, Trigger: trigger, Fingerprint: ImageBatchFingerprint(uploads), Uploads: uploads,
	}, storage.Scope(), storage.Config().KeyPrefix)
	if err != nil {
		return Task{}, false, err
	}
	if !prep.Fresh {
		return prep.Task, false, nil
	}
	if len(prep.Media) != len(uploads) {
		_, _ = s.finalizeUpload(ctx, prep.TaskKey, false)
		return Task{}, false, ErrUnavailable
	}

	if err := s.putImages(ctx, storage, uploads, prep.Media); err != nil {
		_, _ = s.finalizeUpload(ctx, prep.TaskKey, false)
		return Task{}, false, ErrUnavailable
	}
	task, err := s.finalizeUpload(ctx, prep.TaskKey, true)
	if err != nil {
		s.deleteObjects(ctx, storage, prep.Media)
		_, _ = s.finalizeUpload(ctx, prep.TaskKey, false)
		return Task{}, false, err
	}
	return task, true, nil
}

const imageUploadConcurrency = 3

// putImages uploads every image with bounded concurrency. On the first error it
// stops the rest, waits for in-flight writes and deletes whatever was written.
func (s *Service) putImages(ctx context.Context, storage *objstore.Client, uploads []ImageUpload, media []MediaRecord) error {
	uploadCtx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	sem := make(chan struct{}, imageUploadConcurrency)
	var (
		wg       sync.WaitGroup
		mu       sync.Mutex
		firstErr error
	)
	for i := range uploads {
		sem <- struct{}{}
		if uploadCtx.Err() != nil {
			<-sem
			break
		}
		wg.Add(1)
		go func(u ImageUpload, m MediaRecord) {
			defer wg.Done()
			defer func() { <-sem }()
			f, err := os.Open(u.Path)
			if err == nil {
				defer func() { _ = f.Close() }()
				err = storage.Put(uploadCtx, m.ObjectKey, f, u.Bytes, m.MimeType)
			}
			if err != nil {
				mu.Lock()
				if firstErr == nil {
					firstErr = err
					cancel()
				}
				mu.Unlock()
			}
		}(uploads[i], media[i])
	}
	wg.Wait()
	if firstErr == nil && uploadCtx.Err() != nil {
		firstErr = uploadCtx.Err()
	}
	if firstErr != nil {
		s.deleteObjects(ctx, storage, media)
	}
	return firstErr
}

// deleteObjects best-effort removes objects; leftovers are caught by media purge
// because discarded reservations expire their media rows immediately.
func (s *Service) deleteObjects(ctx context.Context, storage *objstore.Client, media []MediaRecord) {
	delCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancel()
	for _, m := range media {
		_ = storage.Delete(delCtx, m.ObjectKey)
	}
}

func normalizeLongAudioFormat(codec, container string, sampleRate, channels int) (AudioFormatSpec, bool) {
	c := strings.ToLower(strings.TrimSpace(codec))
	ct := strings.ToLower(strings.TrimSpace(container))
	if sampleRate == 0 {
		sampleRate = 16000
	}
	if channels == 0 {
		channels = 1
	}
	if sampleRate != 16000 || channels != 1 {
		return AudioFormatSpec{}, false
	}
	switch {
	case (c == "opus" && (ct == "" || ct == "ogg")):
		return AudioFormatSpec{Codec: "opus", Container: "ogg", SampleRateHz: 16000, Channels: 1}, true
	case ((c == "pcm_s16le" || c == "wav") && (ct == "" || ct == "wav")):
		return AudioFormatSpec{Codec: "pcm_s16le", Container: "wav", SampleRateHz: 16000, Channels: 1}, true
	default:
		return AudioFormatSpec{}, false
	}
}

func (s *Service) Get(c context.Context, a Actor, id, rid string) (Task, error) {
	return s.store.Get(c, a, id, rid)
}

func (s *Service) List(c context.Context, a Actor, id string, cursor int64) ([]Task, error) {
	return s.store.List(c, a, id, cursor)
}

// Audio returns TTS WAV audio for a device request, checking private OSS first
// and transparently falling back to legacy recognition_audio rows.
func (s *Service) Audio(c context.Context, a Actor, id, rid, item string) ([]byte, error) {
	if s.unified != nil {
		media, legacyBytes, err := s.unified.AudioMedia(c, a, id, rid, item)
		if err != nil {
			return nil, err
		}
		if media != nil && media.ObjectKey != "" {
			storage := s.StorageClient()
			if !storage.Enabled() || media.StorageScope != storage.Scope() {
				return nil, ErrNotFound
			}
			b, err := storage.GetBytes(c, media.ObjectKey, 12<<20)
			if errors.Is(err, objstore.ErrNotFound) {
				return nil, ErrNotFound
			}
			return b, err
		}
		if len(legacyBytes) > 0 {
			return legacyBytes, nil
		}
		return nil, ErrNotFound
	}
	return s.store.Audio(c, a, id, rid, item)
}

func (s *Service) DeviceSegments(ctx context.Context, a Actor, id, rid string, cursor int) ([]TranscriptSegment, error) {
	if a.DeviceID != id || id == "" {
		return nil, ErrForbidden
	}
	if cursor < 0 {
		return nil, ErrInvalid
	}
	if s.unified == nil {
		return nil, ErrUnavailable
	}
	return s.unified.DeviceSegments(ctx, a, id, rid, cursor)
}

func (s *Service) UserRecords(ctx context.Context, a Actor, filter RecordFilter) ([]Task, error) {
	if a.UserID <= 0 || a.DeviceID != "" {
		return nil, ErrForbidden
	}
	if filter.Cursor < 0 {
		return nil, ErrInvalid
	}
	if filter.Pipeline != "" && filter.Pipeline != PipelineAudioDirect && filter.Pipeline != PipelineAudioASRLLM && filter.Pipeline != PipelineImageBatchLLM {
		return nil, ErrInvalid
	}
	if filter.MinDurationMS != nil && *filter.MinDurationMS < 0 {
		return nil, ErrInvalid
	}
	if filter.MaxDurationMS != nil && *filter.MaxDurationMS < 0 {
		return nil, ErrInvalid
	}
	if filter.MinDurationMS != nil && filter.MaxDurationMS != nil && *filter.MinDurationMS > *filter.MaxDurationMS {
		return nil, ErrInvalid
	}
	if filter.StartTime != nil && filter.EndTime != nil && filter.StartTime.After(*filter.EndTime) {
		return nil, ErrInvalid
	}
	if s.unified == nil {
		return nil, ErrUnavailable
	}
	return s.unified.UserRecords(ctx, a.UserID, filter)
}

func (s *Service) UserRecordDetail(ctx context.Context, a Actor, publicID string) (RecordDetail, error) {
	if a.UserID <= 0 || a.DeviceID != "" {
		return RecordDetail{}, ErrForbidden
	}
	if !publicIDPattern.MatchString(publicID) {
		return RecordDetail{}, ErrInvalid
	}
	if s.unified == nil {
		return RecordDetail{}, ErrUnavailable
	}
	detail, err := s.unified.UserRecordDetail(ctx, a.UserID, publicID)
	if err != nil {
		return RecordDetail{}, err
	}
	// If private OSS is disabled, media cannot be signed/played/downloaded.
	storage := s.StorageClient()
	if !storage.Enabled() {
		for i := range detail.Media {
			detail.Media[i].Available = false
		}
		detail.Capabilities.PlaybackEnabled = false
		detail.Capabilities.DownloadAudioEnabled = false
		detail.Capabilities.ViewMediaEnabled = false
		detail.Capabilities.DownloadMediaEnabled = false
	}
	return detail, nil
}

func (s *Service) UserRecordSegments(ctx context.Context, a Actor, publicID string, cursor int) ([]TranscriptSegment, error) {
	if a.UserID <= 0 || a.DeviceID != "" {
		return nil, ErrForbidden
	}
	if !publicIDPattern.MatchString(publicID) || cursor < 0 {
		return nil, ErrInvalid
	}
	if s.unified == nil {
		return nil, ErrUnavailable
	}
	return s.unified.UserRecordSegments(ctx, a.UserID, publicID, cursor)
}

func (s *Service) UserRecordMediaURL(ctx context.Context, a Actor, publicID string, mediaID int64, disposition string) (MediaURLResult, error) {
	if a.UserID <= 0 || a.DeviceID != "" {
		return MediaURLResult{}, ErrForbidden
	}
	if !publicIDPattern.MatchString(publicID) || mediaID <= 0 {
		return MediaURLResult{}, ErrInvalid
	}
	if disposition == "" {
		disposition = "inline"
	}
	if disposition != "inline" && disposition != "attachment" {
		return MediaURLResult{}, ErrInvalid
	}
	if s.unified == nil {
		return MediaURLResult{}, ErrUnavailable
	}
	media, task, caps, err := s.unified.UserRecordMedia(ctx, a.UserID, publicID, mediaID, disposition)
	if err != nil {
		return MediaURLResult{}, err
	}
	isImage := media.MediaType == "image"
	if disposition == "inline" && ((!isImage && !caps.PlaybackEnabled) || (isImage && !caps.ViewMediaEnabled)) {
		return MediaURLResult{}, ErrForbidden
	}
	if disposition == "attachment" && ((!isImage && !caps.DownloadAudioEnabled) || (isImage && !caps.DownloadMediaEnabled)) {
		return MediaURLResult{}, ErrForbidden
	}
	now := s.now().UTC()
	if media.PurgedAt != nil || media.ObjectKey == "" || (media.ExpiresAt != nil && !media.ExpiresAt.After(now)) {
		return MediaURLResult{}, ErrNotFound
	}
	storage := s.StorageClient()
	if !storage.Enabled() || media.StorageScope != storage.Scope() {
		return MediaURLResult{}, ErrStorageDisabled
	}
	ttl := storage.Config().SignedURLTTL()
	if media.ExpiresAt != nil {
		remaining := media.ExpiresAt.Sub(now)
		if remaining <= 0 {
			return MediaURLResult{}, ErrNotFound
		}
		if remaining < ttl {
			ttl = remaining
		}
	}
	filename := mediaFilename(task, media)
	attachName := ""
	if disposition == "attachment" {
		attachName = filename
	}
	signedURL, expiresAt, err := storage.PresignGet(ctx, media.ObjectKey, ttl, attachName)
	if err != nil {
		return MediaURLResult{}, ErrUnavailable
	}
	return MediaURLResult{
		URL:       signedURL,
		ExpiresAt: expiresAt,
		Filename:  filename,
		MimeType:  media.MimeType,
	}, nil
}

func (s *Service) UserRecordExport(ctx context.Context, a Actor, publicID, format string) (ExportDocument, error) {
	if a.UserID <= 0 || a.DeviceID != "" {
		return ExportDocument{}, ErrForbidden
	}
	format = strings.ToLower(strings.TrimSpace(format))
	if !publicIDPattern.MatchString(publicID) || (format != "pdf" && format != "md" && format != "txt") {
		return ExportDocument{}, ErrInvalid
	}
	if s.unified == nil || s.long == nil {
		return ExportDocument{}, ErrUnavailable
	}
	task, segments, caps, err := s.unified.UserRecordExport(ctx, a.UserID, publicID, format)
	if err != nil {
		return ExportDocument{}, err
	}
	if format == "pdf" && !caps.ExportPDFEnabled {
		return ExportDocument{}, ErrForbidden
	}
	if (format == "md" || format == "txt") && !caps.ExportTextEnabled {
		return ExportDocument{}, ErrForbidden
	}
	return s.long.ExportDocument(ctx, format, task, segments)
}

func mediaFilename(task Task, media MediaRecord) string {
	ext := media.Container
	if ext == "" {
		ext = "bin"
	}
	stamp := task.CreatedAt.UTC().Format("20060102-150405")
	prefix := "recognition"
	if task.Pipeline == PipelineAudioASRLLM {
		prefix = "meeting-audio"
	} else if media.Role == MediaRoleTTSAudio {
		prefix = "recognition-tts"
	}
	shortID := task.PublicID
	if len(shortID) > 8 {
		shortID = shortID[:8]
	}
	if shortID == "" {
		shortID = task.ID
	}
	if media.MediaType == "image" {
		return fmt.Sprintf("image-%s-%s-%02d.%s", stamp, shortID, media.Seq, ImageExt(media.Container))
	}
	return fmt.Sprintf("%s-%s-%s.%s", prefix, stamp, shortID, ext)
}

// Run is owned and awaited by the composition root. It remains available for
// single-loop callers and tests; production wires RunFast/RunAsync/RunMaintenance/RunOutbox.
func (s *Service) Run(ctx context.Context) {
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	for {
		if ctx.Err() != nil {
			return
		}
		if err := s.step(ctx); err != nil && !errors.Is(err, context.Canceled) {
			slog.Error("recognition worker operation failed")
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}

var ErrClaimCancelled = errors.New("识别任务领取时已撤销")

// RunFast executes fast stages (audio_direct analysis/tts and audio_asr_llm summary).
func (s *Service) RunFast(ctx context.Context, workers int) {
	s.runPool(ctx, PoolFast, workers)
}

// RunAsync executes long-running async stages (audio_asr_llm asr_submit and asr_poll).
func (s *Service) RunAsync(ctx context.Context, workers int) {
	s.runPool(ctx, PoolAsync, workers)
}

// RunVision executes image_batch_llm multimodal stages in their own pool so slow
// image analysis can never delay realtime sound detection.
func (s *Service) RunVision(ctx context.Context, workers int) {
	s.runPool(ctx, PoolVision, workers)
}

const DefaultWorkerCount = 4

func (s *Service) runPool(ctx context.Context, pool string, workers int) {
	if workers <= 0 {
		workers = DefaultWorkerCount
	}
	workpoll.Run(ctx, workers, 500*time.Millisecond, nil, func(wake func()) (bool, error) {
		worked, err := s.stepPool(ctx, pool, wake)
		if err != nil && !errors.Is(err, context.Canceled) {
			slog.Error("recognition worker pool failed", "pool", pool)
		}
		return worked, err
	})
}

// RunOutbox delivers queued MQTT recognition notifications.
func (s *Service) RunOutbox(ctx context.Context) {
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	for {
		if ctx.Err() != nil {
			return
		}
		if s.notifier != nil {
			if err := s.publishEvents(ctx); err != nil && !errors.Is(err, context.Canceled) {
				slog.Error("recognition outbox publish failed")
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}

// RunMaintenance recovers expired leases, discards stale uploading placeholders,
// cleans expired results, and purges due private OSS media objects every 3s.
func (s *Service) RunMaintenance(ctx context.Context) {
	tick := time.NewTicker(3 * time.Second)
	defer tick.Stop()
	for {
		if ctx.Err() != nil {
			return
		}
		if err := s.MaintainOnce(ctx); err != nil && !errors.Is(err, context.Canceled) {
			slog.Error("recognition maintenance failed")
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}

// MaintainOnce runs one cycle of lease recovery, stale upload cleanup, result
// expiry cleanup, and private OSS media retention purge.
func (s *Service) MaintainOnce(ctx context.Context) error {
	if err := s.store.Recover(ctx); err != nil {
		return err
	}
	if s.unified == nil {
		return nil
	}
	if err := s.unified.CleanStaleUploads(ctx); err != nil {
		return err
	}
	if err := s.unified.CleanExpiredResults(ctx); err != nil {
		return err
	}
	return s.PurgeDueMedia(ctx)
}

// PurgeDueMedia physically deletes due OSS media objects belonging to the
// current storage_scope whose parent task is in a terminal state (or unknown > 24h).
func (s *Service) PurgeDueMedia(ctx context.Context) error {
	if s.unified == nil {
		return nil
	}
	storage := s.StorageClient()
	if !storage.Enabled() {
		return nil
	}
	due, err := s.unified.DueMediaPurge(ctx, storage.Scope(), 50)
	if err != nil {
		return err
	}
	for _, m := range due {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if m.ObjectKey != "" {
			delCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
			err := storage.Delete(delCtx, m.ObjectKey)
			cancel()
			if err != nil {
				slog.Warn("recognition media purge delete failed", "media_id", m.ID)
				continue
			}
		}
		markCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		_ = s.unified.MarkMediaPurged(markCtx, m.ID, m.ObjectKey)
		cancel()
	}
	return nil
}

// Stage timeouts bound upstream calls inside each worker pool.
const (
	modelCallTimeout   = 90 * time.Second
	summaryCallTimeout = 240 * time.Second
	asrCallTimeout     = 50 * time.Second
)

const (
	eventBatchSize      = 20
	eventPublishTimeout = 5 * time.Second
	eventLease          = eventBatchSize*eventPublishTimeout + 30*time.Second
	eventLeaseMargin    = 10 * time.Second
	eventStoreTimeout   = 10 * time.Second
)

// publishEvents delivers one claimed batch and stops acknowledging once the
// lease may have passed to another worker; those events are published again.
func (s *Service) publishEvents(ctx context.Context) error {
	deadline := s.now().Add(eventLease - eventLeaseMargin)
	claimCtx, cancel := context.WithTimeout(ctx, eventStoreTimeout)
	events, e := s.store.ClaimEvents(claimCtx, eventBatchSize, eventLease)
	cancel()
	if e != nil {
		return e
	}
	for _, v := range events {
		if !s.now().Before(deadline) {
			return nil
		}
		c, cancel := context.WithTimeout(ctx, eventPublishTimeout)
		err := s.notifier.Publish(c, v.DeviceID, v.Payload)
		cancel()
		if !s.now().Before(deadline) {
			return nil
		}
		c, cancel = context.WithTimeout(ctx, eventStoreTimeout)
		_, e = s.store.Deliver(c, v, err == nil)
		cancel()
		if e != nil {
			return e
		}
	}
	return nil
}

func (s *Service) step(ctx context.Context) error {
	if e := s.MaintainOnce(ctx); e != nil {
		return e
	}
	if s.notifier != nil {
		if e := s.publishEvents(ctx); e != nil {
			return e
		}
	}
	_, err := s.stepPool(ctx, "", func() {})
	return err
}

func (s *Service) stepPool(ctx context.Context, pool string, wake func()) (bool, error) {
	cfg := s.configCopy()
	switch pool {
	case PoolVision:
		if cfg.EffectiveVisionAPIKey() == "" || s.vision == nil {
			return false, nil
		}
	default:
		if strings.TrimSpace(cfg.APIKey) == "" && (pool != PoolAsync || cfg.EffectiveASRAPIKey() == "") {
			return false, nil
		}
	}
	var (
		w   *Work
		err error
	)
	if pool != "" && s.unified != nil {
		w, err = s.unified.ClaimStagePool(ctx, pool)
	} else {
		w, err = s.store.Claim(ctx)
	}
	if errors.Is(err, ErrClaimCancelled) {
		wake()
		return true, nil
	}
	if errors.Is(err, ErrNotFound) {
		return false, nil
	}
	if err != nil || w == nil {
		return false, err
	}
	wake()
	timeout := modelCallTimeout
	switch w.Stage {
	case "summary":
		timeout = summaryCallTimeout
	case "asr_submit", "asr_poll":
		timeout = asrCallTimeout
	case StageVision:
		timeout = visionStageTimeout
	}
	// A claimed call is already billable and is never retried blindly, so shutdown
	// lets it finish; the process stop timeout must cover stage execution.
	callCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), timeout)
	defer cancel()

	p, ok := PipelineFor(w.Pipeline)
	if !ok {
		p, _ = PipelineFor(PipelineAudioDirect)
	}
	done := p.Execute(callCtx, *w, StageDeps{
		Config:   cfg,
		Provider: s.provider,
		Long:     s.long,
		Vision:   s.vision,
		Storage:  s.StorageClient(),
		Now:      s.now,
	})
	finishCtx, finishCancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer finishCancel()
	for attempt := 1; ; attempt++ {
		err := s.store.Complete(finishCtx, done)
		if err == nil || attempt >= 3 || errors.Is(err, ErrConflict) || errors.Is(err, ErrNotFound) {
			return true, err
		}
		select {
		case <-finishCtx.Done():
			return true, err
		case <-time.After(time.Duration(attempt) * 100 * time.Millisecond):
		}
	}
}

func ValidateResult(raw []byte) (Result, error) {
	var wire struct {
		Summary string          `json:"summary"`
		Alarm   *bool           `json:"alarm"`
		Labels  json.RawMessage `json:"labels"`
		Details map[string]any  `json:"details"`
	}
	if len(raw) > 16000 || json.Unmarshal(raw, &wire) != nil || wire.Summary == "" || len([]rune(wire.Summary)) > 500 || wire.Alarm == nil || wire.Details == nil {
		return Result{}, ErrInvalid
	}
	labels := []string{}
	if err := json.Unmarshal(wire.Labels, &labels); err != nil || labels == nil {
		labels = []string{}
	}
	return Result{Summary: wire.Summary, Alarm: *wire.Alarm, Labels: labels[:min(len(labels), 32)], Details: wire.Details}, nil
}

func randomPublicID() string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		panic(err)
	}
	return hex.EncodeToString(b[:])
}
