package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"syscall"
	"time"

	"envdesk/internal/webhook"
	"envdesk/internal/workbench"
)

const defaultPort = 4950

func serveLocal(ctx context.Context, dir string, port int, ui bool, out, errOut io.Writer) error {
	directory := ""
	if ui {
		var err error
		directory, err = filepath.Abs(dir)
		if err != nil {
			return err
		}
	}

	listener, err := listenLoopback(port, ui)
	if err != nil {
		return err
	}
	defer listener.Close()
	host := listener.Addr().String()
	origin := "http://" + host
	recorder := webhook.New(out)
	mux := http.NewServeMux()
	mux.Handle("/hook", recorder)
	mux.Handle("/hook/", recorder)
	if ui {
		workbench.Register(mux, directory, recorder)
	}

	server := &http.Server{
		Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Host != host {
				http.Error(w, "use the loopback address printed by EnvDesk", http.StatusForbidden)
				return
			}
			if requestOrigin := r.Header.Get("Origin"); requestOrigin != "" && requestOrigin != origin {
				http.Error(w, "cross-origin requests are disabled", http.StatusForbidden)
				return
			}
			w.Header().Set("X-Content-Type-Options", "nosniff")
			w.Header().Set("Cache-Control", "no-store")
			mux.ServeHTTP(w, r)
		}),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       60 * time.Second,
		MaxHeaderBytes:    64 << 10,
	}

	fmt.Fprintln(out, "EnvDesk / local environment workbench")
	if ui {
		fmt.Fprintln(out, "  Workbench", origin)
		fmt.Fprintln(out, "  Directory", directory)
	}
	fmt.Fprintln(out, "  Webhooks ", origin+"/hook")
	fmt.Fprintln(out, "  Press Ctrl+C to stop.")
	serveErr := make(chan error, 1)
	go func() { serveErr <- server.Serve(listener) }()
	if ui {
		if err := openBrowser(origin); err != nil {
			fmt.Fprintf(errOut, "Open %s in your browser (%v)\n", origin, err)
		}
	}
	select {
	case err := <-serveErr:
		if !errors.Is(err, http.ErrServerClosed) {
			return err
		}
		return nil
	case <-ctx.Done():
		shutdown, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		return server.Shutdown(shutdown)
	}
}

func listenLoopback(port int, tryNext bool) (net.Listener, error) {
	for {
		listener, err := net.Listen("tcp4", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)))
		if err == nil {
			return listener, nil
		}
		if !tryNext || port == 65535 || !portUnavailable(err) {
			return nil, err
		}
		port++
	}
}

func portUnavailable(err error) bool {
	if errors.Is(err, syscall.EADDRINUSE) {
		return true
	}
	// Winsock reports these for an occupied address or an excluded port range.
	return runtime.GOOS == "windows" &&
		(errors.Is(err, syscall.Errno(10048)) || errors.Is(err, syscall.Errno(10013)))
}

func openBrowser(address string) error {
	var command *exec.Cmd
	switch runtime.GOOS {
	case "windows":
		command = exec.Command("rundll32.exe", "url.dll,FileProtocolHandler", address)
	case "darwin":
		command = exec.Command("open", address)
	default:
		command = exec.Command("xdg-open", address)
	}
	if err := command.Start(); err != nil {
		return err
	}
	go func() { _ = command.Wait() }()
	return nil
}
