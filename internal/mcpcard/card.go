// Package mcpcard is the one generic in-chat card framework for MCP Apps
// hosts: a ui:// resource template (mime text/html;profile=mcp-app) with
// shared chrome and palette, standard ui/ and tools/call messages only, an
// inline layout that works on mobile, and a text fallback generated from the
// same payload. The shape preview is the first card; room and shared-app
// cards reuse it with their own payloads, not their own renderers.
//
// A card action is a request: the button asks the host to call a tool, and
// the cloud-side digest-bound approval stays authoritative.
package mcpcard

import (
	"encoding/json"
	"fmt"
	"html"
	"regexp"
	"strings"
)

// MIME is the MCP Apps resource mime type.
const MIME = "text/html;profile=mcp-app"

// Field is one labelled value, shown in the card and in the fallback.
type Field struct {
	Label string `json:"label"`
	Value string `json:"value"`
}

// Action is a button that asks the host to call a tool.
type Action struct {
	Label string         `json:"label"`
	Tool  string         `json:"tool"`
	Args  map[string]any `json:"args,omitempty"`
	Style string         `json:"style,omitempty"` // "primary", "danger" or ""
}

// Card is the payload every card renders from.
type Card struct {
	Kind    string   `json:"kind"` // first ui:// path segment, e.g. "shape"
	Title   string   `json:"title"`
	Fields  []Field  `json:"fields,omitempty"`
	Diff    string   `json:"diff,omitempty"` // unified-diff style lines
	Note    string   `json:"note,omitempty"`
	Actions []Action `json:"actions,omitempty"`
	// Parts are the remaining ui:// path segments, e.g. app and candidate.
	Parts []string `json:"parts,omitempty"`
}

