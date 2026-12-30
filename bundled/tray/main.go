// bashy-tray is an optional desktop example. It is a separate Go module.
package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"io"
	"log"
	"net"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"fyne.io/systray"
	"gopkg.in/yaml.v3"
)

const (
	appAddr = "127.0.0.1:22749"
	appURL  = "http://" + appAddr + "/"

	stewardQuery = "app=steward"
)

type extraItem struct {
	Label string `yaml:"label"`
	URL   string `yaml:"url"`
}
type trayConfig struct {
	Items []extraItem `yaml:"items"`
}

type status struct {
	Running, Paired bool
	Detail          string
}

func (s status) level() string {
	if !s.Running {
		return "off"
	}
	if s.Paired {
		return "on"
	}
	return "partial"
}
func (s status) title() string {
	switch s.level() {
	case "on":
		return "Outpost: connected (" + s.Detail + ")"
	case "partial":
		return "Outpost: running (" + s.Detail + ")"
	default:
		return "Outpost: off"
	}
}

type runner func(context.Context, string, ...string) ([]byte, error)

func command(ctx context.Context, name string, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, name, args...)
	configureChildProcess(cmd)
	return cmd.CombinedOutput()
}

// adminAlive reports whether the outpost daemon is up by dialing its loopback
// admin listener — the same probe `outpost status --local-presence` makes,
// without its CLI startup, which takes over 10 s on some Windows hosts.
func adminAlive(addr string) bool {
	c, err := net.DialTimeout("tcp", addr, 750*time.Millisecond)
	if err != nil {
		return false
	}
	c.Close()
	return true
}

// pollStatus reads the pairing state of a running daemon. It is slow (one
// outpost CLI run), so callers cache it; running/off comes from adminAlive.
func pollStatus(ctx context.Context, alive bool, run runner) status {
	if !alive {
		return status{}
	}
	c, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	s := status{Running: true, Detail: "unpaired"}
	data, err := run(c, "outpost", "status", "--json")
	if err != nil {
		s.Detail = "status unavailable"
		return s
	}
	var v struct {
		State  string `json:"state"`
		Status struct {
			Configured bool `json:"configured"`
		} `json:"status"`
	}
	if json.Unmarshal(data, &v) != nil {
		s.Detail = "status unavailable"
		return s
	}
	s.Paired = v.Status.Configured && strings.Contains(strings.ToLower(v.State), "paired as ")
	if s.Paired {
		s.Detail = v.State
	} else if v.State != "" {
		s.Detail = v.State
	}
	return s
}
func configPath() (string, error) {
	dir := strings.TrimSpace(os.Getenv("XDG_CONFIG_HOME"))
	if dir == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		dir = filepath.Join(home, ".config")
	}
	return filepath.Join(dir, "bashy", "tray.yaml"), nil
}
func loadConfig(path string) ([]extraItem, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var cfg trayConfig
	decoder := yaml.NewDecoder(bytes.NewReader(data))
	decoder.KnownFields(true)
	if err := decoder.Decode(&cfg); err != nil {
		return nil, fmt.Errorf("tray.yaml: %w", err)
	}
	items := cfg.Items[:0]
	for _, it := range cfg.Items {
		if strings.TrimSpace(it.Label) == "" {
			return nil, errors.New("tray.yaml: item label is empty")
		}
		if err := validURL(it.URL); err != nil {
			return nil, fmt.Errorf("tray.yaml item %q: %w", it.Label, err)
		}
		// Older configurations named Today's local URL before the tray
		// offered it. Keep custom labels and distinguish the two Today pages.
		if strings.TrimSuffix(it.URL, "/") == strings.TrimSuffix(todayURL, "/") {
			continue
		}
		if label := strings.TrimSpace(it.Label); strings.EqualFold(label, "Today") || strings.EqualFold(label, "Brief") {
			u, _ := url.Parse(it.URL) // checked by validURL
			switch path := strings.TrimSuffix(u.Path, "/"); {
			case path == "":
				it.Label = "Brief · cloud"
			case strings.HasSuffix(path, "/today"):
				it.Label = todayMenuTitle
			}
		}
		items = append(items, it)
	}
	return items, nil
}
func validURL(raw string) error {
	u, e := url.Parse(raw)
	if e != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.User != nil {
		return errors.New("URL must be absolute http(s) without credentials")
	}
	return nil
}
func adminURL() (string, error) {
	a := strings.TrimSpace(os.Getenv("OUTPOST_ADMIN_ADDR"))
	if a == "" {
		a = "127.0.0.1:17777"
	}
	if strings.Contains(a, "://") {
		return "", errors.New("OUTPOST_ADMIN_ADDR must be host:port")
	}
	u := "http://" + a
	return u, validURL(u)
}

