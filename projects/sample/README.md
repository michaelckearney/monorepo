# Sample

A small to-do app on the desktop framework, for trying out the bots and the
framework without changing an app anyone uses: ask for a change to it in
Discord, and the bots work on it as they would on any project. It has no
`build:` in `project.yaml`, so it is never released, and discovery leaves it
alone.

`backend/` is one service, `Todos`, kept in memory while the app runs.
`frontend/src/App.vue` is its one screen. `tests/prod/` drives it from
WebKit.
