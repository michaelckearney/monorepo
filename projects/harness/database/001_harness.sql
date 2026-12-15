-- What the harness keeps that the platforms cannot. Items and the task queue
-- could be rebuilt from the platforms; the audit log and the session records
-- could not.
CREATE TABLE items (issue INTEGER PRIMARY KEY, data TEXT NOT NULL);
CREATE TABLE tasks (id TEXT PRIMARY KEY, data TEXT NOT NULL);
-- The audit log, append-only: every event and every change, with the item
-- and the platform it belongs to. Item histories and the platform feeds are
-- views of it.
CREATE TABLE audit (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	time TEXT NOT NULL, actor TEXT NOT NULL, platform TEXT NOT NULL,
	item INTEGER NOT NULL, text TEXT NOT NULL, link TEXT NOT NULL, session TEXT NOT NULL);
CREATE INDEX audit_item ON audit (item);
CREATE INDEX audit_platform ON audit (platform);
-- One record per session: the prompt as sent, the harness commands it
-- called, and what it printed.
CREATE TABLE sessions (id TEXT PRIMARY KEY, data TEXT NOT NULL);
CREATE TABLE meta (key TEXT PRIMARY KEY, value TEXT NOT NULL);
