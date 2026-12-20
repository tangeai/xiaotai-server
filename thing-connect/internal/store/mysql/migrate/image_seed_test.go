package migrate

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"

	"thing-connect/internal/recognition"
)

const imageMigrationPath = "migrations/core/038_image_recognition.sql"

const imageMigrationHeader = `-- AI 识图（image_batch_llm）一期数据迁移：只包含 DML，可重复执行，不改变表结构。
--
-- 1. 预置三个识图方案（通用看图、识物百科、场景描述）。固定 id + INSERT IGNORE：
--    已存在同 id 的方案（包括管理员改过的）不会被覆盖。预置方案默认停用，
--    管理员在「服务配置 → AI 识别 → 识别类型」中启用后才对用户可见。
-- 2. 会议纪要（audio_asr_llm）的 owner_only 显式回填至方案草稿、发布版本（本文件 DML）
--    与历史任务快照（由 migrate.go 中 core 38 显式按主键区间游标分批 500 行纯 DML 执行，
--    避免宽扫描长锁表）；同时代码保留 audio_asr_llm 硬编码兜底，图片方案由各自的 owner_only 字段驱动。
--
-- 回滚：本迁移虽无 DDL，但版本 38 写入 schema_migrations 账本后，仅识别至 core 37 的旧版本二进制
-- 会在启动预检（RequireSchemaCurrent）直接拒绝启动，不能只回退二进制。
-- 如需完整回滚版本：停服 -> 恢复迁移前数据库备份 -> 恢复旧版本二进制与静态资源 -> 先启 admin-server 再启业务服务。
-- 若仅需线上紧急止血：在管理后台停用所有 image_batch_llm 方案即可，无需回退数据库或二进制。
-- 本文件的预置方案语句由 internal/store/mysql/migrate/image_seed_test.go 生成并校验，
-- 修改预置内容时运行 UPDATE_IMAGE_SEED=1 go test ./internal/store/mysql/migrate -run ImageSeed。

`

const imageOwnerOnlyBackfill = `UPDATE recognition_scheme SET draft = JSON_SET(draft, '$.owner_only', TRUE) WHERE pipeline = 'audio_asr_llm' AND (JSON_EXTRACT(draft, '$.owner_only') IS NULL OR JSON_UNQUOTE(JSON_EXTRACT(draft, '$.owner_only')) <> 'true');
UPDATE recognition_scheme_version v JOIN recognition_scheme s ON s.id = v.scheme_id SET v.snapshot = JSON_SET(v.snapshot, '$.owner_only', TRUE) WHERE s.pipeline = 'audio_asr_llm' AND (JSON_EXTRACT(v.snapshot, '$.owner_only') IS NULL OR JSON_UNQUOTE(JSON_EXTRACT(v.snapshot, '$.owner_only')) <> 'true');
`

func marshalSeed(t *testing.T, v recognition.Scheme) string {
	t.Helper()
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		t.Fatal(err)
	}
	out := strings.TrimSpace(b.String())
	if strings.ContainsAny(out, "'\\") {
		t.Fatalf("seed %s contains a quote or backslash that would need SQL escaping", v.ID)
	}
	return out
}

func expectedImageMigration(t *testing.T) string {
	t.Helper()
	var b strings.Builder
	b.WriteString(imageMigrationHeader)
	for _, sc := range recognition.DefaultImageSchemes() {
		sc.Version, sc.Revision, sc.Enabled = 1, 1, false
		raw := marshalSeed(t, sc)
		fmt.Fprintf(&b, "INSERT IGNORE INTO recognition_scheme(id,revision,version,enabled,pipeline,media_type,draft) VALUES('%s',1,1,FALSE,'image_batch_llm','image','%s');\n", sc.ID, raw)
		fmt.Fprintf(&b, "INSERT IGNORE INTO recognition_scheme_version(scheme_id,version,snapshot) VALUES('%s',1,'%s');\n", sc.ID, raw)
	}
	b.WriteString(imageOwnerOnlyBackfill)
	return b.String()
}

