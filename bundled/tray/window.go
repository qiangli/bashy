package main

import (
	"bufio"
	"errors"
	"fmt"
	"os"
	"strings"
	"unsafe"

	webview "github.com/webview/webview_go"
)

func runWindow(raw, title string) error {
	if err := checkWebviewRuntime(); err != nil {
		return err
	}
	w := webview.New(false)
	if w == nil || w.Window() == unsafe.Pointer(nil) {
		return errors.New("embedded webview unavailable; install the OS webview runtime (WebView2 on Windows, WebKitGTK 4.1 on Linux)")
	}
	defer w.Destroy()
	w.SetTitle(title)
	w.SetSize(1100, 780, webview.HintNone)
	w.Navigate(raw)
	fmt.Println("READY")
	go func() {
		sc := bufio.NewScanner(os.Stdin)
		for sc.Scan() {
			line := sc.Text()
			w.Dispatch(func() { windowCommand(line, func() { focusWindow(w.Window()) }, w.Navigate) })
		}
		w.Terminate()
	}()
	w.Run()
	return nil
}

// windowCommand runs one line the tray sent. "focus" brings the window to the
// front. "open URL" shows another address in this window: the Steward app's
// new one-time link, after its server started again. Only an absolute http or
// https address without credentials is shown, the rule every tray window follows.
func windowCommand(line string, focus func(), navigate func(string)) {
	switch {
	case line == "focus":
		focus()
	case strings.HasPrefix(line, "open "):
		if target := strings.TrimSpace(strings.TrimPrefix(line, "open ")); validURL(target) == nil {
			navigate(target)
		}
	}
}
