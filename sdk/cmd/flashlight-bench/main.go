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
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"regexp"
	"strconv"
	"syscall"
	"time"

	"connectrpc.com/connect"
	"github.com/anaregdesign/flashlight/sdk"
)

type options struct {
	endpoint          string
	ca                string
	cert              string
	key               string
	adminCert         string
	adminKey          string
	scenario          string
	collection        string
	workers           int
	documents         int
	payloadBytes      int
	batchSize         int
	pageSize          int
	hotKeys           int
	queryWritePercent int
	batchMissing      int
	batchDuplicate    int
	batchProjected    bool
	exportRange       int
	exportProjected   bool
	txConcurrency     int
	seed              uint64
	duration          time.Duration
	warmup            time.Duration
	requestTimeout    time.Duration
	setupTimeout      time.Duration
	setupOnly         bool
	skipSetup         bool
	responseGzip      bool
	startGate         string
}

func parseOptions(args []string, stderr io.Writer) (options, error) {
	var c options
	flags := flag.NewFlagSet("flashlight-bench", flag.ContinueOnError)
	flags.SetOutput(stderr)
	flags.StringVar(&c.endpoint, "url", "http://127.0.0.1:8080", "Flashlight base URL")
	flags.StringVar(&c.ca, "ca", "", "TLS server CA PEM file (default system roots)")
	flags.StringVar(&c.cert, "cert", "", "Document API client certificate PEM file")
	flags.StringVar(&c.key, "key", "", "Document API client private key PEM file")
	flags.StringVar(&c.adminCert, "admin-cert", "", "Admin operator client certificate PEM file for indexed fixture setup")
	flags.StringVar(&c.adminKey, "admin-key", "", "Admin operator client private key PEM file for indexed fixture setup")
	flags.StringVar(&c.scenario, "scenario", "point-mixed", "point-mixed, indexed-query, indexed-query-projected, indexed-export, batch-enrichment, hot-transaction, batch-ingest, rolling-retention, or collection-scan")
	flags.StringVar(&c.collection, "collection", "", "benchmark collection (default bench-<scenario>)")
	flags.IntVar(&c.workers, "workers", 16, "number of concurrent closed-loop workers")
	flags.IntVar(&c.documents, "documents", 10000, "number of seeded documents (except batch-ingest)")
	flags.IntVar(&c.payloadBytes, "payload-bytes", 512, "bytes in each document's payload field, from 0 to 122880")
	flags.IntVar(&c.batchSize, "batch-size", 16, "size of each batch in ingestion, BatchGet, and fixture setup (1 to 32)")
	flags.IntVar(&c.pageSize, "page-size", 25, "maximum documents requested per List or Query page (1 to 100)")
	flags.IntVar(&c.hotKeys, "hot-keys", 8, "hot inventory keys for hot-transaction (at least 2)")
	flags.IntVar(&c.queryWritePercent, "query-write-percent", 20, "percentage of indexed Query actions that patch indexed fields (0 to 100)")
	flags.IntVar(&c.batchMissing, "batch-missing-percent", 20, "percentage of new BatchGet references that point to missing documents in batch-enrichment (0 to 100)")
	flags.IntVar(&c.batchDuplicate, "batch-duplicate-percent", 10, "chance that each BatchGet reference after the first repeats an earlier reference in batch-enrichment (0 to 100)")
	flags.BoolVar(&c.batchProjected, "batch-projected", false, "select enrichment fields with a mask in batch-enrichment")
	flags.IntVar(&c.exportRange, "export-range-documents", 200, "documents per indexed-export time range, capped by the selected tenant's document count")
	flags.BoolVar(&c.exportProjected, "export-projected", true, "select export fields with a mask in indexed-export")
	flags.IntVar(&c.txConcurrency, "transaction-concurrency", 0, "concurrent SDK transactions in the hot key group (0 uses the default SDK path)")
	flags.Uint64Var(&c.seed, "seed", 1, "random seed for workload selection and fixture payloads")
	flags.DurationVar(&c.duration, "duration", 15*time.Second, "time to start measured operations")
	flags.DurationVar(&c.warmup, "warmup", 3*time.Second, "unmeasured warmup duration")
	flags.DurationVar(&c.requestTimeout, "request-timeout", 10*time.Second, "deadline for each workload operation and HTTP request")
	flags.DurationVar(&c.setupTimeout, "setup-timeout", 15*time.Minute, "deadline for preparing the fixture")
	flags.BoolVar(&c.setupOnly, "setup-only", false, "prepare the fixture and exit")
	flags.BoolVar(&c.skipSetup, "skip-setup", false, "use an existing fixture with matching flags")
	flags.BoolVar(&c.responseGzip, "response-gzip", true, "accept gzip-compressed responses")
	flags.StringVar(&c.startGate, "start-gate", "", "wait up to 60s after warmup for this file before measuring")
	if err := flags.Parse(args); err != nil {
		return c, err
	}
	if flags.NArg() != 0 {
		return c, errors.New("unexpected positional arguments")
	}
	if _, ok := scenarios[c.scenario]; !ok {
		return c, fmt.Errorf("unknown scenario %q", c.scenario)
	}
	if c.collection == "" {
		c.collection = "bench-" + c.scenario
	}
	if !collectionName.MatchString(c.collection) {
		return c, errors.New("collection must be 1 to 64 ASCII letters, digits, or ._~-")
	}
	endpoint, err := url.Parse(c.endpoint)
	if err != nil || endpoint.Hostname() == "" || endpoint.User != nil || endpoint.Fragment != "" ||
		endpoint.ForceQuery || endpoint.RawQuery != "" || endpoint.Path != "" && endpoint.Path != "/" ||
		endpoint.Scheme != "http" && endpoint.Scheme != "https" {
		return c, errors.New("url must be an HTTP or HTTPS base URL without credentials, path, query or fragment")
	}
	if (c.cert == "") != (c.key == "") || (c.adminCert == "") != (c.adminKey == "") {
		return c, errors.New("client certificates and private keys must be supplied in pairs")
	}
	if c.indexed() && !c.skipSetup && c.adminCert == "" {
		return c, errors.New("indexed fixture setup requires -admin-cert and -admin-key")
	}
	if endpoint.Scheme != "https" && (c.ca != "" || c.cert != "" || c.adminCert != "") {
		return c, errors.New("TLS options require an HTTPS URL")
	}
	if c.setupOnly && (c.skipSetup || c.startGate != "") {
		return c, errors.New("setup-only cannot be combined with skip-setup or start-gate")
	}
	if c.workers < 1 || c.documents < 1 || c.payloadBytes < 0 || c.payloadBytes > 120<<10 ||
		c.batchSize < 1 || c.batchSize > 32 || c.pageSize < 1 || c.pageSize > 100 || c.hotKeys < 2 ||
		c.scenario == "hot-transaction" && c.documents < 2 {
		return c, errors.New("workers, documents, payload-bytes, batch-size, page-size or hot-keys are outside the supported range")
	}
	if c.queryWritePercent < 0 || c.queryWritePercent > 100 {
		return c, errors.New("query-write-percent must be between 0 and 100")
	}
	if c.batchMissing < 0 || c.batchMissing > 100 || c.batchDuplicate < 0 || c.batchDuplicate > 100 {
		return c, errors.New("batch-missing-percent and batch-duplicate-percent must be between 0 and 100")
	}
	if c.scenario == "batch-enrichment" && c.documents < c.batchSize {
		return c, errors.New("batch-enrichment requires at least batch-size seeded documents")
	}
	if c.scenario == "rolling-retention" && c.documents < c.workers {
		return c, errors.New("rolling-retention requires at least one seeded document per worker")
	}
	if c.exportRange < 1 {
		return c, errors.New("export-range-documents must be positive")
	}
	if c.duration <= 0 || c.warmup < 0 || c.requestTimeout <= 0 || c.setupTimeout <= 0 {
		return c, errors.New("duration, request-timeout and setup-timeout must be positive, and warmup must be nonnegative")
	}
	if c.txConcurrency < 0 || c.txConcurrency > 0 && c.scenario != "hot-transaction" {
		return c, errors.New("transaction-concurrency must be nonnegative and applies only to hot-transaction")
	}
	return c, nil
}

