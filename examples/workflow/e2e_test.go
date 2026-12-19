package workflow

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

// TestDefaultIssueLoop exercises the shipped scripts with only outside doors
// replaced. It runs twice: linked experts, then one owner and one agent.
func TestDefaultIssueLoop(t *testing.T) {
	for _, solo := range []bool{false, true} {
		name := "linked-experts"
		if solo {
			name = "single-person-single-tool"
		}
		t.Run(name, func(t *testing.T) {
			home := t.TempDir()
			binDir := filepath.Join(home, "bin")
			if err := os.Mkdir(binDir, 0755); err != nil {
				t.Fatal(err)
			}
			fake := filepath.Join(binDir, "bashy")
			if err := os.WriteFile(fake, []byte(e2eFakeBashy), 0755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(binDir, "gh"), []byte(e2eFakeGH), 0755); err != nil {
				t.Fatal(err)
			}
			root := moduleRoot(t)
			env := []string{
				"PATH=" + binDir + string(os.PathListSeparator) + os.Getenv("PATH"),
				"WORKFLOW_BASHY_BIN=" + fake, "TRIAGE_BASHY_BIN=" + fake,
				"RESEARCH_BASHY_BIN=" + fake, "RESEARCH_GH_BIN=" + filepath.Join(binDir, "gh"),
				"E2E_REAL=" + bashyBin(t), "E2E_WORKFLOW=" + filepath.Join(root, "examples/workflow/workflow.bsh"),
				"E2E_TRIAGE=" + filepath.Join(root, "examples/triage/triage.bsh"),
				"E2E_RESEARCH=" + filepath.Join(root, "examples/research/research.bsh"),
				"WORKFLOW_NOW=2026-12-02T12:00:00Z",
			}
			call := func(args ...string) string {
				t.Helper()
				out, code := runWithEnv(t, home, env, args...)
				if code != 0 {
					t.Fatalf("workflow %v: exit %d: %s", args, code, out)
				}
				return out
			}
			call("init")
			active := filepath.Join(home, "workflows/default.yaml")
			raw, err := os.ReadFile(active)
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(string(raw), "holders: [owner]") {
				t.Fatalf("starter must be solo: %s", raw)
			}
			if !strings.Contains(string(raw), "app: APP") {
				t.Fatalf("starter must name the owner's app placeholder: %s", raw)
			}
			if !strings.Contains(call("check", "default"), "contract ok") {
				t.Fatal("starter contract")
			}
			// The owner invites one assistant. The linked case also puts expert
			// agents in the triage and research links; the solo case leaves both
			// roles on the one owner agent.
			if err := os.WriteFile(filepath.Join(home, "agents.json"), []byte(`["owner-agent","triage-agent","research-agent","other-agent"]`), 0600); err != nil {
				t.Fatal(err)
			}
			call("link", "default", "owner", "owner-agent")
			copy, err := os.ReadFile(active)
			if err != nil {
				t.Fatal(err)
			}
			configured := strings.Replace(string(copy), "app: APP", "app: receipt-app", 1)
			if !solo {
				configured = strings.Replace(configured, "actor: owner, via: bashy triage --from room:issues", "actor: triage, via: bashy triage --from room:issues", 1)
				configured = strings.Replace(configured, "actor: owner, via: bashy research STORY --run RUN", "actor: research, via: bashy research STORY --run RUN", 1)
				configured = strings.Replace(configured, "steps:\n", "roles: {triage: classifies posts, research: sketches solutions}\nsteps:\n", 1)
			}
			if err := os.WriteFile(active, []byte(configured), 0600); err != nil {
				t.Fatal(err)
			}
			if !solo {
				call("link", "default", "triage", "triage-agent")
				call("link", "default", "research", "research-agent")
			}
			call("check", "default")
			workflowBeforeRun, err := os.ReadFile(active)
			if err != nil {
				t.Fatal(err)
			}
			// Research charges the run. The runner holds its run-file lock while
			// delegating, so the charge is made between start and run.
			call("start", "default", "--id", "issue-run")
			for _, invocation := range [][]string{{"triage", "--from", "gh:acme/shop"}, {"triage", "--from", "room:issues"}} {
				e2eScript(t, home, env, invocation...)
			}
			for _, item := range e2eItems(t, home) {
				e2eScript(t, home, env, "research", item.ID, "--run", "issue-run")
			}
			call("run", "default", "--id", "issue-run")
			items := e2eItems(t, home)
			if len(items) != 2 || !strings.Contains(items[0].Body, "Research solution sketch") || !strings.Contains(items[0].Body, "Sources") || !strings.Contains(items[1].Body, "Research solution sketch") {
				t.Fatalf("GitHub and room posts must become researched stories: %+v", items)
			}
			if !strings.Contains(items[0].Body, "https://example.test/source") {
				t.Fatalf("missing source: %+v", items[0])
			}
			r := e2eRun(t, home, "issue-run")
			if r.Result != "ok" || len(r.Charges) == 0 {
				t.Fatalf("auto run must finish and charge research: %+v", r)
			}
			if notices := e2eLines(t, filepath.Join(home, "notices")); len(notices) != 1 {
				t.Fatalf("one owner notice, got %v", notices)
			}
			if requests := e2eLines(t, filepath.Join(home, "requests")); len(requests) != 0 {
				t.Fatalf("auto required a person: %v", requests)
			}
			appVersion := filepath.Join(home, "apps/receipt-app/active")
			if got, err := os.ReadFile(appVersion); err != nil || string(got) != "v2: Resolved from story" {
				t.Fatalf("app candidate did not go live: %q, %v", got, err)
			}
			if after, err := os.ReadFile(active); err != nil || string(after) != string(workflowBeforeRun) {
				t.Fatalf("auto changed the workflow copy: %v", err)
			}
			if got := e2eLines(t, filepath.Join(home, "shape-calls")); strings.Join(got, "\n") != "wish receipt-app\nverify receipt-app candidate-1\nautonomy receipt-app\napprove receipt-app candidate-1" {
				t.Fatalf("app shape loop: %v", got)
			}
			if got := e2eLines(t, filepath.Join(home, "deliveries")); len(got) != 1 || got[0] != "receipt-app active=v2: Resolved from story" {
				t.Fatalf("app delivery outcome: %v", got)
			}

			// An item requiring a credential change is explicitly refused by
			// the fake delegate; the runner creates one owner decision.
			if err := os.WriteFile(filepath.Join(home, "mode"), []byte("credentials"), 0600); err != nil {
				t.Fatal(err)
			}
			call("run", "default", "--id", "credentials-run")
			credentialItem := false
			for _, item := range e2eItems(t, home) {
				if strings.Contains(item.Title, "Change credentials") {
					credentialItem = true
				}
			}
			if !credentialItem {
				t.Fatal("credentials issue was not filed before owner escalation")
			}
			if rr := e2eRun(t, home, "credentials-run"); !rr.WaitingEscalation || rr.ApprovalID == "" {
				t.Fatalf("non-delegable item: %+v", rr)
			}
			if got := len(e2eLines(t, filepath.Join(home, "requests"))); got != 1 {
				t.Fatalf("one go/no-go, got %d", got)
			}
			if got, _ := os.ReadFile(appVersion); string(got) != "v2: Resolved from story" {
				t.Fatalf("credentials item changed app without owner decision: %q", got)
			}
			if notices := e2eLines(t, filepath.Join(home, "notices")); len(notices) != 1 {
				t.Fatalf("credentials item produced an auto notice: %v", notices)
			}
			os.Remove(filepath.Join(home, "mode"))

			// A charged run stops at its budget, even when the delegate reports
			// success; resuming it must not ask twice.
			copy, _ = os.ReadFile(active)
			limited := strings.Replace(string(copy), "tokens: 3000000", "tokens: 1", 1)
			if err := os.WriteFile(active, []byte(limited), 0600); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(home, "mode"), []byte("expensive"), 0600); err != nil {
				t.Fatal(err)
			}
			call("run", "default", "--id", "budget-run")
			call("run", "default", "--id", "budget-run")
			if rr := e2eRun(t, home, "budget-run"); !rr.WaitingEscalation || rr.ApprovalID == "" {
				t.Fatalf("budget: %+v", rr)
			}
			if got := len(e2eLines(t, filepath.Join(home, "requests"))); got != 2 {
				t.Fatalf("budget escalated more than once: %d", got)
			}
			os.Remove(filepath.Join(home, "mode"))
			if err := os.WriteFile(active, copy, 0600); err != nil {
				t.Fatal(err)
			}

			// A link keeps the removed name as evidence, but cannot execute it.
			if !solo {
				call("unlink", "default", "triage", "triage-agent")
			}
			call("link", "default", "triage", "other-agent")
			removed, _ := os.ReadFile(active)
			var recipe map[string]any
			if err := yaml.Unmarshal(removed, &recipe); err != nil {
				t.Fatal(err)
			}
			steps := recipe["steps"].([]any)
			steps[1].(map[string]any)["actor"] = "triage"
			text, err := yaml.Marshal(recipe)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(active, text, 0600); err != nil {
				t.Fatal(err)
			}
			cmd := exec.Command(fake, "agent", "rm", "other-agent")
			cmd.Env = append(os.Environ(), "BASHY_HOME="+home)
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("agent rm: %v %s", err, out)
			}
			call("run", "default", "--id", "removed-run")
			if rr := e2eRun(t, home, "removed-run"); !rr.WaitingEscalation || rr.ApprovalID == "" {
				t.Fatalf("removed agent was delegated: %+v", rr)
			}
			if got := len(e2eLines(t, filepath.Join(home, "requests"))); got != 3 {
				t.Fatalf("removed agent escalation count: %d", got)
			}
			cmd = exec.Command(fake, "shape", "undo", "receipt-app")
			cmd.Env = append(os.Environ(), "BASHY_HOME="+home)
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("shape undo: %v %s", err, out)
			}
			if got, _ := os.ReadFile(appVersion); string(got) != "v1" {
				t.Fatalf("app undo: %q", got)
			}
		})
	}
}

