ALTER TABLE device_watch_sessions ADD UNIQUE KEY uq_watch_connection (device_id, connection_id);

CREATE TABLE IF NOT EXISTS device_watch_connections (
    device_id VARCHAR(64) NOT NULL COMMENT '确认该连接的正式设备 ID',
    connection_id CHAR(32) CHARACTER SET ascii COLLATE ascii_bin NOT NULL COMMENT '设备生成的原生连接编号',
    last_seen_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6) COMMENT '连接上一次获得租约或发出结束确认的时间',
    ended_at DATETIME(6) NULL COMMENT '设备已关闭连接的终止记录',
    PRIMARY KEY (device_id, connection_id),
    KEY idx_watch_connection_retention (last_seen_at)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COMMENT='观看连接准入与设备终止之间的串行记录';
