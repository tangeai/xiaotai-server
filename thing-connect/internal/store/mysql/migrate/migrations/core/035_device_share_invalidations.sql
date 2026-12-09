CREATE TABLE IF NOT EXISTS device_share_invalidations (
    share_id BIGINT NOT NULL COMMENT '已失效的分享编号',
    invalidated_at DATETIME(6) NOT NULL COMMENT '分享失效时间',
    PRIMARY KEY (share_id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COMMENT='已失效分享的待处理事件';

ALTER TABLE voip_shared_rooms ADD KEY idx_voip_shared_room_share (share_id, ended_at);

-- Earlier releases did not persist when a grant was deleted. Use an existing
-- authorization invalidation time if available, otherwise start at migration.
UPDATE voip_shared_rooms r
LEFT JOIN voip_device_auth a ON a.device_id=r.device_id AND a.wx_app_id=r.wx_app_id
    AND a.wx_open_id=r.wx_open_id AND a.share_id=r.share_id
LEFT JOIN device_shares s ON s.id=a.share_id AND s.claimed_by=a.share_recipient
LEFT JOIN device_bind d ON d.id=s.binding_id AND d.device_id=s.device_id
    AND d.user_id=s.owner_id AND d.binding_revision=s.binding_revision
LEFT JOIN users owner ON owner.id=s.owner_id AND owner.status=1
LEFT JOIN users recipient ON recipient.id=s.claimed_by AND recipient.status=1
SET r.cancel_pending_since=COALESCE(GREATEST(r.created_at,a.invalid_at),CURRENT_TIMESTAMP(6))
WHERE r.ended_at IS NULL AND r.cancel_pending_since IS NULL
    AND (a.id IS NULL OR a.auth_status<>'active' OR d.id IS NULL OR owner.id IS NULL OR recipient.id IS NULL);
