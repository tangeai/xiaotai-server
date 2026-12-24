CREATE TABLE IF NOT EXISTS device_player_controls (
    device_id VARCHAR(64) NOT NULL COMMENT '设备 ID',
    binding_revision BIGINT NOT NULL COMMENT '绑定生命周期版本，解绑递增以隔离旧主人配置',
    owner_id BIGINT NOT NULL COMMENT '保存该覆盖配置的设备主人用户 ID',
    config_json TEXT NOT NULL COMMENT '主人自定义硬件控制面板覆盖配置 JSON',
    created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP COMMENT '创建时间',
    updated_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP COMMENT '更新时间',
    PRIMARY KEY (device_id, binding_revision),
    KEY idx_player_controls_owner (owner_id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci COMMENT='实时查看播放页主人自定义硬件控制配置';
