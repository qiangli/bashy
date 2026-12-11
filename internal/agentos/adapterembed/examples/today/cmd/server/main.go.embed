package main

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"html/template"
	"log"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

//go:embed index.html
var page string

//go:embed view.json
var view []byte

type config struct {
	bashy, home, userHome, group, host string
}

func (cfg config) readToday(ctx context.Context) ([]byte, error) {
	args := []string{"today", "--json"}
	if cfg.group != "" {
		args = append(args, "--group", cfg.group)
	}
	cmd := exec.CommandContext(ctx, cfg.bashy, args...)
	cmd.Dir = cfg.userHome
	cmd.Env = append(os.Environ(), "HOME="+cfg.userHome, "USERPROFILE="+cfg.userHome, "BASHY_HOME="+cfg.home)
	// The console starts shaped servers with a minimal PATH. The registered
	// Today command and the adapters it calls can resolve bashy by name.
	if filepath.IsAbs(cfg.bashy) {
		cmd.Env = append(cmd.Env, "PATH="+filepath.Dir(cfg.bashy)+string(os.PathListSeparator)+os.Getenv("PATH"))
	}
	if cfg.host != "" {
		cmd.Env = append(cmd.Env, "BASHY_TODAY_HOST="+cfg.host)
	}
	out, err := cmd.Output()
	if err != nil {
		detail := ""
		var exit *exec.ExitError
		if errors.As(err, &exit) {
			detail = ": " + strings.TrimSpace(string(exit.Stderr))
		}
		return out, fmt.Errorf("ran %s %s (HOME=%s BASHY_HOME=%s): %w%s", cfg.bashy, strings.Join(args, " "), cfg.userHome, cfg.home, err, detail)
	}
	return out, nil
}

// liveView serves the active version's view.json. The embedded copy is only
// the fallback: it is frozen at build time, so a shaped edit to the file would
// otherwise never reach a running server that was not rebuilt.
func liveView() []byte {
	exe, _ := os.Executable()
	for _, p := range []string{filepath.Join("cmd", "server", "view.json"), "view.json", filepath.Join(filepath.Dir(exe), "view.json")} {
		if data, err := os.ReadFile(p); err == nil && json.Valid(data) {
			return data
		}
	}
	return view
}

var groupName = regexp.MustCompile(`^[a-z][a-z0-9-]*$`)

func (cfg config) defaultsGroup() string {
	if cfg.group == "" {
		data, err := os.ReadFile(filepath.Join(cfg.home, "apps", "today", "defaults-from"))
		if group := strings.TrimSpace(string(data)); err == nil && group != "today" && groupName.MatchString(group) {
			return group
		}
	}
	return ""
}

func viewHandler(cfg config, read func(context.Context) ([]byte, error)) http.Handler {
	mux := http.NewServeMux()
	html := template.Must(template.New("today").Parse(page))
	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		if err := html.Execute(w, cfg.defaultsGroup()); err != nil {
			log.Print(err)
		}
	})
	mux.HandleFunc("GET /view.json", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(liveView())
	})
	mux.HandleFunc("GET /data.json", func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 45*time.Second)
		defer cancel()
		w.Header().Set("Cache-Control", "no-store")
		data, err := read(ctx)
		if err != nil || !json.Valid(data) {
			message := "Today returned invalid JSON."
			if err != nil {
				log.Printf("today: %v", err)
				message = "Today could not read its sources (" + err.Error() + ")."
			}
			next := "bashy today --json"
			if cfg.group != "" {
				next += " --group " + cfg.group
			}
			http.Error(w, message+" Run "+next+".", http.StatusBadGateway)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(data)
	})
	return mux
}

func main() {
	addr := flag.String("addr", "127.0.0.1:8090", "loopback address")
	var cfg config
	flag.StringVar(&cfg.bashy, "bashy", "bashy", "Bashy executable")
	flag.StringVar(&cfg.home, "home", "", "Bashy home")
	flag.StringVar(&cfg.userHome, "user-home", "", "user home")
	flag.StringVar(&cfg.host, "host", "", "host whose team app grants are shown")
	flag.StringVar(&cfg.group, "group", "", "team audience")
	flag.Parse()
	if cfg.userHome == "" {
		cfg.userHome, _ = os.UserHomeDir()
	}
	if cfg.home == "" {
		cfg.home = filepath.Join(cfg.userHome, ".bashy")
	}
	log.Fatal((&http.Server{
		Addr: *addr, Handler: viewHandler(cfg, cfg.readToday),
		ReadHeaderTimeout: 5 * time.Second, ErrorLog: log.New(os.Stderr, "today: ", 0),
	}).ListenAndServe())
}
