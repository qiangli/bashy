# Plan: lean MCP profile (Sprint 835, story 4023)

Measured 2026-12-10: `bashy mcp serve` advertised 165 tools, ~183 KB (~45k tokens); the core
tools (list_tools, run_tool, shell_*, server_info) are ~4.5 KB and shell_exec reaches every command.

**Root cause.** The `default` profile registers every operator command (one per file in the
commands folder), 46 social tools and the typed tools, each with a schema
(`mcp.go` default case, `mcp_registered.go`, `mcp_social.go`), and `install-agent` always wrote
bare `mcp serve`. Separately, yoke's `list_tools`/`run_tool` (yoke/mcp/server.go) only know the
coreutils registry, so front-door verbs and registered commands were not discoverable in one call.

**Change.**
1. `internal/agentos/mcp_catalog.go` replaces `list_tools`/`run_tool` after `BuildServer` (yoke is
   not changed): list = every command (registry, front-door verbs, registered ring), name + one
   line; `{name}` returns that command's usage; run_tool runs any of them. Effects of non-registry
   commands are gated in the handler (yoke's run_tool gate reads atlas effects only).
2. `--tools lean`: core tools + registered commands that declare a view (`ui:` ->
   `_meta.ui.resourceUri`), nothing else. Today only `today` does on the dev host; the room-card
   tools are served in every profile.
3. `install-agent` writes `mcp serve --tools lean` (`mcpServeArgs`); the bare form is still
   recognized and upgraded. `--tools default|all|site|NAME,...` and `--hosted` are unchanged.
4. `TestMCPLeanListSizeIsPinned` pins the lean tools/list size (9 KB budget; ~7.6 KB measured).

**Left / other repos.** Per-vendor profile as catalog data (needs a vendor catalog field, not in
this repo; today one `mcpServeArgs()`); making yoke's own list_tools/run_tool wide upstream;
checking each vendor's card against a real client; installed bashy older than this change rejects
`--tools lean`, so install the new binary before re-running install-agent.
