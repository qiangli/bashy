package agentos

import (
	"context"
	"encoding/json"
	"slices"
	"strings"

	"github.com/qiangli/coreutils/tool"
	yokemcp "github.com/qiangli/yoke/mcp"
	"github.com/qiangli/yoke/pkg/atlas"
	"github.com/spf13/cobra"
)

// Cobra provides the flags. The bindings supply named positional operands
// (which Cobra does not describe structurally) and call-specific effects.
// An empty effect list is a help-only entry. A new path needs a binding.
type socialMCPBinding struct {
	name      string
	effects   []string
	operands  []tool.ArgFlag
	addFlags  []string
	flagNames map[string]string
}

var (
	socialRead      = []string{atlas.EffRead}
	socialReadNet   = []string{atlas.EffRead, atlas.EffNet}
	socialOwnerRead = []string{atlas.EffRead, atlas.EffNet, atlas.EffPriv}
	socialWrite     = []string{atlas.EffWrite, atlas.EffPriv}
	socialWriteNet  = []string{atlas.EffWrite, atlas.EffNet, atlas.EffPriv}
	socialFields    = tool.ArgFlag{Name: "fields", Type: "string", Required: true}
	socialName      = tool.ArgFlag{Name: "name", Type: "string", Required: true}
	socialContact   = tool.ArgFlag{Name: "contact", Type: "string", Required: true}
)

var socialMCPBindings = map[string]socialMCPBinding{
	"profile":                {},
	"profile sign-in":        {effects: socialWriteNet, operands: []tool.ArgFlag{{Name: "provider", Type: "string", Required: true}}},
	"profile show":           {effects: socialReadNet, operands: []tool.ArgFlag{{Name: "who", Type: "string"}}},
	"profile set":            {effects: socialWriteNet, operands: []tool.ArgFlag{socialFields}},
	"profile visibility":     {effects: socialReadNet},
	"profile grant":          {},
	"profile grant list":     {effects: socialOwnerRead},
	"profile grant revoke":   {effects: socialWriteNet, operands: []tool.ArgFlag{{Name: "id", Type: "string", Required: true}}},
	"profile card":           {},
	"profile card show":      {effects: socialReadNet},
	"profile card set":       {effects: socialWriteNet, operands: []tool.ArgFlag{socialFields}},
	"profile card remove":    {effects: socialWriteNet},
	"profile card agent":     {},
	"profile card agent add": {effects: socialWriteNet, operands: []tool.ArgFlag{socialName}},
	"profile card agent rm":  {effects: socialWriteNet, operands: []tool.ArgFlag{socialName}},
	"profile storage":        {},
	"profile storage set":    {effects: socialWriteNet, operands: []tool.ArgFlag{{Name: "circle", Type: "string", Required: true}}},
	"profile storage verify": {effects: socialWriteNet, operands: []tool.ArgFlag{{Name: "circle", Type: "string"}}},
	"profile embed":          {effects: socialWriteNet, operands: []tool.ArgFlag{{Name: "url", Type: "string", Required: true}}},
	"contacts":               {},
	"contacts list":          {effects: socialRead},
	"contacts show":          {effects: socialRead, operands: []tool.ArgFlag{socialName}},
	"contacts sync":          {effects: socialWriteNet},
	"contacts add":           {effects: socialWriteNet, operands: []tool.ArgFlag{{Name: "id_or_url", Type: "string", Required: true}}},
	"contacts export":        {effects: socialRead},
	"contacts reach":         {effects: socialRead, operands: []tool.ArgFlag{socialName}},
	"contacts scope":         {},
	"contacts scope list":    {effects: socialRead},
	"contacts scope allow":   {effects: socialWrite, operands: contactScopeOperands()},
	"contacts scope deny":    {effects: socialWrite, operands: contactScopeOperands()},
	"contacts log":           {effects: socialRead},
	"member invite":          {effects: append(slices.Clone(socialWriteNet), atlas.EffSend), operands: []tool.ArgFlag{{Name: "email", Type: "string", Required: true}}},
	"member store set":       {name: "circle_store_set", effects: socialWriteNet, operands: []tool.ArgFlag{{Name: "circle", Type: "string", Required: true}}, flagNames: map[string]string{"owner-secret": "owner_secret"}},
	"member store show":      {name: "circle_store_show", effects: socialReadNet, operands: []tool.ArgFlag{{Name: "circle", Type: "string"}}},
	"member store verify":    {name: "circle_store_verify", effects: socialWriteNet, operands: []tool.ArgFlag{{Name: "circle", Type: "string", Required: true}}},
	"chat recipient":         {effects: socialRead, operands: []tool.ArgFlag{socialName}},
	"chat send":              {effects: []string{atlas.EffWrite, atlas.EffNet, atlas.EffSend}, operands: []tool.ArgFlag{socialName, {Name: "text", Type: "string", Required: true}}},
	"chat read":              {effects: []string{atlas.EffRead, atlas.EffWrite, atlas.EffNet}, operands: []tool.ArgFlag{{Name: "name", Type: "string"}}},
	"chat list":              {effects: socialRead},
	"sphere chat":            {},
	"sphere chat send":       {effects: socialWriteNet, operands: []tool.ArgFlag{socialContact, {Name: "text", Type: "string", Required: true}}},
	"sphere chat read":       {effects: socialRead, operands: []tool.ArgFlag{socialContact}},
	"sphere chat list":       {effects: socialRead},
}

