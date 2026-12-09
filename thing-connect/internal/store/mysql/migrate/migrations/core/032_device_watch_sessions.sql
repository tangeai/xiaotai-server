CREATE TABLE IF NOT EXISTS device_watch_sessions (
    session_id CHAR(32) CHARACTER SET ascii COLLATE ascii_bin NOT NULL COMMENT '随机观看会话编号',
    grant_digest BINARY(32) NOT NULL COMMENT '一次性观看凭证的 SHA-256 摘要',
    device_id VARCHAR(64) NOT NULL COMMENT '目标设备 ID',
    binding_id BIGINT NOT NULL COMMENT '签发时的设备绑定编号',
    binding_revision BIGINT NOT NULL COMMENT '签发时的绑定代次',
    viewer_id BIGINT NOT NULL COMMENT '观看账号 ID',
    share_id BIGINT NOT NULL COMMENT '访客分享编号，主人为 0',
    connection_id CHAR(32) CHARACTER SET ascii COLLATE ascii_bin NULL COMMENT '设备针对当前原生连接生成的随机编号',
    open_until DATETIME(6) NOT NULL COMMENT '一次性凭证最迟消费时间',
    lease_until DATETIME(6) NULL COMMENT '最后成功续租的截止时间',
    ended_at DATETIME(6) NULL COMMENT '设备实际终止相同连接后的确认时间',
    PRIMARY KEY (session_id),
    UNIQUE KEY uq_watch_grant (grant_digest),
    KEY idx_watch_expired (open_until, lease_until),
    KEY idx_watch_device (device_id, session_id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COMMENT='设备实时查看的单连接准入与续租状态';
