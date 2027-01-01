CREATE TABLE IF NOT EXISTS feature_usage_daily (
    stat_date DATE NOT NULL COMMENT '统计自然日（北京时间 YYYY-MM-DD）',
    feature_key VARCHAR(32) CHARACTER SET ascii COLLATE ascii_bin NOT NULL COMMENT '核心功能标识：ai_talk|voip_call|device_call',
    usage_count BIGINT UNSIGNED NOT NULL DEFAULT 0 COMMENT '当日累计使用次数',
    updated_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6) ON UPDATE CURRENT_TIMESTAMP(6) COMMENT '最后刷盘更新时间',
    PRIMARY KEY (stat_date, feature_key),
    KEY idx_feature_usage_key_date (feature_key, stat_date)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COMMENT='核心功能按日（北京时间）轻量使用次数聚合';

ALTER TABLE call_rooms ADD KEY idx_call_rooms_created (created_at), ALGORITHM=INPLACE, LOCK=NONE;

ALTER TABLE recognition_task ADD KEY idx_rec_task_created_charged (created_at, charged), ALGORITHM=INPLACE, LOCK=NONE;

ALTER TABLE device_bind_log ADD KEY idx_bind_log_created_action (created_at, action, id), ALGORITHM=INPLACE, LOCK=NONE;