func contactScopeOperands() []tool.ArgFlag {
	return []tool.ArgFlag{
		{Name: "agent", Type: "string", Required: true},
		{Name: "action", Type: "string", Required: true},
		{Name: "target", Type: "string", Required: true},
	}
}

func socialMCPName(path string) string { return strings.ReplaceAll(path, " ", "_") }

func socialBindingName(path string, binding socialMCPBinding) string {
	if binding.name != "" {
		return binding.name
	}
	return socialMCPName(path)
}

func isSocialMCPTool(name string) bool {
	if name == "profile_visibility_set" || name == "contacts_reach_herald" {
		return true
	}
	for path, binding := range socialMCPBindings {
		if socialBindingName(path, binding) == name {
			return true
		}
	}
	return false
}

func socialMCPCommands() []yokemcp.RegisteredCommand {
	var commands []yokemcp.RegisteredCommand
	for _, root := range []string{"profile", "contacts", "sphere", "member", "chat"} {
		for path, schema := range cobraSchemas(root) {
			binding, ok := socialMCPBindings[path]
			if !ok {
				continue
			}
			verbs := strings.Fields(path)
			cmd, _, err := cobraVerb(root).Find(verbs[1:])
			if err != nil {
				continue
			}
			commands = append(commands, socialMCPCommand(socialBindingName(path, binding), verbs, cmd, schema, binding))
			// These verbs have read and write forms. Giving the write its
			// own tool lets the existing effect policy gate it before dispatch.
			switch path {
			case "profile visibility":
				write := socialMCPBinding{effects: socialWriteNet, operands: []tool.ArgFlag{
					{Name: "level", Type: "string", Required: true, Enum: []string{"private", "members", "public"}},
				}}
				commands = append(commands, socialMCPCommand("profile_visibility_set", verbs, cmd, schema, write))
			case "contacts reach":
				write := socialMCPBinding{effects: socialWriteNet, operands: binding.operands, addFlags: []string{"--herald"}}
				commands = append(commands, socialMCPCommand("contacts_reach_herald", verbs, cmd, schema, write))
			}
		}
	}
	return commands
}

func socialMCPCommand(name string, verbs []string, cmd *cobra.Command, schema tool.ArgSchema, binding socialMCPBinding) yokemcp.RegisteredCommand {
	schema.Flags = slices.DeleteFunc(slices.Clone(schema.Flags), func(flag tool.ArgFlag) bool {
		// The host owns the credential and its issuer. Herald is only
		// reachable through its separately gated write tool.
		return flag.Name == "token" || flag.Name == "master" || flag.Name == "herald" ||
			(name == "profile_visibility" && flag.Name == "owner-secret")
	})
	// The invoked command owns defaults, including any shaped defaults.
	cliFlags := make(map[string]string, len(binding.flagNames))
	for i := range schema.Flags {
		schema.Flags[i].Default = ""
		if alias, ok := binding.flagNames[schema.Flags[i].Name]; ok {
			cliFlags[alias] = schema.Flags[i].Name
			schema.Flags[i].Name = alias
		}
	}
	schema.Flags = append(schema.Flags, binding.operands...)
	synopsis := cmd.Short
	if synopsis == "" {
		synopsis = "Run bashy " + strings.Join(verbs, " ")
	}
	usage := cmd.Use
	if slices.ContainsFunc(binding.operands, func(p tool.ArgFlag) bool { return p.Name == "fields" }) {
		usage += "; fields is a JSON-encoded array of FIELD=VALUE strings"
	}
	if name == "contacts_reach_herald" {
		usage += " --herald"
	}
	effects := binding.effects
	if len(effects) == 0 {
		effects = []string{atlas.EffPure}
		usage += " --help; choose a " + name + "_… tool for a subcommand"
	}
	return yokemcp.RegisteredCommand{
		Static: true, Name: name, Synopsis: synopsis, Usage: usage,
		Schema: &schema, Effects: effects,
		Run: func(ctx context.Context, argv []string, stdin, dir string) (string, string, int) {
			args := slices.Clone(verbs)
			if len(binding.effects) == 0 {
				return mcpExecVerb(ctx, append(args, "--help"), stdin, dir)
			}
			// ArgSchema supplies a sorted, typed flag vector. Pull the
			// named operands out of that vector and put them after --.
			values := make(map[string]string, len(binding.operands))
			for len(argv) > 0 {
				flag, rest := argv[0], argv[1:]
				argv = rest
				operand := strings.TrimPrefix(flag, "--")
				if slices.ContainsFunc(binding.operands, func(p tool.ArgFlag) bool { return p.Name == operand }) {
					values[operand], argv = rest[0], rest[1:]
					continue
				}
				if cliName, ok := cliFlags[operand]; ok {
					flag = "--" + cliName
				}
				args = append(args, flag)
				if slices.ContainsFunc(schema.Flags, func(f tool.ArgFlag) bool { return f.Name == operand && f.Type != "bool" }) {
					args, argv = append(args, rest[0]), rest[1:]
				}
			}
			args = append(args, binding.addFlags...)
			args = append(args, "--")
			for _, operand := range binding.operands {
				value, ok := values[operand.Name]
				if !ok {
					continue
				}
				if operand.Name == "fields" {
					var fields []string
					if err := json.Unmarshal([]byte(value), &fields); err != nil || len(fields) == 0 {
						return "", "fields must be a JSON array of FIELD=VALUE strings\n", 2
					}
					args = append(args, fields...)
				} else {
					args = append(args, value)
				}
			}
			return mcpExecVerb(ctx, args, stdin, dir)
		},
	}
}
