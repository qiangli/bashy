#!/bin/sh
# Sprint 767 V8 MVP fleet-mirror e2e (fake clients, finishes in minutes).
set -eu
cd "$(dirname "$0")/.."
go test ./internal/agentos/ -run TestE2EFleetMVP -count=1 -v "$@"
(cd examples/share-docs && GOWORK=off go test ./... -count=1 -run 'TestSources|TestE2EMailToCircleAcrossVendorClients|TestApprovalIsBoundToFilesAndCurrentMembers' -v)