// TestImageSeedMigrationMatchesTemplates keeps the seeded SQL identical to the
// Go templates the admin UI and tests use. Run with UPDATE_IMAGE_SEED=1 to rewrite it.
func TestImageSeedMigrationMatchesTemplates(t *testing.T) {
	want := expectedImageMigration(t)
	if os.Getenv("UPDATE_IMAGE_SEED") == "1" {
		if err := os.WriteFile(imageMigrationPath, []byte(want), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	got, err := migrationSQL.ReadFile(imageMigrationPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != want {
		t.Fatal("038_image_recognition.sql is out of date; run UPDATE_IMAGE_SEED=1 go test ./internal/store/mysql/migrate -run ImageSeed")
	}
	statements, err := statementsFromFiles(imageMigrationPath)
	if err != nil || len(statements) != 8 {
		t.Fatalf("statements=%d err=%v", len(statements), err)
	}
}

type fakePKCursorConn struct {
	ids      []int64
	updated  [][2]int64
	zeroRows bool
}

type fakeRowsAffected int64

func (r fakeRowsAffected) LastInsertId() (int64, error) { return 0, nil }
func (r fakeRowsAffected) RowsAffected() (int64, error) { return int64(r), nil }

func (f *fakePKCursorConn) GetContext(_ context.Context, dest any, query string, args ...any) error {
	out := dest.(*int64)
	if strings.Contains(query, "COALESCE(MAX(id), 0) FROM recognition_task") {
		if len(f.ids) == 0 {
			*out = 0
			return nil
		}
		*out = f.ids[len(f.ids)-1]
		return nil
	}
	cursor := args[0].(int64)
	maxID := args[1].(int64)
	limit := args[2].(int)
	var batchMax int64
	count := 0
	for _, id := range f.ids {
		if id > cursor && id <= maxID {
			batchMax = id
			count++
			if count >= limit {
				break
			}
		}
	}
	*out = batchMax
	return nil
}

func (f *fakePKCursorConn) ExecContext(_ context.Context, query string, args ...any) (sql.Result, error) {
	if !strings.Contains(query, "WHERE id > ? AND id <= ?") || !strings.Contains(query, "JSON_TYPE(JSON_EXTRACT(snapshot, '$.schemes[0]')) = 'OBJECT'") {
		return nil, fmt.Errorf("unexpected update SQL: %s", query)
	}
	f.updated = append(f.updated, [2]int64{args[0].(int64), args[1].(int64)})
	if f.zeroRows {
		return fakeRowsAffected(0), nil
	}
	return fakeRowsAffected(1), nil
}

func (f *fakePKCursorConn) SelectContext(context.Context, any, string, ...any) error { return nil }

func TestBackfillAudioASRTaskOwnerOnlyPKCursor(t *testing.T) {
	// Empty table: no UPDATE issued.
	empty := &fakePKCursorConn{}
	if err := backfillAudioASRTaskOwnerOnly(context.Background(), empty, 2); err != nil {
		t.Fatal(err)
	}
	if len(empty.updated) != 0 {
		t.Fatalf("empty table must not run UPDATE, got %+v", empty.updated)
	}

	// Sparse primary keys with RowsAffected == 0 (e.g. already backfilled or non-object rows):
	// cursor must still advance cleanly through every PK range without stalling or looping forever.
	sparse := &fakePKCursorConn{
		ids:      []int64{5, 10, 1000, 1005, 99999},
		zeroRows: true,
	}
	if err := backfillAudioASRTaskOwnerOnly(context.Background(), sparse, 2); err != nil {
		t.Fatal(err)
	}
	wantRanges := [][2]int64{{0, 10}, {10, 1005}, {1005, 99999}}
	if len(sparse.updated) != len(wantRanges) {
		t.Fatalf("ranges=%+v want=%+v", sparse.updated, wantRanges)
	}
	for i := range wantRanges {
		if sparse.updated[i] != wantRanges[i] {
			t.Fatalf("range[%d]=%v want=%v", i, sparse.updated[i], wantRanges[i])
		}
	}
}