// The Today item opens the person's daily page. The apps console serves it, so
// it is offered exactly when Apps is.
const (
	todayMenuTitle   = "Brief · this computer"
	todayMenuTooltip = "What needs you and what is new"
	todayURL         = appURL + "today/"
)

// The Steward item opens the Steward app: only the private chat with the
// steward, with controls to switch its agent and start or stop it (sprint 780).
// Closing the window, or quitting the tray, leaves the steward as it is.
const (
	stewardMenuTitle   = "Steward"
	stewardMenuTooltip = "Chat with the steward, switch its agent, start or stop it"
)

func stewardURL() (*url.URL, error) {
	addr := strings.TrimSpace(os.Getenv("BASHY_MEET_ADDR"))
	if addr == "" {
		addr = "127.0.0.1:8637"
	}
	host, port, err := net.SplitHostPort(addr)
	if err != nil || host == "" || port == "" || strings.ContainsAny(addr, "/?#@") {
		return nil, errors.New("BASHY_MEET_ADDR must be host:port")
	}
	u, err := url.Parse("http://" + addr + "/?" + stewardQuery)
	if err != nil {
		return nil, fmt.Errorf("BASHY_MEET_ADDR: %w", err)
	}
	return u, nil
}

type windowProcess struct {
	cmd *exec.Cmd
	in  io.WriteCloser
}
type tray struct {
	mu          sync.Mutex
	windows     map[string]*windowProcess
	closed      bool
	admin, apps *systray.MenuItem
	hub         *systray.MenuItem // browser hub logical on/off (hubgate.go)
	// stewardSum is the digest of the meet server's secret when the Steward
	// window was last opened. The secret is new at each start of the server, so
	// a different one means the window's cookie is dead (stewardopen.go).
	stewardSum [32]byte
}

// open shows target in a window titled title. key tells one window from
// another: a later call with the same key focuses the window instead of
// opening a second. target may differ from key, as for the Steward app, whose
// address is the key and whose one-time link is the target.
func (t *tray) open(key, target, title string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.closed {
		return
	}
	if w := t.windows[key]; w != nil {
		if _, err := io.WriteString(w.in, "focus\n"); err == nil {
			return
		}
		delete(t.windows, key)
	}
	exe, err := os.Executable()
	if err != nil {
		log.Printf("window: %v", err)
		return
	}
	cmd := exec.Command(exe, "window", target, title)
	in, err := cmd.StdinPipe()
	if err != nil {
		log.Printf("window: %v", err)
		return
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		in.Close()
		log.Printf("window: %v", err)
		return
	}
	cmd.Stderr = os.Stderr
	if err := cmd.Start(); err != nil {
		in.Close()
		log.Printf("window: %v", err)
		return
	}
	p := &windowProcess{cmd, in}
	t.windows[key] = p
	go func() {
		scanner := bufio.NewScanner(out)
		for scanner.Scan() {
			if line := scanner.Text(); line != "READY" {
				log.Printf("window: %s", line)
			}
		}
		err := cmd.Wait()
		t.mu.Lock()
		if t.windows[key] == p {
			delete(t.windows, key)
		}
		t.mu.Unlock()
		in.Close()
		if err != nil {
			log.Printf("window %q: %v", title, err)
		}
	}()
}

