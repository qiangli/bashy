// Command drop moves files between machines on one LAN: `serve` opens a
// folder to anyone holding its token URL (a browser page and a JSON API),
// and send/get/list are the same API from a second machine's terminal.
package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"mime/multipart"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"text/tabwriter"
	"time"

	kit "github.com/qiangli/bashy/examples/desk/kit"
	qrcode "github.com/skip2/go-qrcode"
)

const usage = `usage:
  drop serve [--dir DIR] [--addr HOST:PORT | --port N] [--max-mb N] [--code C] [--json]
  drop send URL FILE...            upload files to a running drop
  drop get URL NAME [-o PATH]      download one file
  drop list URL [--json]           list the files in a drop
URL is what "drop serve" prints: http://HOST:PORT/t/CODE/ (CODE is 6 characters, any case)`

func main() { os.Exit(run(os.Args[1:], os.Stdout, os.Stderr)) }

func run(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprintln(stderr, usage)
		return 2
	}
	var err error
	switch args[0] {
	case "serve":
		err = serve(args[1:], stdout, stderr)
	case "send":
		err = send(args[1:], stdout)
	case "get":
		err = get(args[1:], stdout)
	case "list":
		err = listCmd(args[1:], stdout)
	case "-h", "--help", "help":
		fmt.Fprintln(stdout, usage)
		return 0
	default:
		fmt.Fprintf(stderr, "drop: unknown verb %q\n%s\n", args[0], usage)
		return 2
	}
	if err != nil {
		fmt.Fprintln(stderr, "drop:", err)
		var ue usageError
		if errors.As(err, &ue) {
			return 2
		}
		return 1
	}
	return 0
}

type usageError struct{ msg string }

func (e usageError) Error() string { return e.msg + "\n" + usage }

// parse accepts flags before, between and after positionals.
func parse(fs *flag.FlagSet, args []string) ([]string, error) {
	fs.SetOutput(io.Discard)
	var pos []string
	for {
		if err := fs.Parse(args); err != nil {
			return nil, usageError{err.Error()}
		}
		args = fs.Args()
		if len(args) == 0 {
			return pos, nil
		}
		pos = append(pos, args[0])
		args = args[1:]
	}
}

func serve(args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("serve", flag.ContinueOnError)
	home, _ := os.UserHomeDir()
	dir := fs.String("dir", envOr("DROP_DIR", filepath.Join(home, "Drop")), "folder to share")
	addr := fs.String("addr", envOr("DROP_ADDR", "0.0.0.0:8099"), "listen address")
	port := fs.Int("port", 0, "listen port (overrides the port of --addr)")
	maxMB := fs.Int64("max-mb", 2048, "largest upload request in MB")
	token := fs.String("code", "", "access code in the URL (default: 6 random characters)")
	asJSON := fs.Bool("json", false, "print the start record as JSON")
	pos, err := parse(fs, args)
	if err != nil {
		return err
	}
	if len(pos) > 0 {
		return usageError{"serve takes no positional arguments; use --dir DIR"}
	}
	if *port > 0 {
		host, _, err := net.SplitHostPort(*addr)
		if err != nil {
			return usageError{"bad --addr " + *addr}
		}
		*addr = net.JoinHostPort(host, strconv.Itoa(*port))
	}
	if *token == "" {
		*token = newCode()
	} else if len(*token) < minCodeLn || strings.Trim(strings.ToLower(*token), "abcdefghijklmnopqrstuvwxyz0123456789-_") != "" {
		return usageError{fmt.Sprintf("--code must be at least %d letters, digits, - or _; leave it out for a random one", minCodeLn)}
	}
	if *maxMB <= 0 {
		return usageError{"--max-mb must be positive"}
	}
	if err := os.MkdirAll(*dir, 0o700); err != nil {
		return fmt.Errorf("cannot create %s: %w; pick a writable folder with --dir DIR", *dir, err)
	}
	// Drop exists to be reached from another machine: the LAN override is
	// always given, and kit logs it so the person starting it sees that.
	if err := kit.CheckBind(*addr, true, stderr); err != nil {
		return usageError{"bad --addr: " + err.Error()}
	}
	ln, err := net.Listen("tcp", *addr)
	if err != nil {
		return fmt.Errorf("cannot listen on %s: %w; choose another port with `drop serve --port N`", *addr, err)
	}
	urls := tokenURLs(ln.Addr().(*net.TCPAddr), *token)
	if *asJSON {
		fmt.Fprintln(stdout, kit.CanonicalJSON(kit.Envelope("drop", map[string]any{
			"urls": urls, "code": *token, "dir": *dir, "max_bytes": *maxMB << 20})))
	} else {
		fmt.Fprintf(stdout, "Drop is sharing %s (uploads up to %d MB). Code: %s\nAnyone with this link can upload and download; Ctrl-C stops it.\n", *dir, *maxMB, *token)
		for _, u := range urls {
			fmt.Fprintln(stdout, "  "+u)
		}
		if len(urls) > 0 {
			if qr, err := qrcode.New(urls[0], qrcode.Medium); err == nil {
				fmt.Fprint(stdout, qr.ToSmallString(false))
			}
			fmt.Fprintf(stdout, "From another machine: drop send %s FILE...\n", urls[0])
		}
	}
	s := &server{dir: *dir, token: *token, max: *maxMB << 20}
	srv := &http.Server{Handler: s.handler(), ReadHeaderTimeout: 10 * time.Second}
	return srv.Serve(ln)
}

