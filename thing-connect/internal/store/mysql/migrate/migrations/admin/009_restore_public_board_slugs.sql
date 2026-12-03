-- Before stable public URLs, an offline edit could rename a board. Recover the
-- last public URL from the same unpublish event that supplied the 008 snapshot.
-- Keep current owners of reused URLs. For multiple historical claims to a free
-- URL, preserve the most recent public owner.
WITH claims AS (
    SELECT s.board_id, JSON_UNQUOTE(JSON_EXTRACT(IF(JSON_VALID(a.before_value),a.before_value,NULL),'$.detail_slug')) AS public_slug,
           ROW_NUMBER() OVER (PARTITION BY JSON_UNQUOTE(JSON_EXTRACT(IF(JSON_VALID(a.before_value),a.before_value,NULL),'$.detail_slug')) ORDER BY a.id DESC) AS priority
    FROM board_detail_snapshots s
    JOIN admin_audit_log a ON a.resource_type='board_resource' AND a.resource_id=s.board_id
        AND a.action='board.status' AND a.success=1 AND a.created_at=s.updated_at
        AND JSON_EXTRACT(IF(JSON_VALID(a.before_value),a.before_value,NULL),'$.revision')=JSON_EXTRACT(s.document,'$.revision')
        AND JSON_EXTRACT(IF(JSON_VALID(a.after_value),a.after_value,NULL),'$.publish_status')='offline'
)
UPDATE board_resources b JOIN board_detail_snapshots s ON s.board_id=b.id
JOIN claims c ON c.board_id=b.id AND c.priority=1
LEFT JOIN board_resources owner ON owner.detail_slug=c.public_slug AND owner.id<>b.id
SET b.detail_slug=c.public_slug, b.revision=b.revision+1,
    s.detail_slug=c.public_slug, s.document=JSON_SET(s.document,'$.detail_slug',c.public_slug)
WHERE b.publish_status='offline' AND b.detail_slug=s.detail_slug AND s.detail_slug<>c.public_slug AND owner.id IS NULL;

-- Never expose the unpublished replacement URL if its original URL is taken.
DELETE s FROM board_detail_snapshots s
JOIN admin_audit_log a ON a.resource_type='board_resource' AND a.resource_id=s.board_id
    AND a.action='board.status' AND a.success=1 AND a.created_at=s.updated_at
    AND JSON_EXTRACT(IF(JSON_VALID(a.before_value),a.before_value,NULL),'$.revision')=JSON_EXTRACT(s.document,'$.revision')
    AND JSON_EXTRACT(IF(JSON_VALID(a.after_value),a.after_value,NULL),'$.publish_status')='offline'
WHERE s.detail_slug<>JSON_UNQUOTE(JSON_EXTRACT(IF(JSON_VALID(a.before_value),a.before_value,NULL),'$.detail_slug'));
