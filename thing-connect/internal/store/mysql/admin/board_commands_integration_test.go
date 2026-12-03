package adminmysql

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	adminapp "thing-connect/internal/admin"
	"thing-connect/internal/boardcatalog"
	mysqlstore "thing-connect/internal/store/mysql"
	mysqlmigrate "thing-connect/internal/store/mysql/migrate"
	"thing-connect/internal/testenv"
)

func TestBoardCommandsPersistRowsAndAudit(t *testing.T) {
	cfg := testenv.LoadConfigOrSkip(t, "../../../../tests/testdata/config.yaml")
	sqlDB := testenv.OpenDBOrSkip(t, cfg)
	t.Cleanup(func() { _ = sqlDB.Close() })
	if err := mysqlmigrate.Migrate(sqlDB); err != nil {
		t.Fatalf("Migrate: %v", err)
	}
	if err := mysqlmigrate.MigrateAdmin(sqlDB); err != nil {
		t.Fatalf("MigrateAdmin: %v", err)
	}

	ctx := context.Background()
	suffix := fmt.Sprintf("%d", time.Now().UnixNano())
	id := "board-" + suffix
	t.Cleanup(func() {
		_, _ = sqlDB.Exec(`DELETE FROM admin_audit_log WHERE resource_type='board_resource' AND resource_id=?`, id)
		_, _ = sqlDB.Exec(`DELETE FROM board_detail_snapshots WHERE board_id=?`, id)
		_, _ = sqlDB.Exec(`DELETE FROM board_resources WHERE id=?`, id)
	})
	store := NewBoardCommandStore(sqlDB)
	board := boardcatalog.Board{ID: id, Vendor: "厂商", Name: "音视频板", Model: "MODEL-" + suffix, Chip: "ESP32-S3", Summary: "用于测试实时音视频。", Capabilities: []string{"实时音视频"}, AdaptationStatus: "ready", ImageURL: "https://cdn.example.com/board.webp", DetailSlug: "board-" + suffix, SortOrder: 10, PublishStatus: "draft", Revision: 1, CreatedBy: 1, UpdatedBy: 1}
	audit := adminapp.AuditEvent{AdminUserID: 1, RequestID: "board-test", Method: "POST", Path: "/test", HTTPStatus: 200, Action: "board.create", Resource: "board_resource", ResourceID: id, Reason: "integration test", Success: true}
	created, err := store.Create(ctx, adminapp.BoardMutation{Board: board, Audit: audit})
	if err != nil {
		t.Fatal(err)
	}
	if created.Revision != 1 || created.PublishStatus != "draft" {
		t.Fatalf("created board = %+v", created)
	}

	created.Name = "音视频开发板"
	created.UpdatedBy = 1
	updated, err := store.Update(ctx, adminapp.BoardMutation{Board: created, ExpectedRevision: 1, Audit: audit})
	if err != nil {
		t.Fatal(err)
	}
	if updated.Name != "音视频开发板" || updated.Revision != 2 {
		t.Fatalf("updated board = %+v", updated)
	}

	published, err := store.SetStatus(ctx, adminapp.BoardStatusMutation{ID: id, Status: "published", ExpectedRevision: 2, UpdatedBy: 1, Audit: audit})
	if err != nil {
		t.Fatal(err)
	}
	if published.PublishStatus != "published" || published.Revision != 3 || published.PublishedAt == nil {
		t.Fatalf("published board = %+v", published)
	}
	publicBoards, err := mysqlstore.NewBoardCatalogStore(sqlDB).ListPublished(ctx, 100)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, item := range publicBoards {
		found = found || item.ID == id
	}
	if !found {
		t.Fatal("published board not visible in public catalog")
	}

	catalog := mysqlstore.NewBoardCatalogStore(sqlDB)
	audit.Action = "board.status"
	offline, err := store.SetStatus(ctx, adminapp.BoardStatusMutation{ID: id, Status: "offline", ExpectedRevision: 3, UpdatedBy: 1, Audit: audit})
	if err != nil {
		t.Fatal(err)
	}
	offline.Name = "下架后编辑"
	private, err := store.Update(ctx, adminapp.BoardMutation{Board: offline, ExpectedRevision: 4, Audit: audit})
	if err != nil {
		t.Fatal(err)
	}
	// Older servers allowed changing the private copy's URL after unpublishing.
	privateSlug := "private-" + suffix
	if _, err = sqlDB.Exec("UPDATE board_resources SET detail_slug=? WHERE id=?", privateSlug, id); err != nil {
		t.Fatal(err)
	}
	if _, err = sqlDB.Exec("DELETE FROM board_detail_snapshots WHERE board_id=?", id); err != nil {
		t.Fatal(err)
	}
	replayBackfill := func(t *testing.T) {
		t.Helper()
		if _, err := sqlDB.Exec("DELETE FROM schema_migrations WHERE component='admin' AND version IN (8,9)"); err != nil {
			t.Fatal(err)
		}
		if err := mysqlmigrate.MigrateAdmin(sqlDB); err != nil {
			t.Fatal(err)
		}
	}
	t.Run("reassigned URL stays with its current owner", func(t *testing.T) {
		owner := board
		owner.ID = "owner-" + suffix
		owner.Model = "owner-model-" + suffix
		ownerAudit := audit
		ownerAudit.ResourceID = owner.ID
		t.Cleanup(func() {
			_, _ = sqlDB.Exec("DELETE FROM admin_audit_log WHERE resource_type='board_resource' AND resource_id=?", owner.ID)
			_, _ = sqlDB.Exec("DELETE FROM board_resources WHERE id=?", owner.ID)
		})
		current, err := store.Create(ctx, adminapp.BoardMutation{Board: owner, Audit: ownerAudit})
		if err != nil {
			t.Fatal(err)
		}
		_, err = store.SetStatus(ctx, adminapp.BoardStatusMutation{ID: current.ID, Status: "published", ExpectedRevision: current.Revision, UpdatedBy: 1, Audit: ownerAudit})
		if err != nil {
			t.Fatal(err)
		}
		replayBackfill(t)
		if b, err := catalog.PublishedBySlug(ctx, board.DetailSlug); err != nil || b.ID != current.ID {
			t.Fatalf("reassigned URL owner=%q err=%v", b.ID, err)
		}
		if _, err := catalog.PublishedBySlug(ctx, privateSlug); !errors.Is(err, boardcatalog.ErrNotFound) {
			t.Fatal("unpublished replacement address exposed", err)
		}
	})
	replayBackfill(t)
	view, err := catalog.Snapshot(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, b := range view.Listed {
		if b.ID == id {
			t.Fatal("offline board still listed")
		}
	}
	old, err := catalog.PublishedBySlug(ctx, board.DetailSlug)
	if err != nil || old.Name != published.Name || view.Details[board.DetailSlug].Name != published.Name {
		t.Fatal("missing last public detail", err)
	}
	if _, err = catalog.PublishedBySlug(ctx, privateSlug); !errors.Is(err, boardcatalog.ErrNotFound) {
		t.Fatal("unpublished replacement address exposed", err)
	}
	restored, err := boardByID(ctx, sqlDB, id, false)
	if err != nil || restored.DetailSlug != board.DetailSlug || restored.Revision != private.Revision+1 {
		t.Fatalf("restore public URL before republishing: slug=%q revision=%d err=%v", restored.DetailSlug, restored.Revision, err)
	}
	republished, err := store.SetStatus(ctx, adminapp.BoardStatusMutation{ID: id, Status: "published", ExpectedRevision: restored.Revision, UpdatedBy: 1, Audit: audit})
	if err != nil {
		t.Fatal(err)
	}
	now, err := catalog.PublishedBySlug(ctx, board.DetailSlug)
	if err != nil || now.Name != private.Name {
		t.Fatal("republish lost edits", err)
	}
	if err := store.Delete(ctx, adminapp.BoardDeleteMutation{ID: id, ExpectedRevision: republished.Revision, Audit: audit}); err != nil {
		t.Fatal(err)
	}
	if _, err = catalog.PublishedBySlug(ctx, board.DetailSlug); !errors.Is(err, boardcatalog.ErrNotFound) {
		t.Fatal("deleted detail remains", err)
	}
	var auditCount int
	if err := sqlDB.Get(&auditCount, `SELECT COUNT(*) FROM admin_audit_log WHERE resource_type='board_resource' AND resource_id=?`, id); err != nil || auditCount != 7 {
		t.Fatalf("audit count=%d err=%v", auditCount, err)
	}
}
