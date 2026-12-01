ALTER TABLE ota_firmware_releases ADD COLUMN build_number INT UNSIGNED NOT NULL DEFAULT 1 COMMENT '目标固件构建号' CHECK (build_number >= 1) AFTER version;
ALTER TABLE device_ota_state ADD COLUMN current_build_number INT UNSIGNED NULL COMMENT '设备当前构建号' AFTER current_version;
ALTER TABLE device_ota_state ADD COLUMN target_build_number INT UNSIGNED NULL COMMENT '升级目标构建号' AFTER target_version;
ALTER TABLE ota_firmware_releases DROP INDEX uq_ota_release_target_ver, ADD UNIQUE KEY uq_ota_release_target_ver (board_model, chip_model, firmware_family, hw_rev, version, build_number);
