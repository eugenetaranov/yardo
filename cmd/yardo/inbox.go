package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"time"

	"github.com/eugenetaranov/yardo/internal/inbox"
)

// inboxCmd is yardo inbox serve: the inbox's upload server, as the user
// (yardo-inbox@<user>), behind the pages server's /inbox/. It takes away
// files older than --keep when it starts and once a day after.
func inboxCmd(ctx context.Context, stderr io.Writer, args []string) error {
	if len(args) == 0 || args[0] != "serve" {
		return errors.New("inbox: serve --dir DIR --listen ADDR [--keep DAYS]")
	}
	fs := flag.NewFlagSet("yardo inbox serve", flag.ContinueOnError)
	fs.SetOutput(stderr)
	dir := fs.String("dir", "", "the folder uploads go to")
	addr := fs.String("listen", "127.0.0.1:10080", "the address to listen at")
	keep := fs.Int("keep", int(inbox.Keep.Hours()/24), "days a file stays (0: for good)")
	if err := fs.Parse(args[1:]); err != nil {
		return err
	}
	if *dir == "" {
		return errors.New("inbox serve: --dir is needed")
	}
	if *keep < 0 {
		return errors.New("inbox serve: --keep is days, 0 or more")
	}
	age := time.Duration(*keep) * 24 * time.Hour
	if age > 0 {
		go pruneDaily(ctx, stderr, *dir, age)
	}
	srv := &http.Server{Addr: *addr, Handler: inbox.Handler(*dir, age, nil), ReadHeaderTimeout: 10 * time.Second}
	go func() {
		<-ctx.Done()
		sctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		_ = srv.Shutdown(sctx)
	}()
	fmt.Fprintf(stderr, "inbox: %s at http://%s/\n", *dir, *addr)
	if err := srv.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

// pruneDaily removes dir's files older than keep now and every day.
func pruneDaily(ctx context.Context, stderr io.Writer, dir string, keep time.Duration) {
	t := time.NewTicker(24 * time.Hour)
	defer t.Stop()
	for {
		gone, err := inbox.Prune(dir, keep, time.Now())
		if len(gone) > 0 {
			fmt.Fprintf(stderr, "inbox: removed %d file(s) older than %d days: %v\n", len(gone), int(keep.Hours()/24), gone)
		}
		if err != nil {
			fmt.Fprintf(stderr, "inbox: prune: %v\n", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}
