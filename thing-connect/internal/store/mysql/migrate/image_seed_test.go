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
-- 2. 会议纪要（audio_asr_llm）的 owner_only 显式回填至方案草稿、发布版本与任务快照
--    （任务快照按 id 分批 LIMIT 500 执行，避免长锁表），同时代码保留 audio_asr_llm 硬编码兜底，
--    防止滚动升级或空 schemes 快照越权；图片方案由各自的 owner_only 字段驱动。
--
-- 回滚：本迁移无 DDL。回退二进制前先在后台停用识图方案并等待识图任务结束，
-- 旧版本会把遗留的识图任务标记为失败。预置方案可用
--   DELETE FROM recognition_scheme_version WHERE scheme_id IN ('image-general','image-wiki','image-scene');
--   DELETE FROM recognition_scheme WHERE id IN ('image-general','image-wiki','image-scene');
-- 移除（仅当没有任务引用它们）。owner_only 回填与旧版本行为一致，无需回滚。
-- 本文件的预置方案语句由 internal/store/mysql/migrate/image_seed_test.go 生成并校验，
-- 修改预置内容时运行 UPDATE_IMAGE_SEED=1 go test ./internal/store/mysql/migrate -run ImageSeed。

`

const imageOwnerOnlyBackfill = `UPDATE recognition_scheme SET draft = JSON_SET(draft, '$.owner_only', TRUE) WHERE pipeline = 'audio_asr_llm' AND (JSON_EXTRACT(draft, '$.owner_only') IS NULL OR JSON_UNQUOTE(JSON_EXTRACT(draft, '$.owner_only')) <> 'true');
UPDATE recognition_scheme_version v JOIN recognition_scheme s ON s.id = v.scheme_id SET v.snapshot = JSON_SET(v.snapshot, '$.owner_only', TRUE) WHERE s.pipeline = 'audio_asr_llm' AND (JSON_EXTRACT(v.snapshot, '$.owner_only') IS NULL OR JSON_UNQUOTE(JSON_EXTRACT(v.snapshot, '$.owner_only')) <> 'true');
UPDATE recognition_task SET snapshot = JSON_SET(snapshot, '$.schemes[0].owner_only', TRUE) WHERE pipeline = 'audio_asr_llm' AND JSON_EXTRACT(snapshot, '$.schemes[0]') IS NOT NULL AND (JSON_EXTRACT(snapshot, '$.schemes[0].owner_only') IS NULL OR JSON_UNQUOTE(JSON_EXTRACT(snapshot, '$.schemes[0].owner_only')) <> 'true') ORDER BY id LIMIT 500;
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
	if err != nil || len(statements) != 9 {
		t.Fatalf("statements=%d err=%v", len(statements), err)
	}
	if !isBatchedDML(statements[len(statements)-1]) {
		t.Fatalf("expected final recognition_task backfill statement to use batched ORDER BY id LIMIT, got: %s", statements[len(statements)-1])
	}
}

type fakeBatchConn struct {
	remaining []int64
	calls     int
}

type fakeRowsAffected int64

func (r fakeRowsAffected) LastInsertId() (int64, error) { return 0, nil }
func (r fakeRowsAffected) RowsAffected() (int64, error) { return int64(r), nil }

func (f *fakeBatchConn) ExecContext(context.Context, string, ...any) (sql.Result, error) {
	f.calls++
	if len(f.remaining) == 0 {
		return fakeRowsAffected(0), nil
	}
	n := f.remaining[0]
	f.remaining = f.remaining[1:]
	return fakeRowsAffected(n), nil
}

func (f *fakeBatchConn) GetContext(context.Context, any, string, ...any) error    { return nil }
func (f *fakeBatchConn) SelectContext(context.Context, any, string, ...any) error { return nil }

func TestExecIgnoreDupBatchedDMLLoopsUntilDrained(t *testing.T) {
	conn := &fakeBatchConn{remaining: []int64{500, 500, 42, 0}}
	stmt := "UPDATE recognition_task SET snapshot = JSON_SET(snapshot, '$.schemes[0].owner_only', TRUE) WHERE pipeline = 'audio_asr_llm' ORDER BY id LIMIT 500"
	if err := execIgnoreDup(context.Background(), conn, stmt); err != nil {
		t.Fatalf("batched DML failed: %v", err)
	}
	if conn.calls != 4 {
		t.Fatalf("expected 4 batch executions (500, 500, 42, 0), got %d", conn.calls)
	}
}
