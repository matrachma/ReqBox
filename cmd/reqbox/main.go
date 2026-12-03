// Command reqbox runs the ReqBox API client server (API + embedded UI).
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/matrachma/reqbox/internal/config"
	"github.com/matrachma/reqbox/internal/db"
	"github.com/matrachma/reqbox/internal/executor"
	"github.com/matrachma/reqbox/internal/server"
	"github.com/matrachma/reqbox/internal/store"
	"github.com/matrachma/reqbox/internal/webui"
)

func main() {
	cfg, showVersion, err := config.Load(os.Args[1:])
	if errors.Is(err, flag.ErrHelp) {
		return
	}
	if err != nil {
		log.Fatal(err)
	}
	if showVersion {
		fmt.Println("reqbox", server.Version)
		return
	}
	log.SetFlags(log.Ltime)

	database, err := db.Open(cfg.DBPath)
	if err != nil {
		log.Fatalf("open database %s: %v", cfg.DBPath, err)
	}
	defer database.Close()
	st := store.New(database, cfg.HistoryLimit)

	reg := executor.NewRegistry()
	reg.Register(executor.NewHTTPExecutor(executor.NewResolver(cfg.DNS)))
	executor.UserAgent = "ReqBox/" + server.Version

	built := webui.Built()
	handler, err := server.New(cfg, st, reg, webui.FS(), built)
	if err != nil {
		log.Fatal(err)
	}

	srv := &http.Server{
		Addr:              cfg.Addr(),
		Handler:           handler,
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       120 * time.Second,
	}
	ln, err := net.Listen("tcp", cfg.Addr())
	if err != nil {
		log.Fatalf("listen on %s: %v", cfg.Addr(), err)
	}

	printBanner(cfg, built)

	go func() {
		if err := srv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Fatal(err)
		}
	}()

	stop := make(chan os.Signal, 1)
	signal.Notify(stop, os.Interrupt, syscall.SIGTERM)
	<-stop
	log.Println("shutting down…")
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = srv.Shutdown(ctx)
}

func printBanner(cfg config.Config, built bool) {
	fmt.Printf("\n  ReqBox %s\n\n", server.Version)
	fmt.Printf("  Local:    http://localhost:%d\n", cfg.Port)
	if cfg.Host == "0.0.0.0" || cfg.Host == "" || cfg.Host == "::" {
		for _, ip := range lanIPs() {
			fmt.Printf("  Network:  http://%s\n", net.JoinHostPort(ip, fmt.Sprint(cfg.Port)))
		}
	} else if cfg.Host != "localhost" && cfg.Host != "127.0.0.1" {
		fmt.Printf("  Bound:    http://%s\n", cfg.Addr())
	}
	fmt.Printf("  Database: %s\n", cfg.DBPath)
	if cfg.PIN != "" {
		fmt.Println("  PIN lock: enabled")
	} else if cfg.Host != "127.0.0.1" && cfg.Host != "localhost" {
		fmt.Println("  PIN lock: disabled — anyone on your network can use this instance (set REQBOX_PIN to protect it)")
	}
	if !built {
		fmt.Println("  UI:       not embedded (run ./build.sh) — API only")
	}
	fmt.Println()
}

func lanIPs() []string {
	var out []string
	ifaces, err := net.Interfaces()
	if err != nil {
		return out
	}
	for _, iface := range ifaces {
		if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, err := iface.Addrs()
		if err != nil {
			continue
		}
		for _, a := range addrs {
			if ipn, ok := a.(*net.IPNet); ok && ipn.IP.To4() != nil && !ipn.IP.IsLinkLocalUnicast() {
				out = append(out, ipn.IP.String())
			}
		}
	}
	return out
}
