-- Adds the floors and rooms limits to the catalogue plans: the company floors a
-- workspace may create, and the squads it may seat in a room. A plan that already
-- has the key keeps it, so a value staff set is not overwritten and a second run
-- changes nothing. The payg and unlimited plans keep both empty (an explicit JSON
-- null): their usage is metered, not capped (spec 7b.3).
UPDATE plan AS p
SET limits = jsonb_build_object('floors', v.floors, 'rooms', v.rooms) || p.limits
FROM (VALUES
    ('free', 1, 2),
    ('pro', 2, 4),
    ('business', 4, 8),
    ('payg', NULL::int, NULL::int),
    ('enterprise', 24, 144),
    ('unlimited', NULL::int, NULL::int)
) AS v(key, floors, rooms)
WHERE p.key = v.key AND NOT (p.limits ? 'floors');
