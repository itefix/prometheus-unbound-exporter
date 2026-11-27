package main

import (
	"bufio"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

const sample = `thread0.num.queries=3
thread1.num.queries=4
thread0.num.expired=1
thread0.requestlist.current.all=2
total.num.queries=7
total.num.expired=1
total.num.recursivereplies=4
total.recursion.time.avg=0.500000
time.up=12.5
mem.cache.rrset=66104
num.query.type.A=5
num.query.type.AAAA=2
num.answer.rcode.NOERROR=7
histogram.000000.000001.to.000000.000002=3
histogram.000000.000000.to.000000.000001=1
`

func TestRender(t *testing.T) {
	got, err := render("unbound", sample)
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range []string{
		"unbound_uptime_seconds 12.5",
		"unbound_queries_total 7",
		"unbound_zero_ttl_total 1",
		`unbound_thread_queries_total{thread="1"} 4`,
		`unbound_thread_zero_ttl_total{thread="0"} 1`,
		`unbound_thread_request_list_current_all{thread="0"} 2`,
		"unbound_memory_cache_rrset_bytes 66104",
		`unbound_queries_by_type_total{type="AAAA"} 2`,
		`unbound_answers_by_rcode_total{rcode="NOERROR"} 7`,
		`unbound_query_duration_seconds_bucket{le="0.000001"} 1`,
		`unbound_query_duration_seconds_bucket{le="0.000002"} 4`,
		`unbound_query_duration_seconds_bucket{le="+Inf"} 4`,
		"unbound_query_duration_seconds_sum 2",
		"unbound_query_duration_seconds_count 4",
	} {
		if !strings.Contains(got, line+"\n") {
			t.Errorf("missing %q in:\n%s", line, got)
		}
	}
	// Prometheus rejects a scrape that repeats HELP for a metric family.
	seen := map[string]bool{}
	for _, line := range strings.Split(got, "\n") {
		if strings.HasPrefix(line, "# HELP ") {
			name := strings.Fields(line)[2]
			if seen[name] {
				t.Errorf("duplicate HELP for %s", name)
			}
			seen[name] = true
		}
	}
}

func TestRenderRejectsGarbage(t *testing.T) {
	if _, err := render("unbound", "HTTP/1.1 400 Bad Request\n"); err == nil {
		t.Fatal("expected an error")
	}
}

// fakeUnbound answers every control command with reply.
func fakeUnbound(t *testing.T, reply string) string {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { listener.Close() })
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			line, _ := bufio.NewReader(conn).ReadString('\n')
			if strings.HasPrefix(line, "UBCT1 ") {
				io.WriteString(conn, reply)
			}
			conn.Close()
		}
	}()
	return listener.Addr().String()
}

func TestHandler(t *testing.T) {
	for _, tc := range []struct {
		reply, path string
		status      int
	}{
		{sample, "/metrics", http.StatusOK},
		{sample, "/health", http.StatusOK},
		{sample, "/", http.StatusOK},
		{sample, "/nope", http.StatusNotFound},
		{"error unknown command\n", "/metrics", http.StatusServiceUnavailable},
		{"error unknown command\n", "/health", http.StatusServiceUnavailable},
		{"", "/metrics", http.StatusServiceUnavailable},
	} {
		cfg := &config{
			client:  &client{network: "tcp", address: fakeUnbound(t, tc.reply)},
			prefix:  "unbound",
			timeout: time.Second,
		}
		rec := httptest.NewRecorder()
		cfg.handler().ServeHTTP(rec, httptest.NewRequest("GET", tc.path, nil))
		if rec.Code != tc.status {
			t.Errorf("%s with reply %.10q: status %d, want %d", tc.path, tc.reply, rec.Code, tc.status)
		}
	}
}

func TestLoadConfig(t *testing.T) {
	load := func(vars map[string]string) (*config, error) {
		return loadConfig(func(k string) string { return vars[k] })
	}
	cfg, err := load(nil)
	if err != nil || cfg.client.address != "127.0.0.1:8953" || cfg.listen != "0.0.0.0:9167" {
		t.Fatalf("unexpected defaults: %+v, %v", cfg, err)
	}
	cfg, err = load(map[string]string{"UNBOUND_HOST": "/run/unbound.ctl"})
	if err != nil || cfg.client.network != "unix" {
		t.Fatalf("socket path not detected: %v", err)
	}
	for _, vars := range []map[string]string{
		{"UNBOUND_CERT": "only-one.pem"},
		{"METRICS_PREFIX": "bad-prefix"},
		{"TIMEOUT": "0"},
	} {
		if _, err := load(vars); err == nil {
			t.Errorf("%v: expected an error", vars)
		}
	}
}
