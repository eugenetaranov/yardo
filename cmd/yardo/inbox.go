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
// (yardo-inbox@<user>), behind the pages server's /inbox/.
func inboxCmd(ctx context.Context, stderr io.Writer, args []string) error {
	if len(args) == 0 || args[0] != "serve" {
		return errors.New("inbox: serve --dir DIR --listen ADDR")
	}
	fs := flag.NewFlagSet("yardo inbox serve", flag.ContinueOnError)
	fs.SetOutput(stderr)
	dir := fs.String("dir", "", "the folder uploads go to")
	addr := fs.String("listen", "127.0.0.1:10080", "the address to listen at")
	if err := fs.Parse(args[1:]); err != nil {
		return err
	}
	if *dir == "" {
		return errors.New("inbox serve: --dir is needed")
	}
	srv := &http.Server{Addr: *addr, Handler: inbox.Handler(*dir, nil), ReadHeaderTimeout: 10 * time.Second}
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
