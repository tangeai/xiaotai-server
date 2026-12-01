ALTER TABLE ota_firmware_releases ADD COLUMN firmware_family VARCHAR(128) COLLATE utf8mb4_bin NOT NULL DEFAULT '' COMMENT '固件来源标识，空串匹配未指定来源的固件' AFTER hw_rev;
ALTER TABLE device_ota_state ADD COLUMN firmware_family VARCHAR(128) COLLATE utf8mb4_bin NOT NULL DEFAULT '' COMMENT '固件来源标识，空串匹配未指定来源的固件' AFTER hw_rev;
ALTER TABLE ota_firmware_releases DROP INDEX uq_ota_release_target_ver, ADD UNIQUE KEY uq_ota_release_target_ver (board_model, chip_model, firmware_family, hw_rev, version);
