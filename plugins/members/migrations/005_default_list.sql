-- +goose Up
-- One default email list, so the welcome and account pages offer a choice on a fresh site.
-- Only when the site has no list yet (an owner-made list is left alone).
INSERT INTO segments (kind, slug, name, default_on)
SELECT 'list', 'newsletter', 'Newsletter', true
WHERE NOT EXISTS (SELECT 1 FROM segments WHERE kind = 'list');
-- Members who receive emails today keep receiving them: with a list present the audience
-- is the members on a list, so every active member joins it, unless lists were already in use.
INSERT INTO member_segments (member_id, segment_id)
SELECT m.id, g.id FROM members m JOIN segments g ON g.kind = 'list' AND g.slug = 'newsletter'
WHERE m.status = 'active'
  AND NOT EXISTS (SELECT 1 FROM member_segments ms JOIN segments x ON x.id = ms.segment_id WHERE x.kind = 'list')
ON CONFLICT DO NOTHING;
