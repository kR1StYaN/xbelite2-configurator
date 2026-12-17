// Command xbelite2-gui is the graphical configurator: a window showing a page
// served by this process on the loopback interface.
package main

import (
	"flag"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"xbelite2-configurator/internal/device"
	"xbelite2-configurator/internal/fixture"
	"xbelite2-configurator/internal/gui"
)

var version = "dev"

func main() {
	demo := flag.Bool("demo", false, "mit Beispieldaten starten, ohne Controller")
	browser := flag.Bool("browser", false, "im Standardbrowser statt in einem eigenen Fenster öffnen (nicht auf Rechnern mit mehreren Benutzern)")
	noOpen := flag.Bool("no-open", false, "nur die Adresse ausgeben")
	showVersion := flag.Bool("version", false, "Version ausgeben")
	flag.Parse()
	if *showVersion {
		fmt.Println("xbelite2-gui", version)
		return
	}
	if err := run(*demo, *browser, *noOpen); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(demo, browser, noOpen bool) error {
	data := os.Getenv("XDG_DATA_HOME")
	if data == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return err
		}
		data = filepath.Join(home, ".local", "share")
	}
	dir := filepath.Join(data, "xbelite2-gui", "backups")
	plat := gui.Platform{Find: gui.FindUSB, Open: func() (device.Controller, error) {
		u, err := device.Open(0, nil)
		if err != nil {
			return nil, err // not u: a nil *USB in the interface would look connected
		}
		return u, nil
	}}
	if demo {
		tmp, err := os.MkdirTemp("", "xbelite2-demo-")
		if err != nil {
			return err
		}
		defer os.RemoveAll(tmp)
		dir = tmp
		fake := device.NewFake(fixture.Pages())
		plat = gui.Platform{Find: func() (string, bool) { return "demo", true },
			Open: func() (device.Controller, error) { return fake, nil }}
	}

	session := gui.NewSession(plat, &gui.Backups{Dir: dir}, demo)
	defer session.Close() // gives the controller back to the kernel driver

	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return err
	}
	srv := gui.NewServer(session, gui.InstallRule, l.Addr().String())
	hs := &http.Server{Handler: srv.Handler(), ReadHeaderTimeout: 5 * time.Second, IdleTimeout: time.Minute}
	defer hs.Close()
	go hs.Serve(l)
	// In the fragment, so the token never shows up in a request line.
	url := "http://" + l.Addr().String() + "/#" + srv.Token

	stop := make(chan os.Signal, 1)
	signal.Notify(stop, os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	if browser || noOpen {
		fmt.Println(url)
		if browser {
			_ = exec.Command("xdg-open", url).Start()
		}
		<-stop
		return nil
	}
	go func() { <-stop; closeWindow() }()
	return showWindow("Xbox Elite 2", url)
}
