// Copyright (c) 2026 qiangli
// See LICENSE for licensing information

package main

import (
	"os"

	"github.com/qiangli/bashy/internal/agentos"
)

// gatewayCapMain is the process-start half of the gateway cap carriage
// (internal/agentos/gatewaycap.go): when BASHY_GATEWAY_CAP is set, this
// process — bashy, a bashy verb, bashy -c, the sh/bash names, or any
// userland name the multicall image answers to — checks its own command's
// effects before running anything, and a malformed cap refuses (126)
// rather than running unconfined. Unset leaves behaviour unchanged.
// handled reports that the process must exit with code now.
func gatewayCapMain() (code int, handled bool) {
	return agentos.CheckGatewayProcessStart(os.Args[0], os.Args[1:], os.Stderr)
}
