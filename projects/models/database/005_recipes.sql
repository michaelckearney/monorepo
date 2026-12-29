CREATE TABLE recipes (
    id TEXT PRIMARY KEY,
    version INTEGER NOT NULL,
    settings TEXT NOT NULL
);
-- Recipe identity is independent of model, revision and display name.
-- Preserve container keys and settings while removing the old name constraint.
CREATE TABLE installations (
    key TEXT PRIMARY KEY,
    model TEXT NOT NULL,
    revision TEXT NOT NULL,
    name TEXT NOT NULL,
    settings TEXT NOT NULL,
    enabled INTEGER NOT NULL DEFAULT 0,
    tested INTEGER NOT NULL DEFAULT 0
);
INSERT INTO installations SELECT key,model,revision,name,settings,enabled,tested FROM configurations;
DROP TABLE configurations;
ALTER TABLE installations RENAME TO configurations;
CREATE UNIQUE INDEX route_installation ON routes(node, configuration);
