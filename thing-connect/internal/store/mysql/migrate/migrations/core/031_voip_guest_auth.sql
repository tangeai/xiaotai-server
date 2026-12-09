ALTER TABLE voip_device_auth ADD COLUMN share_id BIGINT NOT NULL DEFAULT 0 COMMENT '0 为绑定主人授权，正数为授予访问的分享编号';
ALTER TABLE voip_device_auth ADD COLUMN share_recipient BIGINT NOT NULL DEFAULT 0 COMMENT '访客授权所属账号 ID';
ALTER TABLE voip_device_auth ADD KEY idx_voip_share (share_id, share_recipient);

CREATE TABLE IF NOT EXISTS voip_shared_rooms (
    wx_app_id VARCHAR(64) NOT NULL COMMENT '微信小程序 AppID',
    room_id VARCHAR(128) NOT NULL COMMENT '微信房间 ID',
    device_id VARCHAR(64) NOT NULL COMMENT '通话设备 ID',
    wx_open_id VARCHAR(64) NOT NULL COMMENT '被叫微信 OpenID',
    share_id BIGINT NOT NULL COMMENT '通话建立时的分享编号',
    created_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6) COMMENT '服务器首次确认此房间的时间',
    next_cancel_at DATETIME(6) NOT NULL COMMENT '终止通知的最早发送时间或租约到期时间',
    cancel_pending_since DATETIME(6) NULL COMMENT '首次观察到撤销的时间',
    attempts INT NOT NULL DEFAULT 0 COMMENT '终止通知尝试次数',
    ended_at DATETIME(6) NULL COMMENT '设备回报通话确实结束的时间',
    PRIMARY KEY (wx_app_id, room_id),
    KEY idx_voip_shared_room_due (ended_at, next_cancel_at),
    KEY idx_voip_shared_room_device (device_id, room_id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COMMENT='访客微信通话房间及撤销终止状态';
