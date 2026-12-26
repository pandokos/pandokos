// Command load is the program of the load harness: the mock provider, the driver and the report. See test/load/README.md.
// The mock and the driver are separate processes, on one host or on two, so that the garbage collection of the one that
// measures is not in what is measured.
package main

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"maps"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"os/signal"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/pandokos/pandokos/test/load/drive"
	"github.com/pandokos/pandokos/test/load/hist"
	"github.com/pandokos/pandokos/test/load/mock"
	"github.com/pandokos/pandokos/test/load/report"
)

const usage = "usage: load mock [flags] | load drive calls|streams [flags] | load report <files> | load machine"

// errFailures is a run or a report with failures that no experiment expected.
var errFailures = errors.New("calls failed that the experiment does not expect")

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx, os.Args[1:], os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "load:", err)
		stop()
		os.Exit(1) //nolint:gocritic // stop has run
	}
}

func run(ctx context.Context, args []string, out io.Writer) error {
	if len(args) == 0 {
		return errors.New(usage)
	}
	switch args[0] {
	case "mock":
		return serveMock(ctx, args[1:], out)
	case "drive":
		return driveRun(ctx, args[1:], out)
	case "report":
		return printReports(args[1:], out)
	case "machine":
		return json.NewEncoder(out).Encode(report.ReadMachine())
	}
	return errors.New(usage)
}

