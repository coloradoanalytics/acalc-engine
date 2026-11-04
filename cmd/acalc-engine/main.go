package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	engine "github.com/coan/acalc/engine"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"time"
)

func main() {
	if err := run(); err != nil {
		log.Print(err)
		os.Exit(1)
	}
}
func run() error {
	c, err := engine.LoadConfig(os.Args[1:], os.Stdout)
	if errors.Is(err, flag.ErrHelp) {
		return nil
	}
	if err != nil {
		return err
	}
	store, err := engine.OpenStore(c.DataDir)
	if err != nil {
		return err
	}
	app := engine.NewApp(c, store, engine.OpenHistory(c.DataDir))
	defer app.Close()
	apiListener, err := net.Listen("tcp", net.JoinHostPort(c.APIHost, strconv.Itoa(c.APIPort)))
	if err != nil {
		return err
	}
	defer apiListener.Close()
	adminListener, err := net.Listen("tcp", net.JoinHostPort(c.AdminHost, strconv.Itoa(c.AdminPort)))
	if err != nil {
		return err
	}
	defer adminListener.Close()
	// Reflect ephemeral ports in the dashboard when port 0 was requested.
	app.Config.APIPort = apiListener.Addr().(*net.TCPAddr).Port
	app.Config.AdminPort = adminListener.Addr().(*net.TCPAddr).Port
	log.Printf("acalc-engine %s: API on http://%s, admin pages on http://%s; data in %s", engine.Version, apiListener.Addr(), adminListener.Addr(), c.DataDir)
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	for _, e := range app.FoundEngines() {
		if e.Spec().Enabled {
			go func(e *engine.Engine) {
				if d := e.Warm(ctx); d != nil {
					log.Print(d)
				}
			}(e)
		}
	}
	api := &http.Server{Handler: app.API(), ReadHeaderTimeout: 10 * time.Second, IdleTimeout: 90 * time.Second}
	admin := &http.Server{Handler: app.Admin(), ReadHeaderTimeout: 10 * time.Second, IdleTimeout: 90 * time.Second}
	failures := make(chan error, 2)
	go func() { failures <- api.Serve(apiListener) }()
	go func() { failures <- admin.Serve(adminListener) }()
	select {
	case <-ctx.Done():
	case err = <-failures:
		if errors.Is(err, http.ErrServerClosed) {
			err = nil
		}
	}
	log.Print("acalc-engine: stopping; cancelling running calculations")
	app.Shutdown()
	shutdown, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	done := make(chan struct{}, 2)
	go func() { _ = api.Shutdown(shutdown); done <- struct{}{} }()
	go func() { _ = admin.Shutdown(shutdown); done <- struct{}{} }()
	<-done
	<-done
	// Engines that ignore cancellation must not prevent the service from exiting.
	_ = api.Close()
	_ = admin.Close()
	if err != nil {
		return fmt.Errorf("HTTP server: %w", err)
	}
	return nil
}
