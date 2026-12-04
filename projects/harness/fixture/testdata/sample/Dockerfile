# The sample's environment image, for sessions and CI. Go's caches live
# in /tmp/go-cache, a VOLUME, which sessions share; the sample needs no
# network.
FROM golang:1.26-trixie
ENV HOME=/tmp GOCACHE=/tmp/go-cache GOFLAGS=-mod=mod GOPROXY=off CGO_ENABLED=0
VOLUME /tmp/go-cache
