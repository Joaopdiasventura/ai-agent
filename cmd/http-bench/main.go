package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"math"
	"net"
	"net/http"
	"os"
	"runtime"
	"sort"
	"strconv"
	"sync"
	"time"
)

const productionEndpoint = "https://ai.joaopdias.dev.br/ask"
const productionRequestTimeout = 12 * time.Second
const maximumProductionRequests = 120
const maximumProductionConcurrency = 2
const maximumProductionRate = 5.0
const stopAfterRepeatedTransientFailures = 2

type config struct {
	requests    int
	concurrency int
	rate        float64
	confirmed   bool
}

type benchmarkReport struct {
	TargetURL               string         `json:"target_url"`
	StartedAtUTC            string         `json:"started_at_utc"`
	ConfiguredRequests      int            `json:"configured_request_count"`
	RequestCount            int            `json:"request_count"`
	Concurrency             int            `json:"concurrency"`
	ConfiguredRatePerSecond float64        `json:"configured_rate_per_second"`
	RequestTimeoutMS        int64          `json:"request_timeout_ms"`
	GoVersion               string         `json:"go_version"`
	GOOS                    string         `json:"goos"`
	GOARCH                  string         `json:"goarch"`
	GOMAXPROCS              int            `json:"gomaxprocs"`
	SuccessfulRequests      int            `json:"successful_requests"`
	FailedRequests          int            `json:"failed_requests"`
	TimedOutRequests        int            `json:"timed_out_requests"`
	RateLimitedRequests     int            `json:"rate_limited_requests"`
	Non2xxResponses         int            `json:"non_2xx_responses"`
	TransportFailures       int            `json:"transport_failures"`
	HTTPStatusDistribution  map[string]int `json:"http_status_distribution"`
	CompletedRequestsPerSec float64        `json:"throughput_requests_per_second"`
	ElapsedNS               int64          `json:"elapsed_ns"`
	LatencySampleCount      int            `json:"latency_sample_count"`
	P50NS                   int64          `json:"p50_ns"`
	P50SampleCount          int            `json:"p50_sample_count"`
	P95NS                   int64          `json:"p95_ns"`
	P95SampleCount          int            `json:"p95_sample_count"`
	P99NS                   int64          `json:"p99_ns"`
	P99SampleCount          int            `json:"p99_sample_count"`
	StoppedEarly            bool           `json:"stopped_early"`
	StopReason              string         `json:"stop_reason,omitempty"`
	MeasurementNote         string         `json:"measurement_note"`
}

type requestJob struct{ index int }

type requestOutcome struct {
	index     int
	status    int
	latency   time.Duration
	timedOut  bool
	transport bool
}

