CREATE TABLE IF NOT EXISTS device_shares (
    id BIGINT AUTO_INCREMENT PRIMARY KEY COMMENT '邀请或已领取的共享记录编号',
    token_digest BINARY(32) NOT NULL COMMENT '邀请密钥的 SHA-256 摘要',
    binding_id BIGINT NOT NULL COMMENT '设备绑定记录编号',
    binding_revision BIGINT NOT NULL COMMENT '生成邀请时的设备绑定代次',
    device_id VARCHAR(64) NOT NULL COMMENT '设备池中的设备 ID',
    owner_id BIGINT NOT NULL COMMENT '创建邀请时的设备所有者',
    expires_at BIGINT NOT NULL COMMENT '领取截止时间 Unix 秒',
    claimed_by BIGINT NULL COMMENT '接收者账号 ID，空值表示待领取',
    UNIQUE KEY uq_share_token_digest (token_digest),
    UNIQUE KEY uq_share_recipient (binding_id, binding_revision, claimed_by),
    KEY idx_share_recipient (claimed_by, id),
    KEY idx_share_owner (owner_id, device_id, id),
    KEY idx_share_device (device_id, id),
    CONSTRAINT fk_share_bind FOREIGN KEY (binding_id) REFERENCES device_bind (id) ON DELETE CASCADE,
    CONSTRAINT fk_share_pool FOREIGN KEY (device_id) REFERENCES device_pool (device_id) ON DELETE CASCADE,
    CONSTRAINT fk_share_owner FOREIGN KEY (owner_id) REFERENCES users (id) ON DELETE CASCADE,
    CONSTRAINT fk_share_recipient FOREIGN KEY (claimed_by) REFERENCES users (id) ON DELETE CASCADE
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COMMENT='设备共享邀请及已领取的访问权限';
