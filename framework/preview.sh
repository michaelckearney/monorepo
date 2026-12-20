#!/bin/sh
set -eu

# Harness runs this from the project folder in the unpacked branch.
project="/work/projects/${PWD##*/}"
docker run --rm --init --user "$(id -u):$(id -g)" \
  -v "$HARNESS_SRC:/work" -w "$project" \
  -v harness-go-mod:/home/harness/go/pkg/mod -v harness-cache:/home/harness/.cache \
  -v harness-npm:/home/harness/.npm -v harness-deps:/home/harness/.harness \
  -e "HARNESS_PROJECT=$project" -e HARNESS_VERSION \
  "$HARNESS_IMAGE" \
  go -C ../../framework run ./cmd/desktop build -mode="$HARNESS_MODE" -platform="$HARNESS_OS/$HARNESS_ARCH" -out=out
set -- out/*
case "$1" in
  *.app) exec "$1"/Contents/MacOS/* ;;
  *) exec "$1" ;;
esac