func main() {
	settings := config{}
	flag.IntVar(&settings.requests, "requests", maximumProductionRequests, "total requests (maximum 120)")
	flag.IntVar(&settings.concurrency, "concurrency", 1, "concurrent requests (maximum 2)")
	flag.Float64Var(&settings.rate, "rate", 1, "maximum request start rate per second (maximum 5)")
	flag.BoolVar(&settings.confirmed, "confirm-production", false, "required before sending requests to the production API")
	flag.Parse()
	if err := validateConfig(settings); err != nil {
		fail(err)
	}

	transport := http.DefaultTransport.(*http.Transport).Clone()
	client := &http.Client{
		Transport: transport,
		Timeout:   productionRequestTimeout,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	defer transport.CloseIdleConnections()

	report := runBenchmark(client, settings)
	encoder := json.NewEncoder(os.Stdout)
	encoder.SetIndent("", "  ")
	if err := encoder.Encode(report); err != nil {
		fail(err)
	}
}

func validateConfig(settings config) error {
	if !settings.confirmed {
		return errors.New("refusing production requests without --confirm-production")
	}
	if settings.requests < 1 || settings.requests > maximumProductionRequests {
		return fmt.Errorf("requests must be between 1 and %d", maximumProductionRequests)
	}
	if settings.concurrency < 1 || settings.concurrency > maximumProductionConcurrency {
		return fmt.Errorf("concurrency must be between 1 and %d", maximumProductionConcurrency)
	}
	if math.IsNaN(settings.rate) || math.IsInf(settings.rate, 0) || settings.rate <= 0 || settings.rate > maximumProductionRate {
		return fmt.Errorf("rate must be greater than zero and no more than %.0f requests per second", maximumProductionRate)
	}
	return nil
}

func runBenchmark(client *http.Client, settings config) benchmarkReport {
	return runBenchmarkAt(client, productionEndpoint, settings)
}

func runBenchmarkAt(client *http.Client, endpoint string, settings config) benchmarkReport {
	startedAt := time.Now().UTC()
	report := benchmarkReport{
		TargetURL:               endpoint,
		StartedAtUTC:            startedAt.Format(time.RFC3339Nano),
		ConfiguredRequests:      settings.requests,
		Concurrency:             settings.concurrency,
		ConfiguredRatePerSecond: settings.rate,
		RequestTimeoutMS:        productionRequestTimeout.Milliseconds(),
		GoVersion:               runtime.Version(),
		GOOS:                    runtime.GOOS,
		GOARCH:                  runtime.GOARCH,
		GOMAXPROCS:              runtime.GOMAXPROCS(0),
 		HTTPStatusDistribution:  make(map[string]int),
		MeasurementNote:         "Client-observed end-to-end round trips include network, TLS, server, and configured provider time. This low-rate production run is a smoke/observation benchmark, not a capacity or stress test.",
	}

	jobs := make(chan requestJob)
	outcomes := make(chan requestOutcome, settings.concurrency)
	var workers sync.WaitGroup
	workers.Add(settings.concurrency)
	for worker := 0; worker < settings.concurrency; worker++ {
		go func() {
			defer workers.Done()
			for job := range jobs {
				outcomes <- performRequestAt(client, endpoint, job.index)
			}
		}()
	}

	interval := time.Duration(float64(time.Second) / settings.rate)
	latencies := make([]int64, 0, settings.requests)
	started := time.Now()
	sent, inFlight := 0, 0
	previousTransient := ""
	transientStreak := 0
	stopSending := false
	recordOutcome := func(outcome requestOutcome) {
		report.RequestCount++
		latencies = append(latencies, outcome.latency.Nanoseconds())
		if outcome.status != 0 {
			report.HTTPStatusDistribution[strconv.Itoa(outcome.status)]++
		}
		if outcome.status >= 200 && outcome.status < 300 && !outcome.transport {
			report.SuccessfulRequests++
		} else {
			report.FailedRequests++
		}
		if outcome.status == http.StatusTooManyRequests {
			report.RateLimitedRequests++
		}
		if outcome.status != 0 && (outcome.status < 200 || outcome.status >= 300) {
			report.Non2xxResponses++
		}
		if outcome.transport {
			report.TransportFailures++
		}
		if outcome.timedOut {
			report.TimedOutRequests++
		}

		transient := transientFailureKind(outcome)
		if transient == "" {
			previousTransient = ""
			transientStreak = 0
		} else if transient == previousTransient {
			transientStreak++
		} else {
			previousTransient = transient
			transientStreak = 1
		}
		if transientStreak >= stopAfterRepeatedTransientFailures && !stopSending {
			stopSending = true
			report.StoppedEarly = true
			report.StopReason = "repeated_" + transient
		}
		if report.RequestCount%10 == 0 || stopSending {
			fmt.Fprintf(os.Stderr, "http-bench completed=%d configured=%d\n", report.RequestCount, settings.requests)
		}
	}

	nextStart := time.Now()
	for sent < settings.requests && !stopSending {
		if inFlight >= settings.concurrency {
			outcome := <-outcomes
			inFlight--
			recordOutcome(outcome)
			continue
		}
		if sent > 0 {
			timer := time.NewTimer(time.Until(nextStart))
			waiting := true
			for waiting && !stopSending {
				select {
				case outcome := <-outcomes:
					inFlight--
					recordOutcome(outcome)
				case <-timer.C:
					waiting = false
				}
			}
			if !timer.Stop() {
				select {
				case <-timer.C:
				default:
				}
			}
			if stopSending {
				break
			}
		}
		jobs <- requestJob{index: sent}
		sent++
		inFlight++
		nextStart = time.Now().Add(interval)
	}
	for inFlight > 0 {
		outcome := <-outcomes
		inFlight--
		recordOutcome(outcome)
	}
	close(jobs)
	workers.Wait()

	report.ElapsedNS = time.Since(started).Nanoseconds()
	if report.ElapsedNS > 0 {
		report.CompletedRequestsPerSec = float64(report.RequestCount) / (float64(report.ElapsedNS) / float64(time.Second))
	}
	report.LatencySampleCount = len(latencies)
	sort.Slice(latencies, func(i, j int) bool { return latencies[i] < latencies[j] })
	report.P50NS = percentile(latencies, 0.50)
	report.P50SampleCount = len(latencies)
	report.P95NS = percentile(latencies, 0.95)
	report.P95SampleCount = len(latencies)
	report.P99NS = percentile(latencies, 0.99)
	report.P99SampleCount = len(latencies)
	return report
}

func performRequestAt(client *http.Client, endpoint string, index int) requestOutcome {
	ctx, cancel := context.WithTimeout(context.Background(), productionRequestTimeout)
	defer cancel()
	body := bytes.NewBufferString(`{"content":"Does João know Go?"}`)
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, body)
	if err != nil {
		return requestOutcome{index: index, timedOut: isTimeout(err), transport: true}
	}
	request.Header.Set("Content-Type", "application/json")
	started := time.Now()
	response, err := client.Do(request)
	latency := time.Since(started)
	if err != nil {
		return requestOutcome{index: index, latency: latency, timedOut: isTimeout(err), transport: true}
	}
	_, bodyErr := io.Copy(io.Discard, response.Body)
	closeErr := response.Body.Close()
	if bodyErr != nil || closeErr != nil {
		return requestOutcome{index: index, status: response.StatusCode, latency: time.Since(started), timedOut: isTimeout(bodyErr) || isTimeout(closeErr), transport: true}
	}
	return requestOutcome{index: index, status: response.StatusCode, latency: time.Since(started)}
}

func transientFailureKind(outcome requestOutcome) string {
	switch {
	case outcome.status == http.StatusTooManyRequests:
		return "http_429"
	case outcome.status >= 500 && outcome.status <= 599:
		return "http_5xx"
	case outcome.transport:
		return "transport_failure"
	default:
		return ""
	}
}

func isTimeout(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return true
	}
	var networkError net.Error
	return errors.As(err, &networkError) && networkError.Timeout()
}

func percentile(sortedValues []int64, percentile float64) int64 {
	if len(sortedValues) == 0 {
		return 0
	}
	index := int(math.Ceil(percentile*float64(len(sortedValues)))) - 1
	index = max(0, min(index, len(sortedValues)-1))
	return sortedValues[index]
}

func fail(err error) {
	fmt.Fprintln(os.Stderr, err)
	os.Exit(1)
}
