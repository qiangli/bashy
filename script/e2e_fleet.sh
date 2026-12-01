#!/bin/sh
# Sprint 767 V8 MVP fleet-mirror e2e (fake clients, finishes in minutes).
# Runs the typed shape leg; room/share legs report BLOCKED until V6/V17 land.
set -eu
cd "$(dirname "$0")/.."
exec go test ./internal/agentos/ -run TestE2EFleetMVP -count=1 -v "$@"
