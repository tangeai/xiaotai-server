ALTER TABLE device_shares ADD COLUMN claimed_at DATETIME(6) NULL COMMENT '共享访问开始时间（UTC），领取前为空';
UPDATE device_shares SET claimed_at=UTC_TIMESTAMP(6) WHERE claimed_by IS NOT NULL AND claimed_at IS NULL;

-- One immutable source event, at most one delivery per recipient.
ALTER TABLE push_delivery DROP INDEX uq_push_delivery_event, ADD UNIQUE KEY uq_push_delivery_event (event_id,user_id);
