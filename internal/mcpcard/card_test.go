package mcpcard

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func fakeCard() Card {
	return ShapePreview("notes", "c0ffee12", "sha256:abc123", "Bigger heading </script><b>x</b>",
		"https://example.test/p/c0ffee12", "-<h1>Old</h1>\n+<h1>New</h1>")
}

func TestURIAndMeta(t *testing.T) {
	c := fakeCard()
	u, err := c.URI()
	if err != nil || u != "ui://shape/notes/c0ffee12" {
		t.Fatalf("uri = %q, %v", u, err)
	}
	m, _ := c.Meta()
	if m["ui"].(map[string]any)["resourceUri"] != u {
		t.Errorf("meta = %v", m)
	}
	bad := c
	bad.Parts = []string{"a/../b"}
	if _, err := bad.URI(); err == nil {
		t.Error("path segment with slash accepted")
	}
}

// Any card renders from its payload, and the text fallback carries every field.
func TestFallbackCarriesSamePayload(t *testing.T) {
	cards := []Card{fakeCard(), {Kind: "room", Parts: []string{"r1"}, Title: "Room r1",
		Fields: []Field{{"Members", "muse, dots"}}, Note: "2 unread",
		Actions: []Action{{Label: "Reply", Tool: "room_post", Args: map[string]any{"room": "r1"}}}}}
	for _, c := range cards {
		txt := c.Text()
		want := []string{c.Title, c.Note}
		for _, f := range c.Fields {
			want = append(want, f.Label+": "+f.Value)
		}
		for _, a := range c.Actions {
			want = append(want, a.Tool, a.Label)
		}
		if c.Diff != "" {
			want = append(want, strings.Split(c.Diff, "\n")...)
		}
		for _, w := range want {
			if !strings.Contains(txt, w) {
				t.Errorf("%s fallback lacks %q:\n%s", c.Kind, w, txt)
			}
		}
		h, err := c.HTML()
		if err != nil {
			t.Fatal(err)
		}
		if strings.Count(h, "</script>") != 2 {
			t.Errorf("payload closed its script element:\n%s", h)
		}
	}
}

// The card script runs under a fake MCP Apps host (node, stubbed DOM).
func runHarness(t *testing.T, scenario string) map[string]any {
	t.Helper()
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node not installed; host-harness test needs it")
	}
	h, err := fakeCard().HTML()
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "card.html"), []byte(h), 0o600); err != nil {
		t.Fatal(err)
	}
	out, err := exec.Command(node, "-e", harnessJS, filepath.Join(dir, "card.html"), scenario).CombinedOutput()
	if err != nil {
		t.Fatalf("harness: %v\n%s", err, out)
	}
	var res map[string]any
	if err := json.Unmarshal(out, &res); err != nil {
		t.Fatalf("harness output %q: %v", out, err)
	}
	return res
}

func TestHostHarness(t *testing.T) {
	t.Run("approve produces shape_approve after initialize", func(t *testing.T) {
		r := runHarness(t, "ok")
		if r["buttonsEnabledBeforeInit"] != false {
			t.Error("buttons enabled before ui/initialize response")
		}
		if r["initializedNotice"] != true {
			t.Error("no ui/notifications/initialized after the response")
		}
		call := r["call"].(map[string]any)
		p := call["params"].(map[string]any)
		args := p["arguments"].(map[string]any)
		if call["method"] != "tools/call" || p["name"] != "shape_approve" || args["digest"] != "sha256:abc123" || args["id"] != "c0ffee12" {
			t.Errorf("call = %v", call)
		}
		if r["extraCalls"].(float64) != 0 {
			t.Error("double click sent a second call")
		}
		if !strings.Contains(r["diffText"].(string), "+<h1>New</h1>") || !strings.Contains(r["body"].(string), "</script><b>x</b>") {
			t.Errorf("payload not rendered as text: %v", r)
		}
	})
	t.Run("delayed init keeps actions disabled until success", func(t *testing.T) {
		r := runHarness(t, "delayed")
		if r["clickBeforeInitSent"] != false || r["call"] == nil {
			t.Errorf("delayed: %v", r)
		}
	})
	t.Run("refused init never enables actions", func(t *testing.T) {
		r := runHarness(t, "refused")
		if r["call"] != nil || r["buttonsEnabled"] != false {
			t.Errorf("refused: %v", r)
		}
	})
	t.Run("non-parent and mismatched messages ignored", func(t *testing.T) {
		r := runHarness(t, "spoof")
		if r["call"] != nil || r["buttonsEnabled"] != false {
			t.Errorf("spoof: %v", r)
		}
	})
	t.Run("tool failure reported and retry allowed", func(t *testing.T) {
		r := runHarness(t, "toolfail")
		if !strings.Contains(r["statusText"].(string), "failed") || r["buttonsEnabled"] != true {
			t.Errorf("toolfail: %v", r)
		}
	})
}

