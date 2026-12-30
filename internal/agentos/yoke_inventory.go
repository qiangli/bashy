package agentos

import "strings"

// 1 guards and identity, 2 installation, checks and recovery (including
// shell and git), 3 connecting to the machine. "leaves later" still needs
// a guarded adapter and a public release before its built-in copy can go.
var yokeReason = func() map[string]string {
	reasons := map[string]string{}
	for reason, names := range map[string]string{
		"1": `account agent agents approve ask audit autopilot capability claim instance limit
login member people person profile secret secrets standing token whois`,
		"2": `agentic app apps awd bootstrap check command commands conform doctor fetch fleet git
inspect install-agent invoke mod model models release self selftest shape skill
skills src tool tools transpile upgrade upkeep verify yoke`,
		"3": `connect desktop dhnt dsh linux outpost pair paired-host peer proxy satellite service
sphere supervisord remote`,
		"leaves later": `acp act act-runner activity adapt adapter agent-cli agy aider ast browser bus chat
claude clip coach codex contacts context copilot craft dag db define delegate
director directory dks docker duration explain feed feedback files fix
force-agent-shell foreman full gate genie gh govulncheck graph grok group grype
handoff helm herald inbox infra issue journey judge kb knowledge-transfer kopia
kubectl leaderboard lens lens-script lexicon llm loom mb mcp meet memory messages
mirror muse notify ntp oci offer ollama open opencode osv-scanner osvscanner otel
out ping podman posix-gate providers rclone refer reproduce resource resources
resume run sandbox schedule sdlc search seaweedfs share site sntp sota sprint stats
steward suite superadmin supervise supervisor team tessaro tmpl todo tokens
transcribe tz ui vuln weave web ycode zcode zot`,
	} {
		for _, name := range strings.Fields(names) {
			if reasons[name] != "" {
				panic("duplicate yoke reason for " + name)
			}
			reasons[name] = reason
		}
	}
	return reasons
}()
