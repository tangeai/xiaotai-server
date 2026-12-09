ALTER TABLE ai_device_role ADD COLUMN use_default BOOLEAN NOT NULL DEFAULT FALSE COMMENT '设备临时使用系统默认角色，保留设备已配置角色供切回';
