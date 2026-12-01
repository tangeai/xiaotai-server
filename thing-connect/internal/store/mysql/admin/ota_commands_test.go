package adminmysql

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"

	"thing-connect/internal/admin"
	"thing-connect/internal/ota"
	store "thing-connect/internal/store/mysql"
	"thing-connect/internal/store/mysql/migrate"
	"thing-connect/internal/testenv"
)

func TestOTALifecycle(t *testing.T) {
	cfg := testenv.LoadConfigOrSkip(t, "../../../../tests/testdata/config.yaml")
	db := testenv.OpenDBOrSkip(t, cfg)
	defer db.Close()
	if err := migrate.MigrateAdmin(db); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	id := uuid.NewString()
	model := "ota-" + id
	r := ota.Release{BuildNumber: 113, ID: id, Hardware: ota.Hardware{BoardModel: model, ChipModel: "chip"}, FirmwareVersion: "1.2.0", DownloadURL: "https://cdn.example.com/firmware.bin", Size: 3, SHA256: strings.Repeat("a", 64), Allowlist: []string{id}}
	a := admin.AuditEvent{Resource: "ota_firmware", ResourceID: id, AdminUserID: 1, Success: true, Reason: "OTA test"}
	defer db.Exec("DELETE FROM admin_audit_log WHERE resource_id=?", id)
	defer db.Exec("DELETE FROM ota_firmware_releases WHERE board_model=?", model)
	s := NewOTACommands(db)
	if err := s.Create(ctx, r, a); err != nil {
		t.Fatal(err)
	}
	dupe := r
	dupe.ID = uuid.NewString()
	if err := s.Create(ctx, dupe, a); !errors.Is(err, admin.ErrConflict) {
		t.Fatalf("duplicate: %v", err)
	}
	var wg sync.WaitGroup
	errs := make(chan error, 2)
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() { defer wg.Done(); errs <- s.SetStatus(ctx, id, "canary", 1, a) }()
	}
	wg.Wait()
	close(errs)
	success := 0
	for err := range errs {
		if err == nil {
			success++
		} else if !errors.Is(err, admin.ErrConflict) {
			t.Fatal(err)
		}
	}
	if success != 1 {
		t.Fatal("concurrent publish")
	}
	if err := s.Delete(ctx, id, 2, a); !errors.Is(err, admin.ErrConflict) {
		t.Fatalf("deleted live release: %v", err)
	}
	device := store.NewOTAStore(db)
	check := ota.CheckInput{Hardware: r.Hardware, FirmwareVersion: "1.0.0"}
	if _, err := device.CheckCandidates(ctx, id, check); !errors.Is(err, ota.ErrUnbound) {
		t.Fatal(err)
	}
	if _, err := db.Exec("INSERT INTO device_bind(device_id,user_id) VALUES(?,123)", id); err != nil {
		t.Fatal(err)
	}
	defer db.Exec("DELETE FROM device_bind WHERE device_id=?", id)
	defer db.Exec("DELETE FROM device_ota_state WHERE device_id=?", id)
	state := ota.StatusReport{Hardware: r.Hardware, CurrentVersion: "1.0.0", ReleaseID: id, TargetVersion: r.FirmwareVersion, Status: "downloading", Progress: 42}
	if err := device.RecordStatus(ctx, id, state); err != nil {
		t.Fatal(err)
	}
	rs, err := device.CheckCandidates(ctx, id, check)
	if err != nil || len(rs) != 1 || rs[0].Allowlist[0] != id {
		t.Fatalf("candidates %+v %v", rs, err)
	}
	states, total, err := s.Devices(ctx, admin.OTAFilter{Board: model, Page: 1, Size: 20})
	if err != nil || total != 1 || states[0].Progress != 42 || states[0].LastCheck == nil || states[0].TargetVersion != r.FirmwareVersion || states[0].TargetBuildNumber == nil || *states[0].TargetBuildNumber != 113 {
		t.Fatalf("state %+v %v", states, err)
	}
	// The same hardware and version can be published by independent repositories.
	dupe.FirmwareFamily = "team/repo"
	familyAudit := a
	familyAudit.ResourceID = dupe.ID
	defer db.Exec("DELETE FROM admin_audit_log WHERE resource_id=?", dupe.ID)
	if err = s.Create(ctx, dupe, familyAudit); err != nil {
		t.Fatal(err)
	}
	if err = s.SetStatus(ctx, dupe.ID, "published", 1, familyAudit); err != nil {
		t.Fatal(err)
	}
	for _, family := range []string{"", "TEAM/repo", "team/repo"} {
		check.FirmwareFamily = family
		rows, err := device.CheckCandidates(ctx, id, check)
		if err != nil {
			t.Fatal(err)
		}
		if family == "TEAM/repo" {
			if len(rows) != 0 {
				t.Fatal("matched different repository", rows)
			}
		} else if len(rows) != 1 || rows[0].FirmwareFamily != family {
			t.Fatal(family, rows)
		}
	}
	// A late report from the previous repository cannot repopulate the new attempt.
	if err = device.RecordStatus(ctx, id, state); err != nil {
		t.Fatal(err)
	}
	states, _, err = s.Devices(ctx, admin.OTAFilter{Board: model, Page: 1, Size: 20})
	if err != nil || len(states) != 1 || states[0].Status != "idle" || states[0].ReleaseID != "" || states[0].FirmwareFamily != dupe.FirmwareFamily {
		t.Fatal(states, err)
	}
	state.FirmwareFamily = dupe.FirmwareFamily
	state.ReleaseID = dupe.ID
	if err = device.RecordStatus(ctx, id, state); err != nil {
		t.Fatal(err)
	}
	states, _, err = s.Devices(ctx, admin.OTAFilter{Board: model, Page: 1, Size: 20})
	if err != nil || len(states) != 1 || states[0].FirmwareFamily != dupe.FirmwareFamily {
		t.Fatal(states, err)
	}
	// A replayed default-family check switches back; late named reports stay ignored.
	check.FirmwareFamily = ""
	if _, err = device.CheckCandidates(ctx, id, check); err != nil {
		t.Fatal(err)
	}
	if err = device.RecordStatus(ctx, id, state); err != nil {
		t.Fatal(err)
	}
	states, _, err = s.Devices(ctx, admin.OTAFilter{Board: model, Page: 1, Size: 20})
	if err != nil || len(states) != 1 || states[0].FirmwareFamily != "" || states[0].Status != "idle" || states[0].Progress != 0 {
		t.Fatal(states, err)
	}
	// A bound device may report before its first check.
	if _, err = db.Exec("DELETE FROM device_ota_state WHERE device_id=?", id); err != nil {
		t.Fatal(err)
	}
	if err = device.RecordStatus(ctx, id, state); err != nil {
		t.Fatal(err)
	}
	states, _, err = s.Devices(ctx, admin.OTAFilter{Board: model, Page: 1, Size: 20})
	if err != nil || len(states) != 1 || states[0].FirmwareFamily != dupe.FirmwareFamily || states[0].Progress != 42 {
		t.Fatal(states, err)
	}
	if _, err = db.Exec("DELETE FROM device_bind WHERE device_id=?", id); err != nil {
		t.Fatal(err)
	}
	if err = device.RecordStatus(ctx, id, state); !errors.Is(err, ota.ErrUnbound) {
		t.Fatal(err)
	}
	var count int
	if err = db.Get(&count, "SELECT COUNT(*) FROM admin_audit_log WHERE resource_id=?", id); err != nil || count != 2 {
		t.Fatalf("audit count %d %v", count, err)
	}
}
