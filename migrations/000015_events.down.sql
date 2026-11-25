DELETE FROM role_permissions WHERE permission IN ('events.view', 'events.manage');
DROP TABLE IF EXISTS event_participants;
DROP TABLE IF EXISTS event_invites;
DROP TABLE IF EXISTS event_organizers;
DROP TABLE IF EXISTS events;
