package main

import (
	"context"
	"log"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"time"

	"github.com/kebab0o/sysdash/backend/internal/collect"
	"github.com/kebab0o/sysdash/backend/internal/detector"
	api "github.com/kebab0o/sysdash/backend/internal/http"
	"github.com/kebab0o/sysdash/backend/internal/iforest"
	"github.com/kebab0o/sysdash/backend/internal/procmon"
	"github.com/kebab0o/sysdash/backend/internal/store"
)

func collectPeriod() time.Duration {
	// default: 10s for demo
	p := 10 * time.Second
	if v := strings.TrimSpace(os.Getenv("COLLECT_PERIOD")); v != "" {
		if d, err := time.ParseDuration(v); err == nil && d >= 2*time.Second {
			p = d
		}
	}
	return p
}

func main() {
	mem := store.NewMemory()
	app := &api.App{Store: mem}
	srv := api.NewServer(app.Routes())

	// signal context
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt)
	defer cancel()

	// detector setup
	detCfg := detector.LoadConfigFromEnv()
	det := detector.New(detCfg)
	ai := iforest.New(iforest.LoadConfigFromEnv())
	ps := procmon.NewSampler()
	autoRem := strings.EqualFold(strings.TrimSpace(os.Getenv("AUTO_REMEDIATE")), "true")
	mem.SetAutoRemediate(autoRem)

	// collectors
	go collect.Start(ctx, mem, det, ai, ps, collectPeriod())

	// task scheduler + retention pruning
	stop := make(chan struct{})
	go mem.StartScheduler(stop)
	go func() {
		t := time.NewTicker(24 * time.Hour)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				close(stop)
				return
			case <-t.C:
				mem.PruneForRetention()
			}
		}
	}()

	port := os.Getenv("PORT")
	if port == "" {
		port = "8080"
	}
	addr := ":" + port
	server := &http.Server{Addr: addr, Handler: srv.Router}

	log.Printf("listening on %s", addr)
	go func() {
		<-ctx.Done()
		shCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = server.Shutdown(shCtx)
	}()

	if err := server.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		log.Fatal(err)
	}
}
