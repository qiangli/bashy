package agentos
import("bytes";"net/http";"net/http/httptest";"os";"path/filepath";"testing";"github.com/qiangli/yoke/pkg/principal")
func TestReviewRemoteAgentCannotAcceptDatabase(t *testing.T){
old:=shapeCallerIdentity;t.Cleanup(func(){shapeCallerIdentity=old});shapeCallerIdentity=func()principal.CallerIdentity{return principal.CallerIdentity{Agent:"synthetic-agent"}}
seen:=false
srv:=httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){seen=true;w.Header().Set("Content-Type","application/json");w.Write([]byte(`{"id":"c1"}`))}));defer srv.Close()
cookie:=filepath.Join(t.TempDir(),"cookie");os.WriteFile(cookie,[]byte("synthetic-session"),0600)
cmd:=bashyShapeCmd();cmd.SetOut(&bytes.Buffer{});cmd.SetErr(&bytes.Buffer{});cmd.SetArgs([]string{"--remote",srv.URL,"--cookie-file",cookie,"accept-db","notes","c1"})
err:=cmd.Execute();if seen||err==nil{t.Fatalf("agent accept-db reached remote=%v, err=%v; want refusal before sending",seen,err)}
}