var segment = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*$`)

// URI is the card's ui:// resource URI, ui://<kind>/<part>/...
func (c Card) URI() (string, error) {
	segs := append([]string{c.Kind}, c.Parts...)
	for _, s := range segs {
		if !segment.MatchString(s) {
			return "", fmt.Errorf("mcpcard: invalid uri segment %q", s)
		}
	}
	return "ui://" + strings.Join(segs, "/"), nil
}

// Meta is the tool-result/tool _meta that points the host at the card.
func (c Card) Meta() (map[string]any, error) {
	u, err := c.URI()
	if err != nil {
		return nil, err
	}
	return map[string]any{"ui": map[string]any{"resourceUri": u}}, nil
}

// Text is the fallback every non-rendering client sees; it carries every
// field of the payload.
func (c Card) Text() string {
	var b strings.Builder
	b.WriteString(c.Title + "\n")
	for _, f := range c.Fields {
		fmt.Fprintf(&b, "%s: %s\n", f.Label, f.Value)
	}
	if c.Note != "" {
		b.WriteString(c.Note + "\n")
	}
	if c.Diff != "" {
		b.WriteString("Diff:\n" + strings.TrimRight(c.Diff, "\n") + "\n")
	}
	for _, a := range c.Actions {
		args, _ := json.Marshal(a.Args)
		fmt.Fprintf(&b, "Action %s: call %s %s\n", a.Label, a.Tool, args)
	}
	return b.String()
}

// HTML renders the card resource. The payload travels as inert JSON and the
// script writes it with textContent only, so payload text is never markup.
func (c Card) HTML() (string, error) {
	data, err := json.Marshal(c)
	if err != nil {
		return "", err
	}
	// json.Marshal escapes <, > and & (and U+2028/9), so the payload cannot
	// close its script element or open a comment.
	safe := string(data)
	return strings.Replace(strings.Replace(page, "{{TITLE}}", html.EscapeString(c.Title), 1),
		"{{PAYLOAD}}", safe, 1), nil
}

const page = `<!doctype html>
<html lang="en"><head><meta charset="utf-8">
<meta name="viewport" content="width=device-width,initial-scale=1">
<title>{{TITLE}}</title>
<style>
:root{--bg:#fbf8f3;--fg:#2b2622;--mut:#6f655c;--line:#e0d8cd;--acc:#b4531f;--ok:#2f6f4f;--bad:#a12d2d}
@media(prefers-color-scheme:dark){:root{--bg:#1d1a17;--fg:#efe8df;--mut:#a39a90;--line:#3a352f;--acc:#e08a57;--ok:#6fbf94;--bad:#e27b7b}}
*{box-sizing:border-box}body{margin:0;padding:12px;background:var(--bg);color:var(--fg);font:15px/1.4 system-ui,sans-serif}
h1{font-size:1.1em;margin:0 0 8px}dl{margin:0;display:grid;grid-template-columns:max-content 1fr;gap:2px 12px}
dt{color:var(--mut)}dd{margin:0;word-break:break-word}
pre{margin:10px 0;padding:8px;border:1px solid var(--line);border-radius:6px;overflow:auto;max-height:40vh;font:12px/1.4 ui-monospace,monospace}
.add{color:var(--ok)}.del{color:var(--bad)}#note,#status{color:var(--mut);margin:8px 0}
#actions{display:flex;flex-wrap:wrap;gap:8px;margin-top:10px}
button{min-height:44px;padding:0 16px;border:1px solid var(--line);border-radius:8px;background:transparent;color:var(--fg);font:inherit}
button.primary{background:var(--acc);border-color:var(--acc);color:#fff}button.danger{color:var(--bad);border-color:var(--bad)}
button:disabled{opacity:.5}
</style></head><body>
<h1 id="title"></h1><dl id="fields"></dl><p id="note"></p><pre id="diff" hidden></pre>
<div id="actions"></div><p id="status" role="status"></p>
<script type="application/json" id="payload">{{PAYLOAD}}</script>
<script>
(function(){
var card=JSON.parse(document.getElementById("payload").textContent);
var $=function(i){return document.getElementById(i)};
var ready=false,busy=false,nextId=1,initId=0,pending={},buttons=[];
function status(t){$("status").textContent=t}
function el(tag,text,cls){var e=document.createElement(tag);if(text!=null)e.textContent=text;if(cls)e.className=cls;return e}
$("title").textContent=card.title;
(card.fields||[]).forEach(function(f){var d=$("fields");d.appendChild(el("dt",f.label));d.appendChild(el("dd",f.value))});
$("note").textContent=card.note||"";
if(card.diff){var p=$("diff");p.hidden=false;card.diff.split("\n").forEach(function(l){
 p.appendChild(el("div",l||" ",l[0]==="+"?"add":l[0]==="-"?"del":""))})}
if(window.parent===window)return;
function send(m){m.jsonrpc="2.0";window.parent.postMessage(m,"*")}
function request(method,params,cb){var id=nextId++;pending[id]=cb;send({id:id,method:method,params:params});return id}
function setButtons(){buttons.forEach(function(b){b.disabled=!ready||busy})}
(card.actions||[]).forEach(function(a){
 var b=el("button",a.label,a.style||"");b.disabled=true;
 b.addEventListener("click",function(){
  if(!ready||busy)return;busy=true;setButtons();status("Asking the host to "+a.label+"...");
  request("tools/call",{name:a.tool,arguments:a.args||{}},function(m){
   busy=false;setButtons();
   status(m.error?a.label+" failed: "+(m.error.message||"error"):a.label+" requested; the cloud confirms.")})});
 buttons.push(b);$("actions").appendChild(b)});
window.addEventListener("message",function(ev){
 if(ev.source!==window.parent)return;
 var m=ev.data;if(!m||typeof m!=="object"||m.jsonrpc!=="2.0"||m.method||!(m.id in pending))return;
 var cb=pending[m.id];delete pending[m.id];cb(m)});
status("Connecting to the host...");
initId=request("ui/initialize",{protocolVersion:"2025-11-21",appInfo:{name:"dhnt-card",version:"1.0.0"},appCapabilities:{}},function(m){
 if(m.error||!m.result||typeof m.result!=="object"){status("The host refused the card; use the text answer.");return}
 ready=true;send({method:"ui/notifications/initialized",params:{}});setButtons();status("")});
setTimeout(function(){if(!ready&&Object.prototype.hasOwnProperty.call(pending,initId)){status("The host did not answer; use the text answer.")}},5000);
})();
</script></body></html>
`

// ShapePreview is the first card: a shaped candidate's preview with its
// diff and Approve / Undo, which ask the host to call the typed tools.
func ShapePreview(app, candidate, digest, summary, previewURL, diff string) Card {
	args := map[string]any{"app": app, "id": candidate}
	approve := map[string]any{"app": app, "id": candidate, "digest": digest}
	return Card{
		Kind: "shape", Parts: []string{app, candidate},
		Title: "Candidate " + candidate + " for " + app,
		Fields: []Field{{"App", app}, {"Candidate", candidate}, {"Digest", digest},
			{"Summary", summary}, {"Preview", previewURL}},
		Diff: diff,
		Note: "Approve is a request; the approval is bound to the digest above.",
		Actions: []Action{
			{Label: "Approve", Tool: "shape_approve", Args: approve, Style: "primary"},
			{Label: "Undo", Tool: "shape_undo", Args: args, Style: "danger"},
		},
	}
}