func envOr(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}

// tokenURLs names the server once per LAN address: a wildcard bind lists
// every up, non-loopback IPv4 address of this host; loopback comes last.
func tokenURLs(a *net.TCPAddr, token string) []string {
	port := strconv.Itoa(a.Port)
	mk := func(ip string) string { return "http://" + net.JoinHostPort(ip, port) + "/t/" + token + "/" }
	if !a.IP.IsUnspecified() {
		return []string{mk(a.IP.String())}
	}
	var out []string
	ifaces, _ := net.Interfaces()
	for _, ifc := range ifaces {
		if ifc.Flags&net.FlagUp == 0 || ifc.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, _ := ifc.Addrs()
		for _, ad := range addrs {
			if n, ok := ad.(*net.IPNet); ok && n.IP.To4() != nil && !n.IP.IsLinkLocalUnicast() {
				out = append(out, mk(n.IP.String()))
			}
		}
	}
	return append(out, mk("127.0.0.1"))
}

// base checks a token URL and returns it with a trailing slash.
func base(raw string) (string, error) {
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || !strings.HasPrefix(u.Path, "/t/") {
		return "", usageError{fmt.Sprintf("%q is not a drop URL; copy the http://HOST:PORT/t/CODE/ line that `drop serve` printed", raw)}
	}
	u.RawQuery, u.Fragment = "", ""
	return strings.TrimSuffix(u.String(), "/") + "/", nil
}

var client = &http.Client{Timeout: 0}

// apiError turns a non-2xx answer into the server's own message.
func apiError(resp *http.Response) error {
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	if resp.StatusCode == http.StatusNotFound && !strings.Contains(string(b), "{") {
		return errors.New("the drop answered 404: the code is wrong or the server restarted with a new one; ask for the current URL")
	}
	var e struct {
		Error string `json:"error"`
	}
	if json.Unmarshal(b, &e) == nil && e.Error != "" {
		return fmt.Errorf("%s (%s)", e.Error, resp.Status)
	}
	return fmt.Errorf("drop answered %s", resp.Status)
}

