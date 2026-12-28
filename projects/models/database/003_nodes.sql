CREATE TABLE nodes (
    id TEXT PRIMARY KEY,
    name TEXT NOT NULL UNIQUE,
    ssh TEXT NOT NULL DEFAULT ''
);
CREATE TABLE routes (
    model TEXT PRIMARY KEY,
    node TEXT NOT NULL REFERENCES nodes(id),
    configuration TEXT NOT NULL
);
CREATE TABLE api (
    id INTEGER PRIMARY KEY CHECK(id=1),
    port INTEGER NOT NULL,
    network BOOLEAN NOT NULL,
    token TEXT NOT NULL
);
INSERT INTO nodes(id,name) SELECT 'local','This machine'
WHERE EXISTS(SELECT 1 FROM configurations) OR EXISTS(SELECT 1 FROM activity);
INSERT INTO routes(model,node,configuration)
SELECT model,'local',key FROM configurations WHERE enabled=1;
