-- Дополняем старые регистрации без продления срока и повторной подписки на сданные экзамены.
WITH missing AS (
    SELECT u.id, u.program, u.region_code, u.registered_at, required.subject
    FROM users u
    JOIN registrations r ON r.user_id = u.id
    CROSS JOIN (VALUES ('russian'), ('math')) AS required(subject)
    WHERE u.registered_at IS NOT NULL AND u.region_code = 54
      AND (u.program = 9 OR (u.program = 11 AND required.subject = 'russian'))
      AND NOT (required.subject = ANY(COALESCE(r.confirmed_subjects, '{}')))
), updated AS (
    UPDATE registrations r
    SET confirmed_subjects = COALESCE(r.confirmed_subjects, '{}') || additions.subjects
    FROM (
        SELECT id, array_agg(subject ORDER BY subject) AS subjects
        FROM missing GROUP BY id
    ) additions
    WHERE additions.id = r.user_id
    RETURNING r.user_id
)
INSERT INTO subscriptions (user_id, exam_type, subject, provider, region_code, created_at, expires_at)
SELECT m.id, CASE WHEN m.program = 9 THEN 'oge' ELSE 'ege' END, m.subject, 'nimro',
       m.region_code, m.registered_at,
       ((m.registered_at AT TIME ZONE 'UTC') + INTERVAL '1 year') AT TIME ZONE 'UTC'
FROM missing m JOIN updated u ON u.user_id = m.id
WHERE ((m.registered_at AT TIME ZONE 'UTC') + INTERVAL '1 year') AT TIME ZONE 'UTC' > now()
  AND NOT EXISTS (
      SELECT FROM results r WHERE r.user_id = m.id AND r.exam_type = 'oge'
        AND r.subject = m.subject AND r.grade >= 3 AND m.program = 9
        AND r.received_at >= m.registered_at
  )
ON CONFLICT DO NOTHING;
