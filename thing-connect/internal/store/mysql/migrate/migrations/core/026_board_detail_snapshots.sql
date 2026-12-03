CREATE TABLE IF NOT EXISTS board_detail_snapshots (
    board_id CHAR(36) NOT NULL PRIMARY KEY COMMENT '已公开开发板标识',
    detail_slug VARCHAR(80) CHARACTER SET utf8mb4 COLLATE utf8mb4_bin NOT NULL COMMENT '下架前的公开详情地址',
    document JSON NOT NULL COMMENT '最后一次上架期间的公开资料',
    updated_at DATETIME(6) NOT NULL COMMENT '公开资料的最后更新时间',
    UNIQUE KEY uq_board_snapshot_slug (detail_slug)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci COMMENT='官网下架开发板详情快照';