// reopen sends a window that is already open to target. It reports false when
// there is no such window, or when it no longer listens.
func (t *tray) reopen(key, target string) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	w := t.windows[key]
	if w == nil {
		return false
	}
	if _, err := io.WriteString(w.in, "open "+target+"\n"); err != nil {
		delete(t.windows, key)
		return false
	}
	return true
}

// openSteward opens the Steward app through a one-time link (stewardopen.go).
// page is the app's own address: the window's key, and where to go when no
// link can be had, since that page then says how to open the window.
func (t *tray) openSteward(page, title string) {
	sum, link, err := stewardOpenLink(page)
	if err != nil {
		log.Printf("steward window: %v", err)
		t.open(page, page, title)
		return
	}
	// Another start of the server since the window was opened: its cookie is
	// dead, so the window goes to the new link.
	if sum != t.stewardSum && t.reopen(page, link) {
		t.stewardSum = sum
		return
	}
	t.stewardSum = sum
	t.open(page, link, title)
}
func (t *tray) quit() {
	t.mu.Lock()
	t.closed = true
	for _, w := range t.windows {
		w.in.Close()
		_ = w.cmd.Process.Kill()
	}
	t.mu.Unlock()
	systray.Quit()
}

func icon(level string) []byte { return iconWithHub(level, true) }

