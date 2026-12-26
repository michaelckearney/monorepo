# RULES

- this app is for trying out the bots and the framework: keep it small, and
  keep each change to what was asked
- UI text is for someone using the app: short labels, and no explanations
  on screen

# LAYOUT

- `backend/backend.go` is the one service, `Todos`, kept in memory
- `frontend/src/App.vue` is the one screen
- `tests/prod/` drives the app from WebKit, one test per screen it shows

# TESTS

- `harness test` runs lint and unit tests. CI runs the E2E suite.
