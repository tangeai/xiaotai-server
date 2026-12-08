ALTER TABLE users
    MODIFY COLUMN email VARCHAR(255) NULL COMMENT '用户邮箱，纯手机号账号为空',
    ADD COLUMN phone VARCHAR(14) NULL COMMENT '已验证的中国大陆手机号，含 +86 前缀',
    ADD UNIQUE KEY uq_users_phone (phone);
