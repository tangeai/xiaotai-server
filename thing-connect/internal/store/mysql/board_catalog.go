package mysql

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/jmoiron/sqlx"

	"thing-connect/internal/boardcatalog"
)

const boardColumns = `id,vendor,name,model,chip,summary,capabilities,adaptation_status,image_url,purchase_url,repository_url,firmware_url,web_flasher_url,flashing_guide_url,effect_video_url,detail_slug,sort_order,publish_status,revision,published_at,created_by,updated_by,created_at,updated_at`

type boardRow struct {
	boardcatalog.Board
	CapabilitiesJSON []byte `db:"capabilities"`
}

type BoardCatalogStore struct{ db *sqlx.DB }

func NewBoardCatalogStore(db *sqlx.DB) *BoardCatalogStore { return &BoardCatalogStore{db: db} }

func (s *BoardCatalogStore) ListPublished(ctx context.Context, limit int) ([]boardcatalog.Board, error) {
	if limit <= 0 || limit > boardcatalog.PublicLimit {
		limit = boardcatalog.PublicLimit
	}
	var rows []boardRow
	if err := s.db.SelectContext(ctx, &rows, `SELECT `+boardColumns+` FROM board_resources WHERE publish_status='published' ORDER BY sort_order,name,id LIMIT ?`, limit); err != nil {
		return nil, fmt.Errorf("list published boards: %w", err)
	}
	return decodeBoardRows(rows)
}

func (s *BoardCatalogStore) PublishedBySlug(ctx context.Context, slug string) (boardcatalog.Board, error) {
	// A republish moves the row between tables in one commit. Read both from one snapshot.
	tx, err := s.db.BeginTxx(ctx, &sql.TxOptions{ReadOnly: true, Isolation: sql.LevelRepeatableRead})
	if err != nil {
		return boardcatalog.Board{}, err
	}
	defer tx.Rollback()
	var row boardRow
	err = tx.GetContext(ctx, &row, `SELECT `+boardColumns+` FROM board_resources WHERE detail_slug=? AND publish_status='published'`, slug)
	if err == nil {
		return decodeBoardRow(row)
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return boardcatalog.Board{}, fmt.Errorf("get public board: %w", err)
	}
	var raw []byte
	err = tx.GetContext(ctx, &raw, `SELECT document FROM board_detail_snapshots WHERE detail_slug=?`, slug)
	if errors.Is(err, sql.ErrNoRows) {
		return boardcatalog.Board{}, boardcatalog.ErrNotFound
	}
	if err != nil {
		return boardcatalog.Board{}, err
	}
	return decodeBoardSnapshot(raw)
}

func decodeBoardSnapshot(raw []byte) (boardcatalog.Board, error) {
	var board boardcatalog.Board
	err := json.Unmarshal(raw, &board)
	if board.Capabilities == nil {
		board.Capabilities = []string{}
	}
	return board, err
}

func decodeBoardRows(rows []boardRow) ([]boardcatalog.Board, error) {
	boards := make([]boardcatalog.Board, 0, len(rows))
	for _, row := range rows {
		board, err := decodeBoardRow(row)
		if err != nil {
			return nil, err
		}
		boards = append(boards, board)
	}
	return boards, nil
}

func decodeBoardRow(row boardRow) (boardcatalog.Board, error) {
	board := row.Board
	if err := json.Unmarshal(row.CapabilitiesJSON, &board.Capabilities); err != nil {
		return boardcatalog.Board{}, fmt.Errorf("decode board capabilities: %w", err)
	}
	if board.Capabilities == nil {
		board.Capabilities = []string{}
	}
	return board, nil
}

func (s *BoardCatalogStore) DetailLinks(ctx context.Context) ([]boardcatalog.DetailLink, error) {
	var links []boardcatalog.DetailLink
	err := s.db.SelectContext(ctx, &links, `SELECT detail_slug,updated_at FROM board_resources WHERE publish_status='published' UNION ALL SELECT detail_slug,updated_at FROM board_detail_snapshots ORDER BY detail_slug`)
	return links, err
}

func (s *BoardCatalogStore) Snapshot(ctx context.Context) (boardcatalog.Snapshot, error) {
	var view boardcatalog.Snapshot
	tx, err := s.db.BeginTxx(ctx, &sql.TxOptions{ReadOnly: true, Isolation: sql.LevelRepeatableRead})
	if err != nil {
		return view, err
	}
	defer tx.Rollback()
	var rows []boardRow
	if err = tx.SelectContext(ctx, &rows, `SELECT `+boardColumns+` FROM board_resources WHERE publish_status='published' ORDER BY sort_order,name,id`); err != nil {
		return view, err
	}
	view.Listed, err = decodeBoardRows(rows)
	if err != nil {
		return view, err
	}
	view.Details = make(map[string]boardcatalog.Board, len(rows))
	for _, b := range view.Listed {
		view.Details[b.DetailSlug] = b
	}
	var archived [][]byte
	if err = tx.SelectContext(ctx, &archived, `SELECT document FROM board_detail_snapshots`); err != nil {
		return view, err
	}
	for _, raw := range archived {
		b, err := decodeBoardSnapshot(raw)
		if err != nil {
			return view, err
		}
		if _, exists := view.Details[b.DetailSlug]; exists {
			return view, fmt.Errorf("duplicate public board slug %q", b.DetailSlug)
		}
		view.Details[b.DetailSlug] = b
	}
	return view, tx.Commit()
}
