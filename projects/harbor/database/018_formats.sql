-- Existing documents use the original service and dashboard formats.
ALTER TABLE services ADD COLUMN format INTEGER NOT NULL DEFAULT 1;
ALTER TABLE dashboards ADD COLUMN format INTEGER NOT NULL DEFAULT 1;
