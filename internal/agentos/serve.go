package agentos

import (
	"fmt"
	"io"
	"strings"
)

const serveUsage = "Usage: bashy serve [-h | --help] [socket]"

func runServe(args []string, stdout, stderr io.Writer, serve func(string) error) int {
	var socket string
	for i, arg := range args {
		switch {
		case arg == "-h" || arg == "--help":
			fmt.Fprintln(stdout, `Run a warm session for repeated bashy -c calls over an owner-only local socket.

`+serveUsage+`

The optional socket path defaults to BASHY_SESSION if set, then to
bashy/session.sock in your user cache directory (or a per-user temp directory
if the cache directory is unavailable).

Set BASHY_SESSION in the client environment to the path printed at startup.
Stop the server with Ctrl-C or SIGTERM. The socket is removed on exit.`)
			return 0
		case strings.HasPrefix(arg, "-"):
			fmt.Fprintf(stderr, "bashy serve: unknown flag %q\n%s\n", arg, serveUsage)
			return 2
		case i == 0:
			socket = arg
		default:
			fmt.Fprintf(stderr, "bashy serve: expected at most one socket path\n%s\n", serveUsage)
			return 2
		}
	}
	if err := serve(socket); err != nil {
		fmt.Fprintf(stderr, "bashy serve: %v\nStop any session already using this socket or choose an available path in an owner-only directory.\n%s\n", err, serveUsage)
		return 1
	}
	return 0
}