const harnessJS = `
const fs=require("fs"),vm=require("vm");
const html=fs.readFileSync(process.argv[1],"utf8"),scenario=process.argv[2];
const payload=JSON.parse(html.match(/id="payload">([\s\S]*?)<\/script>/)[1]);
const script=html.split("<script>").pop().split("</script>")[0];
function mk(tag){const e={tag,children:[],listeners:{},_text:"",hidden:false,disabled:false,className:"",
 appendChild(c){this.children.push(c);return c},addEventListener(n,f){this.listeners[n]=f},
 get textContent(){return this._text+this.children.map(c=>c.textContent).join("\n")},set textContent(v){this._text=v;this.children=[]}};return e}
const ids={};["title","fields","note","diff","actions","status"].forEach(i=>ids[i]=mk(i));
ids.payload={textContent:JSON.stringify(payload)};
const parent={sent:[],postMessage(m){this.sent.push(m)}};
const other={};
let winL=null;
const timers=[];
const win={parent,addEventListener(n,f){winL=f}};
const ctx={document:{getElementById:i=>ids[i],createElement:mk},window:win,setTimeout:(f,ms)=>timers.push(f),JSON,Object};
vm.createContext(ctx);vm.runInContext(script,ctx);
const deliver=(data,src)=>winL({source:src||parent,data});
const btn=()=>ids.actions.children[0];
const initReq=parent.sent.find(m=>m.method==="ui/initialize");
const out={buttonsEnabledBeforeInit:!btn().disabled};
const ok=id=>({jsonrpc:"2.0",id,result:{protocolVersion:"2025-11-21",hostInfo:{name:"fake"},hostCapabilities:{}}});
const click=()=>btn().listeners.click();
const calls=()=>parent.sent.filter(m=>m.method==="tools/call");
if(scenario==="ok"){deliver(ok(initReq.id));out.initializedNotice=parent.sent.some(m=>m.method==="ui/notifications/initialized");
 click();click();out.extraCalls=calls().length-1;out.call=calls()[0];
 out.diffText=ids.diff.textContent;out.body=ids.fields.textContent}
if(scenario==="delayed"){timers.forEach(f=>f());click();out.clickBeforeInitSent=calls().length>0;deliver(ok(initReq.id));click();out.call=calls()[0]||null}
if(scenario==="refused"){deliver({jsonrpc:"2.0",id:initReq.id,error:{code:-32000,message:"no"}});click();out.call=calls()[0]||null;out.buttonsEnabled=!btn().disabled}
if(scenario==="spoof"){deliver(ok(initReq.id),other);deliver(ok(999));deliver({jsonrpc:"2.0",method:"ui/notifications/tool-input",params:{}});click();out.call=calls()[0]||null;out.buttonsEnabled=!btn().disabled}
if(scenario==="toolfail"){deliver(ok(initReq.id));click();const c=calls()[0];deliver({jsonrpc:"2.0",id:c.id,error:{code:-1,message:"boom"}});out.statusText=ids.status.textContent;out.buttonsEnabled=!btn().disabled}
console.log(JSON.stringify(out));
`
