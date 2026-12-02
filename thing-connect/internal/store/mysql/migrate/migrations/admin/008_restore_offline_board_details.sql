-- Only the audited public version may be restored. Later offline edits are private.
INSERT INTO board_detail_snapshots (board_id,detail_slug,document,updated_at)
SELECT b.id, b.detail_slug, JSON_SET(a.before_value,'$.detail_slug',b.detail_slug), a.created_at
FROM board_resources b JOIN admin_audit_log a ON a.id=(
    SELECT MAX(e.id) FROM admin_audit_log e
    WHERE e.resource_type='board_resource' AND e.resource_id=b.id AND e.action='board.status' AND e.success=1
      AND JSON_EXTRACT(IF(JSON_VALID(e.before_value),e.before_value,NULL),'$.publish_status')='published'
      AND JSON_EXTRACT(IF(JSON_VALID(e.after_value),e.after_value,NULL),'$.publish_status')='offline')
WHERE b.publish_status='offline' AND b.published_at IS NOT NULL
AND NOT EXISTS (SELECT 1 FROM board_detail_snapshots s WHERE s.board_id=b.id);
