package mcpcard

import (
	_ "embed"
	"html/template"
	"strings"
)

//go:embed view.css
var viewCSS string

//go:embed view.html
var appPage string

// AppHTML returns the shared, self-contained MCP Apps resource.
func AppHTML() string { return strings.Replace(appPage, "/* view CSS */", viewCSS, 1) }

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
` + viewCSS + `</style>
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
{{else if eq .Type "text" "gauge"}}<pre>{{.Text}}</pre>
{{else if eq .Type "diff"}}<pre>{{.Diff}}</pre>
{{else if eq .Type "actions"}}<ul>{{range .Actions}}<li>{{.Label}} <code>{{.Command}}</code></li>{{end}}</ul>
{{end}}{{end}}{{end}}`))
