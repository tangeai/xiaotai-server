CREATE TABLE IF NOT EXISTS sms_delivery_log (
    id BIGINT UNSIGNED NOT NULL AUTO_INCREMENT COMMENT '请求记录 ID',
    requested_at_ms BIGINT NOT NULL COMMENT '请求 Unix 时间（毫秒）',
    phone_mask VARCHAR(11) NOT NULL COMMENT '仅保存脱敏号码',
    purpose VARCHAR(20) NOT NULL COMMENT '验证码业务用途',
    status VARCHAR(20) NOT NULL COMMENT '供应商提交状态',
    reason VARCHAR(40) NOT NULL COMMENT '受控原因码，无失败详情时为空',
    PRIMARY KEY (id),
    KEY idx_sms_delivery_day (requested_at_ms, id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COMMENT='手机号验证码提交记录';
