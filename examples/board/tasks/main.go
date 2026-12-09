package main

import (
	"bytes"
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"flag"
	"html/template"
	"io"
	"log"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"time"
)

//go:embed index.html
var page string

type task struct {
	ID, Title, State, Assignee string
}

type column struct {
	Title string
	Tasks []task
}

// Todo emits a graph stream through its standalone adapter and a JSON
// envelope through the in-process command.
func decodeTasks(data []byte) ([]task, error) {
	decoder := json.NewDecoder(bytes.NewReader(data))
	var tasks []task
	foundList := false
	for {
		var row struct {
			Type   string `json:"t"`
			Kind   string
			Attrs  task
			Result *struct{ Items []task }
		}
		err := decoder.Decode(&row)
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, err
		}
		switch {
		case row.Result != nil:
			foundList = true
			tasks = append(tasks, row.Result.Items...)
		case row.Type == "header":
			foundList = true
		case row.Type == "node" && row.Kind == "todo":
			tasks = append(tasks, row.Attrs)
		}
	}
	if !foundList {
		return nil, errors.New("missing todo list result")
	}
	return tasks, nil
}

func board(read func(context.Context) ([]byte, error), next string) http.Handler {
	view := template.Must(template.New("tasks").Parse(page))
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
		defer cancel()
		w.Header().Set("Cache-Control", "no-store")
		data, err := read(ctx)
		var tasks []task
		if err == nil {
			tasks, err = decodeTasks(data)
		}
		if err != nil {
			log.Printf("read tasks: %v. Run %s --json.", err, next)
			http.Error(w, "Could not read tasks. Run "+next+" --json.", http.StatusBadGateway)
			return
		}
		columns := []column{{Title: "To do"}, {Title: "In progress"}, {Title: "Blocked"}}
		for _, item := range tasks {
			switch item.State {
			case "doing":
				columns[1].Tasks = append(columns[1].Tasks, item)
			case "blocked":
				columns[2].Tasks = append(columns[2].Tasks, item)
			default:
				columns[0].Tasks = append(columns[0].Tasks, item)
			}
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		if err := view.Execute(w, struct {
			Columns []column
			Next    string
		}{columns, next}); err != nil {
			log.Printf("render tasks: %v. Run %s.", err, next)
		}
	})
	return mux
}

func main() {
	addr := flag.String("addr", "127.0.0.1:8090", "loopback address")
	bashy := flag.String("bashy", "bashy", "Bashy executable")
	home := flag.String("home", "", "Bashy home")
	user := flag.String("user-home", "", "owner home")
	group := flag.String("group", "", "team audience")
	flag.Parse()
	args, next := []string{"todo", "--user"}, "bashy todo --user list"
	if *group != "" {
		app := "tasks-" + *group
		args, next = []string{"todo", "--app", app}, "bashy todo --app "+app+" list"
	}
	args = append(args, "list", "--json")
	read := func(ctx context.Context) ([]byte, error) {
		cmd := exec.CommandContext(ctx, *bashy, args...)
		if *user != "" {
			cmd.Dir = *user
			cmd.Env = append(os.Environ(), "HOME="+*user, "USERPROFILE="+*user)
		}
		if *home != "" {
			cmd.Env = append(cmd.Environ(), "BASHY_HOME="+*home)
		}
		if filepath.IsAbs(*bashy) {
			cmd.Env = append(cmd.Environ(), "PATH="+filepath.Dir(*bashy)+string(os.PathListSeparator)+os.Getenv("PATH"))
		}
		return cmd.Output()
	}
	server := http.Server{Addr: *addr, Handler: board(read, next), ReadHeaderTimeout: 5 * time.Second}
	log.Fatalf("%v. Check the listen address and reopen Tasks with bashy app.", server.ListenAndServe())
}
