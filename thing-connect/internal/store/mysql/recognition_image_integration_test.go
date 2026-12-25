package mysql_test

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"thing-connect/internal/admin"
	r "thing-connect/internal/recognition"
	m "thing-connect/internal/store/mysql"
	adminmysql "thing-connect/internal/store/mysql/admin"
	mysqlmigrate "thing-connect/internal/store/mysql/migrate"
)

func TestImageRecognitionEndToEndMySQL(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()

	// Migration 038 is repeatable and seeds the 3 preset image schemes (disabled by default).
	if err := mysqlmigrate.Migrate(db); err != nil {
		t.Fatalf("repeat migrate failed: %v", err)
	}
	if err := mysqlmigrate.MigrateAdmin(db); err != nil {
		t.Fatalf("migrate admin failed: %v", err)
	}
	adminStore := adminmysql.NewRecognitionStore(db)
	adminSvc := admin.NewRecognitionService(adminStore)
	schemes, err := adminSvc.Schemes(ctx)
	if err != nil {
		t.Fatalf("list schemes: %v", err)
	}
	foundPresets := map[string]r.Scheme{}
	for _, sc := range schemes {
		if sc.EffectivePipeline() == r.PipelineImageBatchLLM {
			foundPresets[sc.ID] = sc
		}
	}
	for _, id := range []string{r.ImageSchemeGeneralID, r.ImageSchemeWikiID, r.ImageSchemeSceneID} {
		sc, ok := foundPresets[id]
		if !ok || sc.Enabled || !sc.OwnerOnly {
			t.Fatalf("preset %s unexpected: ok=%v sc=%+v", id, ok, sc)
		}
	}

	// Setup owner, shared guest, and bound device.
	ownerID := seedUser(t, db)
	guestID := seedUser(t, db)
	devID, _ := seedPool(t, db)
	res, err := db.Exec(`INSERT INTO device_bind(device_id,user_id,device_name,bind_time) VALUES(?,?,?,NOW())`, devID, ownerID, "客厅相机")
	if err != nil {
		t.Fatal(err)
	}
	bindDBID, _ := res.LastInsertId()
	defer func() {
		_, _ = db.Exec(`DELETE FROM recognition_media WHERE task_id IN (SELECT id FROM recognition_task WHERE device_id=?)`, devID)
		_, _ = db.Exec(`DELETE FROM recognition_call WHERE task_id IN (SELECT id FROM recognition_task WHERE device_id=?)`, devID)
		_, _ = db.Exec(`DELETE FROM recognition_outbox WHERE device_id=?`, devID)
		_, _ = db.Exec(`DELETE FROM recognition_task WHERE device_id=?`, devID)
		_, _ = db.Exec(`DELETE FROM recognition_device WHERE device_id=?`, devID)
		cleanBind(t, db, devID)
	}()
	shareDigest := sha256.Sum256([]byte("img-share-" + devID))
	if _, err := db.Exec(`INSERT INTO device_shares(token_digest,binding_id,binding_revision,device_id,owner_id,expires_at,claimed_by) VALUES(?,?,1,?,?,?,?)`,
		shareDigest[:], bindDBID, devID, ownerID, time.Now().Add(time.Hour).Unix(), guestID); err != nil {
		t.Fatal(err)
	}

	meta := admin.BoardRequestMeta{
		Actor:  admin.AccessIdentity{UserID: 1, Roles: []string{"super_admin"}},
		Reason: "启用 AI 识图方案",
	}
	// Enable preset general scheme (owner_only=true) and create a shared scheme (owner_only=false).
	gen := foundPresets[r.ImageSchemeGeneralID]
	gen.Enabled = true
	gen, err = adminSvc.SaveScheme(ctx, gen, "status", gen.Revision, meta)
	if err != nil {
		t.Fatalf("enable general scheme: %v", err)
	}
	defer func() {
		gen.Enabled = false
		_, _ = adminSvc.SaveScheme(ctx, gen, "status", gen.Revision, meta)
	}()
	sharedDraft := r.DefaultImageScheme()
	sharedDraft.ID = ""
	sharedDraft.Name = "客厅公共看图"
	sharedDraft.OwnerOnly = false
	sharedScheme, err := adminSvc.SaveScheme(ctx, sharedDraft, "save", 0, meta)
	if err != nil {
		t.Fatalf("create shared image scheme: %v", err)
	}
	defer func() {
		_, _ = db.Exec(`DELETE FROM recognition_scheme_version WHERE scheme_id=?`, sharedScheme.ID)
		_, _ = db.Exec(`DELETE FROM recognition_scheme WHERE id=?`, sharedScheme.ID)
	}()

	recStore := m.NewRecognitionStore(db)
	ownerActor := r.Actor{UserID: ownerID}
	devActor := r.Actor{DeviceID: devID}

	// Guest selects both image schemes, including the private-by-default preset.
	st, err := recStore.State(ctx, ownerActor, devID)
	if err != nil {
		t.Fatalf("owner state: %v", err)
	}
	st, err = recStore.SetSelection(ctx, r.Actor{UserID: guestID}, devID, true, []r.Binding{
		{ID: gen.ID, Version: gen.Version},
		{ID: sharedScheme.ID, Version: sharedScheme.Version},
	}, st.Policy.Revision)
	if err != nil {
		t.Fatalf("guest SetSelection: %v", err)
	}

	// Set tight monthly_image_limit=4 via admin so dual quota can be verified.
	imgLimit := int64(4)
	st, err = adminSvc.Update(ctx, devID, true, 10, nil, &imgLimit, st.Policy.Revision, meta)
	if err != nil || st.Policy.MonthlyImageLimit != 4 {
		t.Fatalf("admin update image limit: %+v err=%v", st.Policy, err)
	}

	// Negotiate image_batch_llm formats.
	neg, err := recStore.Negotiate(ctx, devActor, devID, r.NegotiateRequest{
		Pipelines: []string{r.PipelineImageBatchLLM},
		ImageFormats: []r.ImageFormatSpec{
			{Container: r.ContainerJPEG},
			{Container: r.ContainerPNG},
		},
	}, r.NegotiateRuntime{StorageEnabled: true, APIReady: true, VisionReady: true})
	if err != nil || !neg.Pipelines[r.PipelineImageBatchLLM].EffectiveEnabled || len(neg.Pipelines[r.PipelineImageBatchLLM].AcceptedImages) != 2 {
		t.Fatalf("negotiate image: %+v err=%v", neg, err)
	}

	// Prepare and finalize an owner_only 2-image batch.
	uploads2 := []r.ImageUpload{
		{Seq: 1, RawBytes: 1024, RawContainer: r.ContainerJPEG, RawSHA256: strings.Repeat("a", 64), SanitizedImage: r.SanitizedImage{ImageMeta: r.ImageMeta{Container: r.ContainerJPEG, MimeType: "image/jpeg", Width: 640, Height: 480}, Bytes: 1000, SHA256: strings.Repeat("1", 64)}},
		{Seq: 2, RawBytes: 2048, RawContainer: r.ContainerPNG, RawSHA256: strings.Repeat("b", 64), SanitizedImage: r.SanitizedImage{ImageMeta: r.ImageMeta{Container: r.ContainerPNG, MimeType: "image/png", Width: 800, Height: 600}, Bytes: 2000, SHA256: strings.Repeat("2", 64)}},
	}
	prep, err := recStore.PrepareImageBatchUpload(ctx, devActor, devID, r.ImageBatchPrepare{
		ID: "img-req-1", Revision: st.Policy.Revision, SchemeID: gen.ID,
		Question: "桌上有什么？", Trigger: r.TriggerVoice, Fingerprint: r.ImageBatchFingerprint(uploads2), Uploads: uploads2,
	}, "scope-1", "rec")
	if err != nil || !prep.Fresh || len(prep.Media) != 2 {
		t.Fatalf("prepare 1: %+v err=%v", prep, err)
	}
	if _, err := recStore.FinalizeLongUpload(ctx, prep.TaskKey, true); err != nil {
		t.Fatalf("finalize 1: %v", err)
	}

	// PoolFast must NOT claim image_batch_llm; PoolVision claims it with both media rows and trusted context.
	if fastWork, err := recStore.ClaimStagePool(ctx, r.PoolFast); !errors.Is(err, r.ErrNotFound) || fastWork != nil {
		t.Fatalf("PoolFast must not claim vision task: %+v %v", fastWork, err)
	}
	visionWork, err := recStore.ClaimStagePool(ctx, r.PoolVision)
	if err != nil || visionWork == nil || visionWork.Stage != r.StageVision || len(visionWork.Media) != 2 || visionWork.Question != "桌上有什么？" || visionWork.Context.DeviceName != "客厅相机" {
		t.Fatalf("PoolVision work: %+v err=%v", visionWork, err)
	}
	inTok, outTok := int64(500), int64(80)
	repIn, repOut := int64(100), int64(40)
	err = recStore.Complete(ctx, r.Completion{
		Work: *visionWork,
		Result: &r.Result{
			Summary: "客厅桌上有水杯", SpeechText: "桌上有水杯",
			Alarm: false, AlarmInfo: &r.Alarm{Level: r.AlarmLevelNone},
			Labels: []string{"水杯"}, Details: map[string]any{"answer": "一只水杯", "points": []string{"透明玻璃杯"}},
		},
		Usage:       r.CallUsage{Model: gen.Model, Input: &inTok, Output: &outTok},
		RepairUsage: &r.CallUsage{Model: gen.Model, Input: &repIn, Output: &repOut},
		Repaired:    true,
	})
	if err != nil {
		t.Fatalf("complete vision: %v", err)
	}

	// Usage accounts for image_count=2, vision_calls=1, and both vision + vision_repair tokens.
	stAfter, err := recStore.State(ctx, ownerActor, devID)
	if err != nil || stAfter.Usage.ImageCount != 2 || stAfter.Usage.VisionCalls != 1 || stAfter.Usage.InputTokens != 600 || stAfter.Usage.OutputTokens != 120 {
		t.Fatalf("usage after vision: %+v err=%v", stAfter.Usage, err)
	}

	// A missing share start cannot unlock a private image. Admin redaction is independent.
	ownerRecs, err := recStore.UserRecords(ctx, ownerID, r.RecordFilter{DeviceID: devID, Pipeline: r.PipelineImageBatchLLM})
	if err != nil || len(ownerRecs) != 1 {
		t.Fatalf("owner records: %d err=%v", len(ownerRecs), err)
	}
	guestRecs, err := recStore.UserRecords(ctx, guestID, r.RecordFilter{DeviceID: devID, Pipeline: r.PipelineImageBatchLLM})
	if err != nil || len(guestRecs) != 0 {
		t.Fatalf("guest must not see owner_only image record: %d err=%v", len(guestRecs), err)
	}
	// S8: shared guest calling UserRecordMedia on an owner_only image task must be denied.
	if _, _, _, err := recStore.UserRecordMedia(ctx, guestID, prep.Task.PublicID, prep.Media[0].ID, "inline"); !errors.Is(err, r.ErrNotFound) && !errors.Is(err, r.ErrForbidden) {
		t.Fatalf("guest must be denied owner_only image media: got err=%v", err)
	}
	// I2: audio_asr_llm tasks with missing schemes OR without owner_only (e.g. rolling upgrade / legacy row)
	// MUST remain hidden from shared guests in UserRecords & UserRecordDetail AND redacted for Admin.
	var bindGen string
	if err := db.Get(&bindGen, `SELECT CONCAT(id,':',binding_revision) FROM device_bind WHERE id=?`, bindDBID); err != nil {
		t.Fatal(err)
	}
	legacyEmptySnap := `{"task":{"public_id":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","request_id":"asr-empty-schemes","device_id":"` + devID + `","pipeline":"audio_asr_llm","status":"succeeded","results":[{"item_id":"item_1","name":"会议纪要","status":"succeeded","result":{"summary":"机密会议内容"}}]},"schemes":[]}`
	legacyOldBinSnap := `{"task":{"public_id":"bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb","request_id":"asr-old-bin","device_id":"` + devID + `","pipeline":"audio_asr_llm","status":"succeeded","results":[{"item_id":"item_1","name":"会议纪要","status":"succeeded","result":{"summary":"旧版二进制机密会议"}}]},"schemes":[{"scheme_id":"m1","pipeline":"audio_asr_llm","owner_only":false}]}`
	for _, row := range []struct{ pub, req, snap string }{
		{"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", "asr-empty-schemes", legacyEmptySnap},
		{"bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb", "asr-old-bin", legacyOldBinSnap},
	} {
		if _, err := db.Exec(`INSERT INTO recognition_task(public_id,device_id,user_id,request_id,bind_id,pipeline,primary_scheme_id,media_type,media_count,file_bytes,duration_ms,fingerprint,config_revision,month,units,charged,status,snapshot,created_at) VALUES(?,?,?,?,?,'audio_asr_llm','m1','audio',1,100,1000,'fp',1,'2026-12',1,TRUE,'succeeded',?,UTC_TIMESTAMP(6))`,
			row.pub, devID, ownerID, row.req, bindGen, row.snap); err != nil {
			t.Fatalf("insert legacy asr row %s: %v", row.req, err)
		}
	}
	guestASR, err := recStore.UserRecords(ctx, guestID, r.RecordFilter{DeviceID: devID, Pipeline: r.PipelineAudioASRLLM})
	if err != nil || len(guestASR) != 0 {
		t.Fatalf("guest must NEVER see audio_asr_llm rows even with empty schemes or owner_only=false: got %d err=%v", len(guestASR), err)
	}
	for _, pub := range []string{"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"} {
		if _, err := recStore.UserRecordDetail(ctx, guestID, pub); !errors.Is(err, r.ErrNotFound) && !errors.Is(err, r.ErrForbidden) {
			t.Fatalf("guest UserRecordDetail on legacy audio_asr_llm %s must be denied, got err=%v", pub, err)
		}
	}
	adminASRPage, err := adminSvc.Records(ctx, admin.RecognitionRecordFilter{DeviceID: devID, Pipeline: r.PipelineAudioASRLLM})
	if err != nil || len(adminASRPage.Items) != 2 {
		t.Fatalf("admin ASR records: len=%d err=%v", len(adminASRPage.Items), err)
	}
	for _, item := range adminASRPage.Items {
		if !item.OwnerOnly || item.Task.Results[0].Result != nil {
			t.Fatalf("admin legacy audio_asr_llm record must be owner_only and redacted: %+v", item)
		}
	}
	adminPage, err := adminSvc.Records(ctx, admin.RecognitionRecordFilter{DeviceID: devID, Pipeline: r.PipelineImageBatchLLM})
	if err != nil || len(adminPage.Items) != 1 || !adminPage.Items[0].OwnerOnly || adminPage.Items[0].Task.Question != "" || adminPage.Items[0].Task.Results[0].Result != nil || len(adminPage.Items[0].Media) != 2 {
		raw, _ := json.Marshal(adminPage)
		t.Fatalf("admin redacted record unexpected: %s err=%v", raw, err)
	}

	// Dual quota: 3 more images exceeds monthly_image_limit=4 (used 2 + 3 > 4).
	uploads3 := append(append([]r.ImageUpload(nil), uploads2...), r.ImageUpload{
		Seq: 3, RawBytes: 1024, RawContainer: r.ContainerJPEG, RawSHA256: strings.Repeat("c", 64),
		SanitizedImage: r.SanitizedImage{ImageMeta: r.ImageMeta{Container: r.ContainerJPEG, MimeType: "image/jpeg", Width: 640, Height: 480}, Bytes: 1000, SHA256: strings.Repeat("3", 64)},
	})
	if _, err := recStore.PrepareImageBatchUpload(ctx, devActor, devID, r.ImageBatchPrepare{
		ID: "img-req-quota", Revision: st.Policy.Revision, SchemeID: sharedScheme.ID,
		Trigger: r.TriggerManual, Fingerprint: r.ImageBatchFingerprint(uploads3), Uploads: uploads3,
	}, "scope-1", "rec"); !errors.Is(err, r.ErrQuota) {
		t.Fatalf("expected ErrQuota for monthly_image_limit, got %v", err)
	}

	// Failed finalize discards reservation, releases quota, and immediately expires media for purge.
	prepFail, err := recStore.PrepareImageBatchUpload(ctx, devActor, devID, r.ImageBatchPrepare{
		ID: "img-req-discard", Revision: st.Policy.Revision, SchemeID: sharedScheme.ID,
		Trigger: r.TriggerManual, Fingerprint: r.ImageBatchFingerprint(uploads2), Uploads: uploads2,
	}, "scope-1", "rec")
	if err != nil {
		t.Fatalf("prepare discard: %v", err)
	}
	if _, err := recStore.FinalizeLongUpload(ctx, prepFail.TaskKey, false); err != nil {
		t.Fatalf("finalize discard: %v", err)
	}
	due, err := recStore.DueMediaPurge(ctx, "scope-1", 50)
	if err != nil || len(due) < 2 {
		t.Fatalf("discarded batch media must enter DueMediaPurge immediately: %d err=%v", len(due), err)
	}

	// Shared (owner_only=false) record IS visible to guest and not redacted for admin.
	prepShared, err := recStore.PrepareImageBatchUpload(ctx, devActor, devID, r.ImageBatchPrepare{
		ID: "img-req-discard", Revision: st.Policy.Revision, SchemeID: sharedScheme.ID,
		Trigger: r.TriggerMotion, Fingerprint: r.ImageBatchFingerprint(uploads2), Uploads: uploads2,
	}, "scope-1", "rec")
	if err != nil {
		t.Fatalf("reusing discarded request_id must succeed: %v", err)
	}
	if _, err := recStore.FinalizeLongUpload(ctx, prepShared.TaskKey, true); err != nil {
		t.Fatalf("finalize shared: %v", err)
	}
	guestRecs, err = recStore.UserRecords(ctx, guestID, r.RecordFilter{DeviceID: devID, Pipeline: r.PipelineImageBatchLLM})
	if err != nil || len(guestRecs) != 1 {
		t.Fatalf("guest must see owner_only=false image record: %d err=%v", len(guestRecs), err)
	}
	if _, ownerOnly, err := adminStore.RecordMedia(ctx, prepShared.TaskKey, prepShared.Media[0].ID); err != nil || ownerOnly {
		t.Fatalf("shared record media must not be owner_only: ownerOnly=%v err=%v", ownerOnly, err)
	}
	// Claiming before the image was submitted opens the same image in list, detail and media.
	if _, err := db.Exec(`UPDATE device_shares SET claimed_at=(SELECT created_at FROM recognition_task WHERE public_id=?) WHERE token_digest=?`, prep.Task.PublicID, shareDigest[:]); err != nil {
		t.Fatal(err)
	}
	if records, err := recStore.UserRecords(ctx, guestID, r.RecordFilter{DeviceID: devID, Pipeline: r.PipelineImageBatchLLM}); err != nil || len(records) != 2 {
		t.Fatalf("shared images: %d %v", len(records), err)
	}
	if detail, err := recStore.UserRecordDetail(ctx, guestID, prep.Task.PublicID); err != nil || len(detail.Media) != 2 {
		t.Fatalf("guest detail: %v", err)
	}
	if _, _, _, err := recStore.UserRecordMedia(ctx, guestID, prep.Task.PublicID, prep.Media[0].ID, "inline"); err != nil {
		t.Fatalf("guest image: %v", err)
	}
	if _, err := db.Exec(`UPDATE recognition_task SET result_expires_at=UTC_TIMESTAMP(6)-INTERVAL 1 SECOND WHERE id=?`, prepShared.TaskKey); err != nil {
		t.Fatal(err)
	}
	if records, err := recStore.UserRecords(ctx, guestID, r.RecordFilter{DeviceID: devID, Pipeline: r.PipelineImageBatchLLM}); err != nil || len(records) != 1 || records[0].PublicID != prep.Task.PublicID {
		t.Fatalf("expired result still listed: %d %v", len(records), err)
	}
	if _, err := recStore.UserRecordDetail(ctx, guestID, prepShared.Task.PublicID); !errors.Is(err, r.ErrNotFound) {
		t.Fatalf("expired result in detail: %v", err)
	}
	if _, err := db.Exec(`DELETE FROM device_shares WHERE token_digest=?`, shareDigest[:]); err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := recStore.UserRecordMedia(ctx, guestID, prep.Task.PublicID, prep.Media[0].ID, "inline"); !errors.Is(err, r.ErrNotFound) {
		t.Fatalf("guest image after revocation: %v", err)
	}
	if _, err := recStore.State(ctx, r.Actor{UserID: guestID}, devID); !errors.Is(err, r.ErrForbidden) {
		t.Fatalf("guest config after revocation: %v", err)
	}
}