type e2eItem struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	Body  string `json:"body"`
}

func e2eItems(t *testing.T, home string) []e2eItem {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(home, "items.json"))
	if err != nil {
		t.Fatal(err)
	}
	var items []e2eItem
	if err = json.Unmarshal(raw, &items); err != nil {
		t.Fatal(err)
	}
	return items
}

type e2eRecord struct {
	Result            string `json:"result"`
	Charges           []any  `json:"charges"`
	WaitingEscalation bool   `json:"waiting_escalation"`
	ApprovalID        string `json:"approval_id"`
}

func e2eRun(t *testing.T, home, id string) e2eRecord {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(home, "workflows/runs", id+".json"))
	if err != nil {
		t.Fatal(err)
	}
	var r e2eRecord
	if err = json.Unmarshal(raw, &r); err != nil {
		t.Fatal(err)
	}
	return r
}
func e2eLines(t *testing.T, path string) []string {
	t.Helper()
	raw, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		t.Fatal(err)
	}
	return strings.FieldsFunc(strings.TrimSpace(string(raw)), func(r rune) bool { return r == '\n' })
}

func e2eScript(t *testing.T, home string, env []string, args ...string) {
	t.Helper()
	root := moduleRoot(t)
	script := filepath.Join(root, "examples", args[0], args[0]+".bsh")
	cmd := exec.Command(bashyBin(t), append([]string{"--bashsharp", script}, args[1:]...)...)
	cmd.Env = append(append(os.Environ(), "BASHY_HOME="+home, "BASHY_HINTS=off"), env...)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v: %v\n%s", args, err, out)
	}
}