func send(args []string, stdout io.Writer) error {
	fs := flag.NewFlagSet("send", flag.ContinueOnError)
	asJSON := fs.Bool("json", false, "print the result as JSON")
	pos, err := parse(fs, args)
	if err != nil {
		return err
	}
	if len(pos) < 2 {
		return usageError{"send needs URL and at least one FILE"}
	}
	b, err := base(pos[0])
	if err != nil {
		return err
	}
	for _, p := range pos[1:] {
		if st, err := os.Stat(p); err != nil || !st.Mode().IsRegular() {
			return fmt.Errorf("%s is not a readable file; send files one by one, or archive a folder first (tar czf x.tgz DIR)", p)
		}
	}
	pr, pw := io.Pipe()
	mw := multipart.NewWriter(pw)
	go func() {
		for _, p := range pos[1:] {
			f, err := os.Open(p)
			if err != nil {
				pw.CloseWithError(err)
				return
			}
			part, err := mw.CreateFormFile("file", filepath.Base(p))
			if err == nil {
				_, err = io.Copy(part, f)
			}
			f.Close()
			if err != nil {
				pw.CloseWithError(err)
				return
			}
		}
		pw.CloseWithError(mw.Close())
	}()
	resp, err := client.Post(b+"api/upload", mw.FormDataContentType(), pr)
	if err != nil {
		return fmt.Errorf("cannot reach %s: %w; check the receiver is running and on this LAN", b, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return apiError(resp)
	}
	var out struct {
		Saved []string `json:"saved"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return err
	}
	if *asJSON {
		fmt.Fprintln(stdout, kit.CanonicalJSON(kit.Envelope("drop", map[string]any{"saved": out.Saved})))
		return nil
	}
	for _, n := range out.Saved {
		fmt.Fprintln(stdout, "sent", n)
	}
	return nil
}

func get(args []string, stdout io.Writer) error {
	fs := flag.NewFlagSet("get", flag.ContinueOnError)
	outPath := fs.String("o", "", "write to PATH (default: ./NAME)")
	force := fs.Bool("force", false, "replace an existing local file")
	pos, err := parse(fs, args)
	if err != nil {
		return err
	}
	if len(pos) != 2 {
		return usageError{"get needs URL and NAME"}
	}
	b, err := base(pos[0])
	if err != nil {
		return err
	}
	name := pos[1]
	dest := *outPath
	if dest == "" {
		if checkName(name) != nil {
			return usageError{fmt.Sprintf("%q is not a plain file name; give one from `drop list URL`", name)}
		}
		dest = name
	}
	flags := os.O_WRONLY | os.O_CREATE | os.O_EXCL
	if *force {
		flags = os.O_WRONLY | os.O_CREATE | os.O_TRUNC
	}
	resp, err := client.Get(b + "f/" + url.PathEscape(name))
	if err != nil {
		return fmt.Errorf("cannot reach %s: %w; check the sender is running and on this LAN", b, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return apiError(resp)
	}
	f, err := os.OpenFile(dest, flags, 0o644)
	if errors.Is(err, os.ErrExist) {
		return fmt.Errorf("%s already exists; use -o PATH or --force", dest)
	}
	if err != nil {
		return err
	}
	n, err := io.Copy(f, resp.Body)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		os.Remove(dest)
		return fmt.Errorf("download of %s stopped: %w; run the same get again", name, err)
	}
	fmt.Fprintf(stdout, "got %s (%d bytes)\n", dest, n)
	return nil
}

func listCmd(args []string, stdout io.Writer) error {
	fs := flag.NewFlagSet("list", flag.ContinueOnError)
	asJSON := fs.Bool("json", false, "print the list as JSON")
	pos, err := parse(fs, args)
	if err != nil {
		return err
	}
	if len(pos) != 1 {
		return usageError{"list needs URL"}
	}
	b, err := base(pos[0])
	if err != nil {
		return err
	}
	resp, err := client.Get(b + "api/files")
	if err != nil {
		return fmt.Errorf("cannot reach %s: %w; check the receiver is running and on this LAN", b, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return apiError(resp)
	}
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return err
	}
	if *asJSON {
		_, err = stdout.Write(body)
		return err
	}
	var out struct {
		Items []fileInfo `json:"items"`
	}
	if err := json.Unmarshal(body, &out); err != nil {
		return err
	}
	tw := tabwriter.NewWriter(stdout, 0, 4, 2, ' ', 0)
	for _, f := range out.Items {
		fmt.Fprintf(tw, "%s\t%d\t%s\n", f.Name, f.Size, f.Modified.Local().Format("2006-01-02 15:04"))
	}
	return tw.Flush()
}