func serveMock(ctx context.Context, args []string, out io.Writer) error {
	f := flag.NewFlagSet("load mock", flag.ContinueOnError)
	address := f.String("address", "127.0.0.1:0", "listen address")
	o := mock.Options{}
	f.DurationVar(&o.AnswerDelay, "answer-delay", 20*time.Millisecond, "time before an answer that is not streamed")
	f.DurationVar(&o.FirstEvent, "first-event", 300*time.Millisecond, "time before the first event of a stream")
	f.DurationVar(&o.Period, "period", 200*time.Millisecond, "time between events")
	f.IntVar(&o.Events, "events", 400, "events with text in a stream")
	f.IntVar(&o.Size, "size", 100, "bytes of the text of an answer and of an event")
	if err := f.Parse(args); err != nil {
		return err
	}
	l, err := (&net.ListenConfig{}).Listen(ctx, "tcp", *address)
	if err != nil {
		return err
	}
	// The address is printed so that whoever started the mock on port 0 can read it.
	if _, err := fmt.Fprintf(out, "listening %s\n", l.Addr()); err != nil {
		return err
	}
	srv := &http.Server{Handler: mock.New(o), ReadHeaderTimeout: 10 * time.Second}
	go func() {
		<-ctx.Done()
		_ = srv.Close()
	}()
	if err := srv.Serve(l); !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

// pairs is a repeatable flag name=value.
type pairs map[string]string

func (p pairs) String() string { return "" }

func (p pairs) Set(s string) error {
	name, value, ok := strings.Cut(s, "=")
	// A report names no address: a value that holds one is refused.
	if !ok || name == "" || strings.Contains(value, "://") {
		return errors.New("want name=value, and no address in the value")
	}
	p[name] = value
	return nil
}

func driveRun(ctx context.Context, args []string, out io.Writer) error {
	if len(args) == 0 || (args[0] != "calls" && args[0] != "streams") {
		return errors.New(usage)
	}
	mode := args[0]
	f := flag.NewFlagSet("load drive "+mode, flag.ContinueOnError)
	targets := f.String("targets", "", "file of the callers: a JSON array of url, headers and body")
	experiment := f.String("experiment", "run", "name of the experiment")
	variant := f.String("variant", "through", "direct, through, or a setup of the experiment")
	dir := f.String("out", "local/load", "directory of the reports")
	seed := f.Uint64("seed", 1, "seed of the arrivals")
	short := f.Bool("short", false, "a short form that proves the run works: the report says that it is not a figure")
	busy := f.Float64("busy-before", -1, "CPUs at work just before this run, measured by who started it: checked in place of the load of the last minute, which still holds the runs before")
	rate := f.Float64("rate", 100, "calls a second (calls)")
	duration := f.Duration("duration", 30*time.Second, "measured time (calls)")
	warmup := f.Duration("warmup", 10*time.Second, "time before it at a tenth of the rate (calls)")
	streams := f.Int("streams", 1000, "streams (streams)")
	ramp := f.Duration("ramp", 10*time.Second, "time over which they are opened (streams)")
	plateau := f.Duration("plateau", time.Minute, "time they are measured (streams)")
	timeout := f.Duration("timeout", 0, "of a call, or of a stream beyond ramp and plateau")
	eventDelay := f.String("event-delay", "", "true or false: measure the delay of an event, which needs the mock on this host (default: when every caller's address is of this host)")
	trusted := f.String("tls-ca", "", "file of the authority of the callers' servers (calls)")
	clientCert := f.String("tls-cert", "", "file of the client certificate to present (calls)")
	clientKey := f.String("tls-key", "", "file of its private key (calls)")
	newConnections := f.Bool("new-connections", false, "a connection and a handshake for every call (calls, with -tls-ca)")
	processes, config, versions, expected := pairs{}, pairs{}, pairs{}, []string{}
	f.Var(processes, "pid", "name=pid of a process of this host to watch (repeatable)")
	f.Var(config, "config", "name=value of the configuration that is not the default (repeatable)")
	f.Var(versions, "version", "name=value: the version of a service (repeatable)")
	f.Func("expect", "a kind of failure the experiment expects, by its start (repeatable)", func(s string) error {
		expected = append(expected, s)
		return nil
	})
	if err := f.Parse(args[1:]); err != nil {
		return err
	}
	callers, err := drive.ReadTargets(*targets)
	if err != nil {
		return err
	}
	watched := []report.Named{{Name: "driver", PID: os.Getpid()}}
	for _, name := range slices.Sorted(maps.Keys(processes)) {
		v := processes[name]
		pid, err := strconv.Atoi(v)
		if err != nil {
			return fmt.Errorf("-pid %s: %q is not a process", name, v)
		}
		watched = append(watched, report.Named{Name: name, PID: pid})
	}
	sameHost := loopback(callers)
	if *eventDelay != "" {
		if sameHost, err = strconv.ParseBool(*eventDelay); err != nil {
			return fmt.Errorf("-event-delay: %w", err)
		}
	}
	if mode == "streams" {
		// A stream is one connection; the rest is for the files the program has open anyway.
		if err := drive.FileLimit(*streams + 100); err != nil {
			return err
		}
	}
	var client *http.Client
	if *trusted != "" {
		tlsConfig, err := clientTLS(*trusted, *clientCert, *clientKey)
		if err != nil {
			return err
		}
		client = drive.NewTLSClient(int(*rate)*2, tlsConfig, *newConnections)
	}
	force := os.Getenv("FORCE") == "1"
	load, err := report.Load()
	if err != nil {
		return err
	}
	atWork := load
	if *busy >= 0 {
		atWork = *busy
	}
	if err := report.CheckQuiet(atWork, force); err != nil {
		return err
	}

	r := &report.Report{Experiment: *experiment, Variant: *variant, Started: time.Now().UTC().Format(time.RFC3339),
		Machine: report.ReadMachine(), Forced: force, Short: *short, Versions: versions, Config: config, Mode: mode, Expected: expected}
	r.Commit, r.Clean = commit(ctx)
	stop := report.Watch(watched)
	switch mode {
	case "calls":
		res, err := drive.Calls(ctx, drive.CallsOptions{Callers: callers, Rate: *rate, Duration: *duration, Warmup: *warmup, Seed: *seed, Timeout: *timeout, Client: client})
		r.Processes, r.Load = stop()
		if *busy >= 0 {
			r.Load.BusyBefore = busy
		}
		if err != nil {
			return err
		}
		r.Rate, r.LoadStarted = *rate, res.Start.UTC().Format(time.RFC3339Nano)
		r.Seconds = map[string]float64{"warmup": warmup.Seconds(), "duration": duration.Seconds()}
		r.Calls = report.Counts{Sent: res.Sent, Measured: res.Measured, Failed: res.Failed, LateStarts: res.Late}
		r.Failures = res.Failures
		r.Histograms = map[string]*hist.Hist{"waiting": res.Waiting}
	case "streams":
		res, err := drive.Streams(ctx, drive.StreamsOptions{Callers: callers, Streams: *streams, Ramp: *ramp, Plateau: *plateau, Seed: *seed, Timeout: *timeout, SameHost: sameHost})
		r.Processes, r.Load = stop()
		if *busy >= 0 {
			r.Load.BusyBefore = busy
		}
		if err != nil {
			return err
		}
		r.Streams = *streams
		r.Seconds = map[string]float64{"ramp": ramp.Seconds(), "plateau": plateau.Seconds()}
		r.Calls = report.Counts{Sent: res.Sent, Measured: res.Sent, Failed: res.Failed, LateStarts: res.Late, Events: res.Events, PeakOpen: res.PeakOpen}
		r.Failures = res.Failures
		r.Histograms = map[string]*hist.Hist{"first event": res.FirstEvent}
		if res.Delay != nil {
			r.Histograms["delay of an event"] = res.Delay
		}
	}
	r.SetPinned()
	path, err := r.Write(*dir)
	if err != nil {
		return err
	}
	var failed int64
	for _, n := range r.Failures {
		failed += n
	}
	first := "no call failed"
	if failed > 0 {
		first = fmt.Sprintf("FAILURES: %d calls failed", failed)
	}
	if _, err := fmt.Fprintf(out, "%s\nreport %s\n", first, path); err != nil {
		return err
	}
	if r.Unexpected() > 0 {
		return errFailures
	}
	return nil
}

// loopback is whether every caller's address is of this host.
func loopback(callers []drive.Caller) bool {
	for _, c := range callers {
		u, err := url.Parse(c.URL)
		if err != nil {
			return false
		}
		if ip := net.ParseIP(u.Hostname()); u.Hostname() != "localhost" && (ip == nil || !ip.IsLoopback()) {
			return false
		}
	}
	return true
}

// commit is the commit of the tree the program runs in and whether nothing is changed in it; "unknown" outside one.
func commit(ctx context.Context) (string, bool) {
	id, err := exec.CommandContext(ctx, "git", "rev-parse", "HEAD").Output()
	if err != nil {
		return "unknown", false
	}
	changes, err := exec.CommandContext(ctx, "git", "status", "--porcelain").Output()
	return strings.TrimSpace(string(id)), err == nil && len(changes) == 0
}

func printReports(files []string, out io.Writer) error {
	if len(files) == 0 {
		return errors.New(usage)
	}
	var reports []*report.Report
	for _, f := range files {
		r, err := report.Read(f)
		if err != nil {
			return err
		}
		reports = append(reports, r)
	}
	e, err := report.Print(out, reports)
	if err != nil {
		return err
	}
	if e.Unexpected > 0 {
		return errFailures
	}
	return nil
}

// clientTLS trusts the authority of ca and presents the certificate of cert and key, when they are given.
func clientTLS(ca, cert, key string) (*tls.Config, error) {
	pem, err := os.ReadFile(ca) //nolint:gosec // a file the operator of the tool names
	if err != nil {
		return nil, err
	}
	config := &tls.Config{RootCAs: x509.NewCertPool(), MinVersion: tls.VersionTLS12}
	if !config.RootCAs.AppendCertsFromPEM(pem) {
		return nil, fmt.Errorf("-tls-ca %s: no certificate", ca)
	}
	if cert != "" {
		pair, err := tls.LoadX509KeyPair(cert, key)
		if err != nil {
			return nil, err
		}
		config.Certificates = []tls.Certificate{pair}
	}
	return config, nil
}