// iconWithHub draws the outpost dot; when the browser hub is not on (paused,
// or not answering) a grey badge sits in the lower-right corner, so "bashy
// cannot reach your browser" shows without opening the menu.
func iconWithHub(level string, hubOK bool) []byte {
	col := color.RGBA{235, 28, 36, 255} // off: bright red, readable on light and dark menu bars
	if level == "on" {
		col = color.RGBA{39, 172, 94, 255}
	}
	if level == "partial" {
		col = color.RGBA{232, 166, 36, 255}
	}
	im := image.NewRGBA(image.Rect(0, 0, 32, 32))
	for y := 0; y < 32; y++ {
		for x := 0; x < 32; x++ {
			dx, dy := x-16, y-16
			if dx*dx+dy*dy <= 196 {
				im.Set(x, y, col)
			}
		}
	}
	if !hubOK {
		// Badge: a grey disc with a light rim at the lower right.
		for y := 0; y < 32; y++ {
			for x := 0; x < 32; x++ {
				dx, dy := x-25, y-25
				d := dx*dx + dy*dy
				switch {
				case d <= 25:
					im.Set(x, y, color.RGBA{110, 110, 120, 255})
				case d <= 42:
					im.Set(x, y, color.RGBA{245, 245, 248, 255})
				}
			}
		}
	}
	var b bytes.Buffer
	_ = png.Encode(&b, im)
	if runtime.GOOS != "windows" {
		return b.Bytes()
	}
	// ICO with an embedded PNG is accepted by modern Windows tray hosts.
	var ico bytes.Buffer
	_ = binary.Write(&ico, binary.LittleEndian, uint16(0))
	_ = binary.Write(&ico, binary.LittleEndian, uint16(1))
	_ = binary.Write(&ico, binary.LittleEndian, uint16(1))
	ico.Write([]byte{32, 32, 0, 0})
	_ = binary.Write(&ico, binary.LittleEndian, uint16(1))
	_ = binary.Write(&ico, binary.LittleEndian, uint16(32))
	_ = binary.Write(&ico, binary.LittleEndian, uint32(b.Len()))
	_ = binary.Write(&ico, binary.LittleEndian, uint32(22))
	ico.Write(b.Bytes())
	return ico.Bytes()
}
func (t *tray) run(items []extraItem, admin string, steward *url.URL) {
	systray.Run(func() {
		t.windows = make(map[string]*windowProcess)
		statusItem := systray.AddMenuItem("Outpost: checking…", "")
		statusItem.Disable()
		today := systray.AddMenuItem(todayMenuTitle, todayMenuTooltip)
		t.admin = systray.AddMenuItem("Admin", "Open outpost admin")
		t.admin.Disable()
		t.apps = systray.AddMenuItem("Apps", "Open bashy apps")
		const stewardTitle = stewardMenuTitle
		chat := systray.AddMenuItem(stewardTitle, stewardMenuTooltip)
		t.hub = systray.AddMenuItemCheckbox("Browser hubs (not running)", "Turn every bashy browser hub (Chrome, Edge) on or off; they keep running, off refuses the extensions and agents", false)
		t.hub.Disable()
		for _, it := range items {
			item := systray.AddMenuItem(it.Label, it.URL)
			go func(it extraItem) {
				for range item.ClickedCh {
					t.open(it.URL, it.URL, it.Label)
				}
			}(it)
		}
		systray.AddSeparator()
		quit := systray.AddMenuItem("Quit", "")
		// The tray only watches outpost; its lifecycle belongs to the
		// supervisor (and the admin UI). Touch the native menu only when
		// something changed: on Windows, rewriting menu items from a poller
		// while the user has the menu open hangs the tray's message loop.
		var (
			uiMu       sync.Mutex
			shownText  string
			shownRun   = -1 // -1 unknown, 0 off, 1 running
			lastStatus status
			lastHub    = hubState(-1)
			shownIcon  string
		)
		// render draws the icon and tooltip from outpost's status AND the
		// browser hub's state (called with uiMu held).
		render := func() {
			hubOK := lastHub == hubOn || lastHub == hubNoGate
			tip := lastStatus.title()
			if !hubOK && lastHub != hubState(-1) {
				tip += " · " + lastHub.titleFor("Browser hubs")
			}
			key := lastStatus.level() + "|" + tip
			if key == shownIcon {
				return
			}
			shownIcon = key
			systray.SetIcon(iconWithHub(lastStatus.level(), hubOK || lastHub == hubState(-1)))
			systray.SetTooltip(tip)
			if lastStatus.title() != shownText {
				shownText = lastStatus.title()
				statusItem.SetTitle(shownText)
			}
		}
		adminAddr := admin
		if u, err := url.Parse(admin); err == nil {
			adminAddr = u.Host
		}
		var (
			detailMu sync.Mutex
			detail   status // last pairing read for a running daemon
			detailAt time.Time
		)
		var apply func(s status)
		// refresh: running/off from the admin port (instant); the pairing
		// detail from the slow CLI, at most once a minute unless forced.
		refresh := func(force bool) status {
			if !adminAlive(adminAddr) {
				s := status{}
				apply(s)
				return s
			}
			detailMu.Lock()
			s, at := detail, detailAt
			detailMu.Unlock()
			if force || !s.Running || time.Since(at) > time.Minute {
				if !s.Running {
					apply(status{Running: true, Detail: "checking pairing…"})
				}
				s = pollStatus(context.Background(), true, command)
				detailMu.Lock()
				detail, detailAt = s, time.Now()
				detailMu.Unlock()
			}
			apply(s)
			return s
		}
		apply = func(s status) {
			run := 0
			if s.Running {
				run = 1
			}
			uiMu.Lock()
			lastStatus = s
			render()
			if run != shownRun {
				shownRun = run
				if s.Running {
					t.admin.Enable()
				} else {
					t.admin.Disable()
				}
			}
			uiMu.Unlock()
		}
		// Apps and meet are supervisor-run services. Offer each while its
		// listener answers, and update the menu only on a state change.
		watchService := func(item *systray.MenuItem, title, addr string) func() bool {
			offlineTitle := title + " (service not running)"
			item.SetTitle(offlineTitle)
			item.Disable()
			shownUp := false
			return func() bool {
				up := adminAlive(addr)
				uiMu.Lock()
				defer uiMu.Unlock()
				if up != shownUp {
					shownUp = up
					if up {
						item.SetTitle(title)
						item.Enable()
					} else {
						item.SetTitle(offlineTitle)
						item.Disable()
					}
				}
				return up
			}
		}
		refreshToday := watchService(today, todayMenuTitle, appAddr)
		refreshApps := watchService(t.apps, "Apps", appAddr)
		refreshChat := watchService(chat, stewardTitle, steward.Host)
		// The browser hub item flips the hub's logical gate; it never starts
		// or stops the browser-hub service (outpost's supervisor owns it).
		shownHub := hubState(-1)
		refreshHub := func() hubState {
			s := readAllHubs()
			uiMu.Lock()
			defer uiMu.Unlock()
			if s != shownHub {
				shownHub = s
				lastHub = s
				render()
				t.hub.SetTitle(s.titleFor("Browser hubs"))
				if s == hubOn {
					t.hub.Check()
				} else {
					t.hub.Uncheck()
				}
				if s == hubOn || s == hubOff {
					t.hub.Enable()
				} else {
					t.hub.Disable()
				}
			}
			return s
		}
		go func() {
			for range t.hub.ClickedCh {
				switch refreshHub() {
				case hubOn:
					if err := setAllHubs(true); err != nil {
						log.Printf("browser hub off: %v", err)
					}
				case hubOff:
					if err := setAllHubs(false); err != nil {
						log.Printf("browser hub on: %v", err)
					}
				}
				refreshHub()
			}
		}()
		go func() {
			refresh(true)
			refreshToday()
			refreshApps()
			refreshChat()
			refreshHub()
			ticker := time.NewTicker(10 * time.Second)
			defer ticker.Stop()
			for range ticker.C {
				t.mu.Lock()
				closed := t.closed
				t.mu.Unlock()
				if closed {
					return
				}
				refresh(false)
				refreshToday()
				refreshApps()
				refreshChat()
				refreshHub()
			}
		}()
		go func() {
			for range t.admin.ClickedCh {
				t.open(admin, admin, "Outpost Admin")
			}
		}()
		go func() {
			for range today.ClickedCh {
				if refreshToday() {
					t.open(todayURL, todayURL, todayMenuTitle)
				}
			}
		}()
		go func() {
			for range t.apps.ClickedCh {
				if refreshApps() {
					t.open(appURL, appURL, "Bashy Apps")
				}
			}
		}()
		go func() {
			for range chat.ClickedCh {
				if refreshChat() {
					t.openSteward(steward.String(), stewardTitle)
				}
			}
		}()
		go func() {
			for range quit.ClickedCh {
				t.quit()
				return
			}
		}()
	}, func() {})
}
func main() {
	if err := mainErr(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "bashy-tray:", err)
		os.Exit(1)
	}
}
func mainErr(args []string) error {
	if len(args) > 0 && args[0] == "window" {
		if len(args) != 3 {
			return errors.New("usage: bashy-tray window URL TITLE")
		}
		if err := validURL(args[1]); err != nil {
			return err
		}
		return runWindow(args[1], args[2])
	}
	if len(args) == 1 && (args[0] == "install" || args[0] == "uninstall") {
		return autostartCommand(args[0], func(s string) { fmt.Println(s) })
	}
	if len(args) > 0 {
		return errors.New("usage: bashy-tray [install|uninstall|window URL TITLE]")
	}
	if err := checkTrayHost(); err != nil {
		return err
	}
	path, err := configPath()
	if err != nil {
		return err
	}
	items, err := loadConfig(path)
	if err != nil {
		return err
	}
	admin, err := adminURL()
	if err != nil {
		return err
	}
	steward, err := stewardURL()
	if err != nil {
		return err
	}
	(&tray{}).run(items, admin, steward)
	return nil
}
