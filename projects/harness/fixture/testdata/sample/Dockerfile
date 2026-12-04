# Every session's container. Go's caches live in /tmp/go-cache, which
# repo.yaml shares between sessions; the sample needs no network.
FROM golang:1.26-trixie
ENV GOCACHE=/tmp/go-cache GOFLAGS=-mod=mod GOPROXY=off CGO_ENABLED=0
