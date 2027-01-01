// Ein kleines Auftragsbuch mit KI-Assistent in der Seitenleiste, als Vorlage für eigene Apps. Siehe README.md.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/mind-vm/thinkit/python"
)

func main() {
	python.WorkerMain() // muss zuerst kommen, sonst geht GPY_PROZESSE nicht
	if err := starte(); err != nil {
		slog.Error(err.Error())
		os.Exit(1)
	}
}

func starte() error {
	addr := flag.String("addr", "127.0.0.1:0", "Adresse, mit Port 0 sucht das System einen freien")
	web := flag.String("web", "web/dist", "Ordner der gebauten Oberfläche")
	flag.Parse()
	ctx, ende := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer ende()
	if os.Getenv("DATABASE_URL") == "" {
		return errors.New("DATABASE_URL fehlt")
	}
	pool, err := pgxpool.New(ctx, os.Getenv("DATABASE_URL"))
	if err != nil {
		return err
	}
	defer pool.Close()
	m, err := modell()
	if err != nil {
		return err
	}
	h, err := neu(ctx, pool, m, slog.Default(), *web)
	if err != nil {
		return err
	}
	l, err := net.Listen("tcp", *addr)
	if err != nil {
		return err
	}
	// Die Anmeldung ist nur gespielt, siehe anmeldung.go. Im Netz könnte jeder jede Person sein.
	if !l.Addr().(*net.TCPAddr).IP.IsLoopback() {
		return errors.New("das Beispiel läuft nur auf diesem Rechner, etwa mit -addr 127.0.0.1:0")
	}
	srv := &http.Server{Handler: h, ReadHeaderTimeout: 10 * time.Second}
	go func() {
		<-ctx.Done()
		c, ende := context.WithTimeout(context.Background(), 5*time.Second)
		defer ende()
		_ = srv.Shutdown(c)
	}()
	fmt.Printf("http://%s\n", l.Addr())
	if err := srv.Serve(l); !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}
