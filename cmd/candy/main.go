// Candy transmits configurable CAN traffic so that a Linux box
// can stand in for equipment that is not physically present.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/selvedge/candy/internal/api"
	"github.com/selvedge/candy/internal/can"
	"github.com/selvedge/candy/internal/engine"
	"github.com/selvedge/candy/internal/store"
	"github.com/selvedge/candy/web"
)

var version = "dev"

func env(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

func main() {
	listen := flag.String("listen", env("CANDY_LISTEN", ":8080"), "address the web UI listens on (env CANDY_LISTEN)")
	data := flag.String("data", env("CANDY_DATA", "data"), "data directory for equipment and scenario files (env CANDY_DATA)")
	driver := flag.String("driver", env("CANDY_DRIVER", defaultDriver), "bus access: socketcan (Linux) or sim (in-memory simulator) (env CANDY_DRIVER)")
	simIfaces := flag.String("sim-interfaces", env("CANDY_SIM_INTERFACES", "can0,can1"), "simulator: comma-separated interface names")
	simWire := flag.Bool("sim-wire", env("CANDY_SIM_WIRE", "") != "", "simulator: cable the first two interfaces together, so each receives the other's frames")
	showVersion := flag.Bool("version", false, "print the version and exit")
	flag.Parse()
	if *showVersion {
		fmt.Println("candy", version)
		return
	}

	log := slog.New(slog.NewTextHandler(os.Stderr, nil))
	slog.SetDefault(log)
	if err := run(log, *listen, *data, *driver, *simIfaces, *simWire); err != nil {
		log.Error("candy stopped", "error", err)
		os.Exit(1)
	}
}

func run(log *slog.Logger, listen, data, driver, simIfaces string, simWire bool) error {
	var drv can.Driver
	switch driver {
	case "socketcan":
		d, err := socketCAN()
		if err != nil {
			return err
		}
		drv = d
	case "sim":
		var names []string
		for _, n := range strings.Split(simIfaces, ",") {
			if n = strings.TrimSpace(n); n != "" {
				names = append(names, n)
			}
		}
		sim := can.NewSim(names...)
		if simWire && len(names) >= 2 {
			sim.Wire(names[0], names[1])
		}
		drv = sim
		log.Warn("running on the in-memory bus simulator; no frames reach a real bus", "interfaces", names, "wired", simWire && len(names) >= 2)
	default:
		return fmt.Errorf("unknown driver %q (want socketcan or sim)", driver)
	}

	st, err := store.Open(data)
	if err != nil {
		return fmt.Errorf("data directory %s: %w", data, err)
	}
	eng, err := engine.New(drv, st, log)
	if err != nil {
		return err
	}
	// Whatever happens below, transmission ends before the process does.
	defer eng.Close()

	stop := make(chan struct{})
	srv := api.New(eng, st, web.FS(), log)
	go srv.Run(stop)
	httpSrv := &http.Server{Addr: listen, Handler: srv, ReadHeaderTimeout: 10 * time.Second}

	errc := make(chan error, 1)
	go func() { errc <- httpSrv.ListenAndServe() }()
	log.Info("candy started", "version", version, "listen", listen, "data", data, "driver", driver)

	sig := make(chan os.Signal, 1)
	signal.Notify(sig, syscall.SIGINT, syscall.SIGTERM)
	select {
	case s := <-sig:
		log.Info("shutting down", "signal", s.String())
	case err := <-errc:
		if !errors.Is(err, http.ErrServerClosed) {
			eng.Close()
			return err
		}
	}
	eng.Close() // bus goes quiet first
	close(stop)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	httpSrv.Shutdown(ctx)
	return nil
}