const e2eFakeGH = `#!/usr/bin/env python3
import json,os,pathlib,sys
a=sys.argv[1:]
if a[:2]==['issue','list']:
 issues=[{'number':7,'title':'Feature: export receipts','body':'Please add receipt export','labels':[{'name':'feature'}],'url':'https://github.test/acme/shop/issues/7','author':{'login':'alice'}}]
 mode=pathlib.Path(os.environ['BASHY_HOME'])/'mode'
 if mode.exists() and mode.read_text()=='credentials':
  issues.append({'number':8,'title':'Change credentials for receipts','body':'Rotate the account credentials','labels':[],'url':'https://github.test/acme/shop/issues/8','author':{'login':'alice'}})
 print(json.dumps(issues))
elif a[:2]==['search','code'] or a[:2]==['search','issues']:
 print('[]')
else: raise SystemExit('unexpected gh '+repr(a))
`

const e2eFakeBashy = `#!/usr/bin/env python3
import json,os,pathlib,re,subprocess,sys
h=pathlib.Path(os.environ['BASHY_HOME']); a=sys.argv[1:]
def load(p,default): return json.loads(p.read_text()) if p.exists() else default
def save(p,v): p.write_text(json.dumps(v))
def log(p,v):
 with p.open('a') as f: f.write(v+'\n')
def script(name,*args):
 p=os.environ['E2E_'+name.upper()]
 r=subprocess.run([os.environ['E2E_REAL'],'--bashsharp',p,*args],capture_output=True,text=True,env=os.environ,timeout=90)
 if r.returncode: raise SystemExit(name+' '+repr(args)+': '+r.stdout+r.stderr)
 return r.stdout
if a[:2]==['agent','show']:
 if a[2] in load(h/'agents.json',[]): print('agent '+a[2])
 else: sys.exit(1)
elif a[:2]==['agent','rm']:
 agents=load(h/'agents.json',[]); agents.remove(a[2]); save(h/'agents.json',agents)
elif a[:2]==['meet','read']:
 assert a[2]=='issues' and '--peek' in a and '--json' in a,a
 print(json.dumps({'round':0,'speaker':'bob','role':'human','kind':'human','text':'Feature: add warranty reminder','ts':'2026-12-02T12:00:00Z'}))
elif a[:2]==['todo','list']:
 print(json.dumps({'t':'header'}))
 for i in load(h/'items.json',[]):
  print(json.dumps({'t':'node','kind':'todo','attrs':{k:i[k] for k in ('id','title','kind','priority','labels')}}))
elif a[:2]==['todo','show']:
 print(json.dumps({'t':'header'}))
 for i in load(h/'items.json',[]):
  if i['id']==a[2]: print(json.dumps({'t':'node','kind':'todo','attrs':i})); break
 else: sys.exit(1)
elif a[:2]==['feedback','request']:
 # Triage files a feedback observation first, then edits its todo metadata.
 assert a[a.index('--source')+1]=='triage' and a[a.index('--signature')+1]==a[a.index('--ref')+1]
 items=load(h/'items.json',[])
 i={'id':'fb-%012x'%(len(items)+1),'body':a[a.index('--')+1],'kind':a[a.index('--kind')+1],'status':'todo'}
 items.append(i); save(h/'items.json',items); print(i['id'])
elif a[:2]==['todo','edit']:
 items=load(h/'items.json',[])
 for i in items:
  if i['id']!=a[2]: continue
  if '--title' in a:
   for key in ('title','priority','kind'): i[key]=a[a.index('--'+key)+1]
   i['labels']=[a[a.index('--label')+1]]
  else: i['body']=sys.stdin.read()
  break
 else: sys.exit(1)
 save(h/'items.json',items)
elif a[:1]==['search']:
 print(json.dumps({'results':[{'title':'Receipt design','url':'https://example.test/source','snippet':'Use a stable receipt identifier.'}]}))
elif a[:2]==['workflow','charge']:
 print(script('workflow',*a[1:]),end='')
elif a[:2]==['approve','request']:
 req=load(h/'requests.json',[]); key=a[a.index('--key')+1]; req.append(key); save(h/'requests.json',req); log(h/'requests',key); print(json.dumps({'id':'decision-'+str(len(req))}))
elif a[:2]==['approve','show']:
 print(json.dumps({'id':a[-1],'state':'pending'}))
elif a[:1]==['shape']:
 verb=a[1]; app=a[2]; assert app=='receipt-app',a
 d=h/'apps'/app; d.mkdir(parents=True,exist_ok=True)
 active=d/'active'
 if not active.exists(): active.write_text('v1')
 log(h/'shape-calls',verb+' '+app+(' '+a[3] if verb in ('verify','approve') else ''))
 if verb=='wish':
  assert a[3]=='resolve researched stories',a
  (d/'candidate-1').write_text('v2: Resolved from story')
  print(json.dumps({'candidate':'candidate-1','status':'ready'}))
 elif verb=='verify':
  assert a[3]=='candidate-1' and (d/a[3]).exists(),a
  print(json.dumps({'pass':True,'status':'verified'}))
 elif verb=='autonomy': print(json.dumps({'level':'auto'}))
 elif verb=='approve':
  assert a[3]=='candidate-1' and (d/a[3]).exists(),a
  (d/'previous').write_text(active.read_text()); active.write_text((d/a[3]).read_text())
  print(json.dumps({'active':'v2'}))
 elif verb=='undo':
  active.write_text((d/'previous').read_text()); print(json.dumps({'active':'v1'}))
 else: raise SystemExit('unexpected shape '+repr(a))
elif a[:1]==['delegate']:
 prompt=a[2]; mode=(h/'mode').read_text() if (h/'mode').exists() else ''
 if a[-1]=='--json':
  step=re.search(r'step ([a-z-]+)',prompt).group(1); run=re.search(r'run ([a-z-]+)',prompt).group(1)
  if mode=='credentials' and step=='shape' and any('credentials' in i['title'].lower() for i in load(h/'items.json',[])):
   print(json.dumps({'escalate':True})); sys.exit(0)
  if step=='intake': script('triage','--from','gh:acme/shop')
  elif step=='triage': script('triage','--from','room:issues')
  elif step=='research': pass # charged before the runner takes its file lock
  elif step=='shape':
   r=subprocess.run([sys.argv[0],'shape','wish','receipt-app','resolve researched stories'],capture_output=True,text=True,env=os.environ)
   if r.returncode: raise SystemExit(r.stderr)
   r=subprocess.run([sys.argv[0],'shape','verify','receipt-app','candidate-1'],capture_output=True,text=True,env=os.environ)
   if r.returncode: raise SystemExit(r.stderr)
  elif step=='decide':
   r=subprocess.run([sys.argv[0],'shape','autonomy','receipt-app'],capture_output=True,text=True,env=os.environ)
   if json.loads(r.stdout)['level']=='auto':
    r=subprocess.run([sys.argv[0],'shape','approve','receipt-app','candidate-1'],capture_output=True,text=True,env=os.environ)
    if r.returncode: raise SystemExit(r.stderr)
    log(h/'notices','owner: app candidate auto activated; undo available')
   else: raise SystemExit('unexpected D9 level')
  elif step=='deliver': log(h/'deliveries','receipt-app active='+str((h/'apps/receipt-app/active').read_text()))
  else: raise SystemExit('unknown step '+step)
  print(json.dumps({'usage':{'total':2 if mode=='expensive' else 0}}))
 else: raise SystemExit('unexpected delegate '+repr(a))
else: raise SystemExit('unexpected bashy '+repr(a))
`
