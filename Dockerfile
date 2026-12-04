# Every bot session's container is built from this image: Go and Node.js
# for the projects, and the agents that work them. The harness builds it
# again when this file changes on main.
FROM node:24-bookworm-slim AS node

FROM golang:1.26-trixie
COPY --from=node /usr/local/bin/node /usr/local/bin/node
COPY --from=node /usr/local/lib/node_modules /usr/local/lib/node_modules
RUN ln -s ../lib/node_modules/npm/bin/npm-cli.js /usr/local/bin/npm \
 && ln -s ../lib/node_modules/npm/bin/npx-cli.js /usr/local/bin/npx \
 && apt-get update && apt-get install -y --no-install-recommends ripgrep && rm -rf /var/lib/apt/lists/* \
 && npm install -g @anthropic-ai/claude-code@2.1.336 opencode-ai@1.19.6 \
 && npm cache clean --force
