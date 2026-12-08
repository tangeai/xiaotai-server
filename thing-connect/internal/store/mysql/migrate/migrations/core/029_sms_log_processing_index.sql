ALTER TABLE sms_delivery_log
    ADD KEY idx_sms_delivery_processing (status, reason, requested_at_ms, id);
