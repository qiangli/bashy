package mcpcard

import (
	"html/template"
	"strings"
)

// HTML renders the view as a self-contained page for wide and narrow screens.
func (v View) HTML() string {
	var out strings.Builder
	if err := viewPage.Execute(&out, v); err != nil {
		panic(err) // A fixed template over View and an infallible writer.
	}
	return out.String()
}

// The colors, type and spacing come from examples/desk/kit/kit.css.
var viewPage = template.Must(template.New("view").Parse(`<!doctype html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<meta http-equiv="refresh" content="60">
<link rel="icon" href="data:,">
<title>{{or .Title "View"}}</title>
<style>
:root {
  --bg: #f2f2f5; --ink: #18181b; --panel: #fff; --subtle: #f4f4f5;
  --line: #e4e4e7; --primary: #2563eb;
  color-scheme: light;
  font: 15px/1.5 ui-sans-serif, system-ui, -apple-system, "Segoe UI", Roboto, sans-serif;
  background: var(--bg);
  color: var(--ink);
}
@media (prefers-color-scheme: dark) {
  :root {
    --bg: #09090b; --ink: #fafafa; --panel: #18181b; --subtle: #27272a;
    --line: #3f3f46; --primary: #60a5fa;
    color-scheme: dark;
  }
}
body { margin: 0; }
main { max-width: 1160px; margin: auto; padding: clamp(12px, 3vw, 24px); overflow-wrap: anywhere; }
h1 { font-size: 1.5rem; margin: 0 0 16px; }
h2 { font-size: 1.125rem; margin: 0 0 8px; }
section { background: var(--panel); border: 1px solid var(--line); border-radius: 8px; padding: 12px; margin: 8px 0; }
section section { border-width: 0 0 0 2px; border-radius: 0; padding: 0 0 0 8px; }
dl { display: grid; grid-template-columns: minmax(0, 1fr) minmax(0, 3fr); gap: 4px 12px; }
dt, th { font-weight: 650; }
dd { margin: 0; white-space: pre-wrap; }
.table-scroll { max-width: 100%; overflow-x: auto; }
.table-scroll:focus-visible { outline: 2px solid var(--primary); outline-offset: -2px; }
table { border-collapse: collapse; width: 100%; background: var(--panel); }
th, td { border-bottom: 1px solid var(--line); padding: 8px; text-align: left; vertical-align: top; }
th { background: var(--subtle); white-space: nowrap; }
td { min-width: 5rem; white-space: pre-wrap; }
pre, code { font-family: ui-monospace, SFMono-Regular, Menlo, Consolas, monospace; white-space: pre-wrap; overflow-wrap: anywhere; }
</style>
</head>
<body>
<main>
{{if .Title}}<h1>{{.Title}}</h1>{{end}}
{{template "blocks" .Blocks}}
</main>
</body>
</html>
{{define "blocks"}}{{range .}}
{{if eq .Type "section"}}<section>
<h2>{{.Title}}</h2>{{template "blocks" .Blocks}}
</section>
{{else if eq .Type "fields"}}{{if .Fields}}<dl>
{{range .Fields}}<dt>{{.Label}}</dt><dd>{{.Value}}</dd>
{{end}}</dl>{{end}}
{{else if eq .Type "table"}}{{if .Columns}}<div class="table-scroll" tabindex="0" role="region" aria-label="Scrollable table">
<table>
<thead><tr>{{range .Columns}}<th scope="col">{{.}}</th>{{end}}</tr></thead>
<tbody>
{{range .Rows}}<tr>{{range .}}<td>{{.}}</td>{{end}}</tr>
{{end}}</tbody>
</table>
</div>{{end}}
{{else if eq .Type "list"}}<ul>{{range .Items}}<li>{{.}}</li>{{end}}</ul>
{{else if eq .Type "text"}}<pre>{{.Text}}</pre>
{{else if eq .Type "diff"}}<pre>{{.Diff}}</pre>
{{else if eq .Type "actions"}}<ul>{{range .Actions}}<li>{{.Label}} <code>{{.Command}}</code></li>{{end}}</ul>
{{end}}{{end}}{{end}}`))
