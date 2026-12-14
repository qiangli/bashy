package mcpcard

import (
	"os/exec"
	"strings"
	"testing"
)

func TestViewAppHTML(t *testing.T) {
	html := AppHTML()
	for _, forbidden := range []string{"http://", "https://", "innerHTML", "fetch(", "<button"} {
		if strings.Contains(html, forbidden) {
			t.Fatalf("embedded view contains %q", forbidden)
		}
	}
	for _, required := range []string{viewCSS, "ui/initialize", "ui/notifications/initialized", "ui/notifications/tool-result", "dhnt.view/v1", "textContent", "case 'actions'", "case 'diff'"} {
		if !strings.Contains(html, required) {
			t.Fatalf("missing %q", required)
		}
	}
}

func TestViewRecordSectionTitle(t *testing.T) {
	for _, tc := range []struct{ record, want string }{
		{`"app":"fallback","id":"id","name":"name","title":"title"`, "title"},
		{`"app":"fallback","id":"id","name":"name"`, "name"},
		{`"app":"fallback","id":12`, "12"},
		{`"count":2,"app":"first","other":"second"`, "first"},
		{`"count":2`, "1"},
	} {
		view, err := FromJSON("", []byte("[{"+tc.record+`,"children":[{"x":1}]}]`))
		if err != nil {
			t.Fatal(err)
		}
		if view.Blocks[0].Title != tc.want {
			t.Fatalf("%s: %q", tc.record, view.Blocks[0].Title)
		}
	}
}

// Simulate the MCP host and a person's explicit request. Neither a tool
// result nor a view action may initiate a command by itself.
func TestViewAppRefresh(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node is needed for the MCP app harness")
	}
	const harness = `
const assert = require('node:assert/strict');
const sent = [];
const parent = {postMessage: message => sent.push(message)};
let receive, refresh;
const window = {addEventListener: (_,fn) => receive = data => fn({source:parent,data:{jsonrpc:'2.0',...data}})};
const node = () => ({append(){}, replaceChildren(){}, addEventListener(event,fn){if(event==='click')refresh=fn;}});
const document = {getElementById:node,createElement:node};
const script = require('node:fs').readFileSync(0,'utf8').split('<script>')[1].split('</script>')[0];
eval(script);
const calls = () => sent.filter(x=>x.method==='tools/call');
const result = {_meta:{'dhnt.view/v1':{blocks:[{type:'actions',actions:[{label:'copy',command:'echo example'}]}]}}};
const show = () => receive({method:'ui/notifications/tool-result',params:result});
show();
assert.equal(refresh, undefined);
const input = {args:['-c','echo hello','--json'],dir:'repo'};
result._meta['bashy/ui-refresh'] = input;
show();
assert.equal(calls().length,0);
refresh();
assert.deepEqual(calls().map(c=>c.params),[{name:'ui',arguments:input}]);
receive({id:calls()[0].id,result});
assert.equal(calls().length,1);
`
	cmd := exec.Command(node, "-e", harness)
	cmd.Stdin = strings.NewReader(AppHTML())
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("MCP app: %v\n%s", err, out)
	}
}
