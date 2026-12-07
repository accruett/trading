package jobs

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/nats-io/nats.go"

	"github.com/accruett/trading/internal/config"
	"github.com/accruett/trading/internal/messaging"
	"github.com/accruett/trading/internal/scheduler"
)

var discard = slog.New(slog.NewTextHandler(io.Discard, nil))

// setup starts an in-process NATS server and a router with the jobs routes.
func setup(t *testing.T) (*nats.Conn, *gin.Engine) {
	t.Helper()
	srv, err := messaging.StartServer(config.Natsd{Host: "127.0.0.1", Port: -1, StoreDir: t.TempDir()}, discard)
	if err != nil {
		t.Fatalf("StartServer: %v", err)
	}
	t.Cleanup(func() { messaging.StopServer(srv) })
	nc, err := messaging.ConnectInProcess("test", srv, discard)
	if err != nil {
		t.Fatalf("Connect: %v", err)
	}
	t.Cleanup(nc.Close)

	gin.SetMode(gin.TestMode)
	router := gin.New()
	RegisterRoutes(router.Group("/api/v1"), nc)
	return nc, router
}

// serveScheduler registers one cron job named "nightly" for service and
// answers its requests. runs counts the job's runs.
func serveScheduler(t *testing.T, nc *nats.Conn, service string, runs *atomic.Int32) {
	t.Helper()
	s, err := scheduler.New(discard)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Cron("nightly", "0 3 * * *", func(context.Context) error {
		runs.Add(1)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	s.Start()
	t.Cleanup(s.Stop)
	if err := Serve(nc, service, s, discard); err != nil {
		t.Fatalf("Serve: %v", err)
	}
}

func do(t *testing.T, router *gin.Engine, method, path string) *httptest.ResponseRecorder {
	t.Helper()
	w := httptest.NewRecorder()
	router.ServeHTTP(w, httptest.NewRequestWithContext(t.Context(), method, path, nil))
	return w
}

func TestListShowsEachServiceAndUnreachable(t *testing.T) {
	nc, router := setup(t)
	var runs atomic.Int32
	serveScheduler(t, nc, "trader", &runs) // marketd and engine are not serving

	w := do(t, router, http.MethodGet, "/api/v1/system/jobs")
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, body %s", w.Code, w.Body)
	}
	var body struct {
		Services []serviceJobs `json:"services"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if len(body.Services) != len(Services) {
		t.Fatalf("services = %+v", body.Services)
	}
	marketd, trader := body.Services[0], body.Services[1]
	if marketd.Service != "marketd" || marketd.Reachable || len(marketd.Jobs) != 0 {
		t.Errorf("marketd = %+v, want unreachable with no jobs", marketd)
	}
	if trader.Service != "trader" || !trader.Reachable || len(trader.Jobs) != 1 {
		t.Fatalf("trader = %+v, want reachable with one job", trader)
	}
	if j := trader.Jobs[0]; j.Name != "nightly" || j.Schedule != "cron 0 3 * * *" || j.NextRun.IsZero() {
		t.Errorf("job = %+v", j)
	}
}

func TestRunStartsJob(t *testing.T) {
	nc, router := setup(t)
	var runs atomic.Int32
	serveScheduler(t, nc, "marketd", &runs)

	w := do(t, router, http.MethodPost, "/api/v1/system/jobs/marketd/nightly/run")
	if w.Code != http.StatusAccepted {
		t.Fatalf("status = %d, body %s", w.Code, w.Body)
	}
	deadline := time.Now().Add(2 * time.Second)
	for runs.Load() != 1 {
		if time.Now().After(deadline) {
			t.Fatal("job did not run")
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func TestRunErrors(t *testing.T) {
	nc, router := setup(t)
	var runs atomic.Int32
	serveScheduler(t, nc, "marketd", &runs) // trader is not serving

	for path, want := range map[string]int{
		"/api/v1/system/jobs/nope/nightly/run":    http.StatusNotFound,   // unknown service
		"/api/v1/system/jobs/marketd/missing/run": http.StatusNotFound,   // unknown job
		"/api/v1/system/jobs/trader/nightly/run":  http.StatusBadGateway, // not reachable
	} {
		if w := do(t, router, http.MethodPost, path); w.Code != want {
			t.Errorf("%s: status = %d, want %d (body %s)", path, w.Code, want, w.Body)
		}
	}
	if runs.Load() != 0 {
		t.Errorf("runs = %d, want 0", runs.Load())
	}
}

func TestRunWhileRunningIsConflict(t *testing.T) {
	nc, router := setup(t)
	s, err := scheduler.New(discard)
	if err != nil {
		t.Fatal(err)
	}
	started := make(chan struct{})
	release := make(chan struct{})
	if err := s.CronOnStart("sync", "0 3 * * *", func(context.Context) error {
		close(started)
		<-release
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	s.Start()
	t.Cleanup(s.Stop)
	t.Cleanup(func() { close(release) }) // runs before s.Stop
	if err := Serve(nc, "marketd", s, discard); err != nil {
		t.Fatal(err)
	}
	<-started

	if w := do(t, router, http.MethodPost, "/api/v1/system/jobs/marketd/sync/run"); w.Code != http.StatusConflict {
		t.Errorf("status = %d, want 409 (body %s)", w.Code, w.Body)
	}
}
