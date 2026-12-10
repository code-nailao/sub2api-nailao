package main

import (
	"context"
	"database/sql"
	"flag"
	"log"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/repository"
	"github.com/Wei-Shaw/sub2api/internal/service"
	_ "github.com/lib/pq"
)

func main() {
	fromRaw := flag.String("from", "", "inclusive RFC3339 minute boundary")
	toRaw := flag.String("to", "", "exclusive RFC3339 minute boundary")
	resume := flag.Bool("resume", false, "clear backoff and retry the durable pending range")
	execute := flag.Bool("execute", false, "apply the requested repair or resume")
	flag.Parse()

	if !*execute || (*resume && (*fromRaw != "" || *toRaw != "")) || (!*resume && (*fromRaw == "" || *toRaw == "")) || flag.NArg() != 0 {
		flag.Usage()
		os.Exit(2)
	}
	var start, end time.Time
	if !*resume {
		var err error
		if start, err = time.Parse(time.RFC3339, *fromRaw); err != nil {
			log.Fatal("invalid --from; use RFC3339")
		}
		if end, err = time.Parse(time.RFC3339, *toRaw); err != nil {
			log.Fatal("invalid --to; use RFC3339")
		}
	}

	cfg, err := config.LoadForBootstrap()
	if err != nil {
		log.Fatalf("load config: %v", err)
	}
	// Do not initialize Ent here: this command must not apply migrations or
	// start an application process. It expects an already migrated database.
	db, err := sql.Open("postgres", cfg.Database.DSNWithTimezone(cfg.Timezone)+" connect_timeout=5 lock_timeout=2000")
	if err != nil {
		log.Fatal("could not prepare database connection")
	}
	defer func() { _ = db.Close() }()
	db.SetMaxOpenConns(2) // one advisory-lock connection and one transaction
	db.SetMaxIdleConns(2)

	signalCtx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	ctx, cancel := context.WithTimeout(signalCtx, 15*time.Minute)
	defer cancel()
	if err := service.RepairChannelMonitorV2(ctx, db, repository.NewChannelMonitorV2Repository(db), start, end, *resume); err != nil {
		log.Fatalf("channel monitor repair failed: %v", err)
	}
	if *resume {
		log.Println("channel monitor recent recovery re-enabled")
	} else {
		log.Println("channel monitor manual repair queued for source verification by the native worker")
	}
}