var collectionName = regexp.MustCompile(`^[a-zA-Z0-9._~-]{1,64}$`)

func (c options) indexed() bool {
	return c.scenario == "indexed-query" || c.scenario == "indexed-query-projected" || c.scenario == "indexed-export"
}

func main() {
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	err := run(ctx, os.Args[1:], os.Stdout, os.Stderr)
	cancel()
	if err != nil && !errors.Is(err, flag.ErrHelp) {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(ctx context.Context, args []string, stdout, stderr io.Writer) error {
	c, err := parseOptions(args, stderr)
	if err != nil {
		return err
	}
	documentHTTP, err := newHTTPClient(c, c.cert, c.key)
	if err != nil {
		return fmt.Errorf("document client: %w", err)
	}
	wire := newResponseByteTransport(documentHTTP.Transport.(*http.Transport))
	documentHTTP.Transport = wire
	defer documentHTTP.CloseIdleConnections()
	var clientOptions []connect.ClientOption
	if !c.responseGzip {
		clientOptions = append(clientOptions, connect.WithAcceptCompression("gzip", nil, nil))
	}
	client := sdk.NewClient(documentHTTP, c.endpoint, clientOptions...)
	var hotTransactions transactionRunner = client
	if c.txConcurrency > 0 {
		hotTransactions, err = sdk.NewTransactionLimiter(client, c.txConcurrency)
		if err != nil {
			return err
		}
	}
	if !c.skipSetup {
		setupCtx, cancel := context.WithTimeout(ctx, c.setupTimeout)
		err := prepareFixture(setupCtx, c, client, stderr)
		cancel()
		if err != nil || c.setupOnly {
			return err
		}
	}
	runID := strconv.FormatInt(time.Now().UnixNano(), 36)
	var retentionPositions []uint64
	if c.scenario == "rolling-retention" {
		retentionPositions = make([]uint64, c.workers)
	}
	if c.warmup > 0 {
		fmt.Fprintf(stderr, "warming up %s for %s\n", c.scenario, c.warmup)
		warmup := measure(ctx, c, client, hotTransactions, retentionPositions, runID+"-warmup", c.warmup)
		if c.scenario == "rolling-retention" && warmup.Successes != warmup.Attempts {
			return fmt.Errorf("rolling-retention warmup: %s", warmup.Operations["apply_replace"].FirstError)
		}
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if c.startGate != "" {
		fmt.Fprintln(stderr, "measurement ready")
		if err := waitForGate(ctx, c.startGate); err != nil {
			return fmt.Errorf("start gate: %w", err)
		}
	}
	fmt.Fprintf(stderr, "measuring %s for %s with %d workers\n", c.scenario, c.duration, c.workers)
	baselineBytes := wire.bytesSince(nil)
	startCPU, hasCPU := processCPU()
	result := measure(ctx, c, client, hotTransactions, retentionPositions, runID, c.duration)
	if endCPU, ok := processCPU(); hasCPU && ok {
		seconds := (endCPU - startCPU).Seconds()
		result.ClientProcessCPUSeconds = &seconds
	}
	result.ResponseBodyBytes = wire.bytesSince(baselineBytes)
	encoder := json.NewEncoder(stdout)
	encoder.SetIndent("", "  ")
	if err := encoder.Encode(result); err != nil {
		return err
	}
	return ctx.Err()
}

func newHTTPClient(c options, cert, key string) (*http.Client, error) {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.MaxIdleConns = max(100, c.workers)
	transport.MaxIdleConnsPerHost = c.workers
	transport.ForceAttemptHTTP2 = true
	transport.DisableCompression = !c.responseGzip
	tlsConfig := &tls.Config{MinVersion: tls.VersionTLS12}
	if c.ca != "" {
		bundle, err := os.ReadFile(c.ca)
		if err != nil {
			return nil, err
		}
		tlsConfig.RootCAs = x509.NewCertPool()
		if !tlsConfig.RootCAs.AppendCertsFromPEM(bundle) {
			return nil, errors.New("CA file contains no certificates")
		}
	}
	if cert != "" {
		certificate, err := tls.LoadX509KeyPair(cert, key)
		if err != nil {
			return nil, err
		}
		tlsConfig.Certificates = []tls.Certificate{certificate}
	}
	transport.TLSClientConfig = tlsConfig
	return &http.Client{
		Transport: transport,
		Timeout:   c.requestTimeout,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}, nil
}

func waitForGate(ctx context.Context, path string) error {
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	poll := time.NewTicker(25 * time.Millisecond)
	defer poll.Stop()
	for {
		if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
			return err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-poll.C:
		}
	}
}
