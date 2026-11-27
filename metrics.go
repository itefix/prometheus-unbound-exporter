package main

import (
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
)

type stat struct{ key, value string }

type metric struct{ name, kind, help string }

// serverMetrics maps the keys reported both as "total.<key>" and
// "thread<N>.<key>".
var serverMetrics = []struct {
	keys       []string // first key present wins
	total      string
	thread     string
	kind, help string
}{
	{[]string{"num.queries"}, "queries_total", "thread_queries_total", "counter", "Total number of queries"},
	{[]string{"num.queries_ip_ratelimited"}, "queries_ip_ratelimited_total", "thread_queries_ip_ratelimited_total", "counter", "Total number of IP rate limited queries"},
	{[]string{"num.cachehits"}, "cache_hits_total", "thread_cache_hits_total", "counter", "Total number of cache hits"},
	{[]string{"num.cachemiss"}, "cache_miss_total", "thread_cache_miss_total", "counter", "Total number of cache misses"},
	{[]string{"num.prefetch"}, "prefetch_total", "thread_prefetch_total", "counter", "Total number of prefetches"},
	// Newer Unbound releases report num.expired instead of num.zero_ttl.
	{[]string{"num.zero_ttl", "num.expired"}, "zero_ttl_total", "thread_zero_ttl_total", "counter", "Total number of zero TTL (expired) responses"},
	{[]string{"num.recursivereplies"}, "recursive_replies_total", "thread_recursive_replies_total", "counter", "Total number of recursive replies"},
	{[]string{"requestlist.avg"}, "request_list_avg", "thread_request_list_avg", "gauge", "Average number of requests in the request list"},
	{[]string{"requestlist.max"}, "request_list_max", "thread_request_list_max", "gauge", "Maximum number of requests in the request list"},
	{[]string{"requestlist.overwritten"}, "request_list_overwritten_total", "thread_request_list_overwritten_total", "counter", "Total number of overwritten requests"},
	{[]string{"requestlist.exceeded"}, "request_list_exceeded_total", "thread_request_list_exceeded_total", "counter", "Total number of exceeded requests"},
	{[]string{"requestlist.current.all"}, "request_list_current", "thread_request_list_current_all", "gauge", "Current number of requests in the request list"},
	{[]string{"requestlist.current.user"}, "request_list_current_user", "thread_request_list_current_user", "gauge", "Current number of user requests in the request list"},
	{[]string{"recursion.time.avg"}, "recursion_time_avg_seconds", "thread_recursion_time_avg_seconds", "gauge", "Average recursion time in seconds"},
	{[]string{"recursion.time.median"}, "recursion_time_median_seconds", "thread_recursion_time_median_seconds", "gauge", "Median recursion time in seconds"},
	{[]string{"tcpusage"}, "tcp_usage", "thread_tcp_usage", "gauge", "TCP usage"},
}

var singleMetrics = []struct {
	key string
	metric
}{
	{"time.up", metric{"uptime_seconds", "gauge", "Unbound uptime in seconds"}},
	{"mem.cache.rrset", metric{"memory_cache_rrset_bytes", "gauge", "Memory used by RRset cache"}},
	{"mem.cache.message", metric{"memory_cache_message_bytes", "gauge", "Memory used by message cache"}},
	{"mem.mod.iterator", metric{"memory_module_iterator_bytes", "gauge", "Memory used by iterator module"}},
	{"mem.mod.validator", metric{"memory_module_validator_bytes", "gauge", "Memory used by validator module"}},
	{"mem.streamwait", metric{"memory_streamwait_bytes", "gauge", "Memory used by stream wait structures"}},
}

// labelledMetrics are only reported with "extended-statistics: yes".
var labelledMetrics = []struct {
	prefix, label string
	metric
}{
	{"num.query.type.", "type", metric{"queries_by_type_total", "counter", "Total queries by type"}},
	{"num.query.class.", "class", metric{"queries_by_class_total", "counter", "Total queries by class"}},
	{"num.answer.rcode.", "rcode", metric{"answers_by_rcode_total", "counter", "Total answers by rcode"}},
}

// parseStats reads "key=value" lines, dropping anything non-numeric.
func parseStats(reply string) []stat {
	var stats []stat
	for _, line := range strings.Split(reply, "\n") {
		key, value, ok := strings.Cut(strings.TrimSpace(line), "=")
		if !ok {
			continue
		}
		if _, err := strconv.ParseFloat(value, 64); err != nil {
			continue
		}
		stats = append(stats, stat{key, value})
	}
	return stats
}

type exposition struct {
	strings.Builder
	prefix string
}

func (e *exposition) header(m metric) {
	fmt.Fprintf(e, "# HELP %s_%s %s\n# TYPE %s_%s %s\n", e.prefix, m.name, m.help, e.prefix, m.name, m.kind)
}

func (e *exposition) sample(name, label, labelValue, value string) {
	fmt.Fprintf(e, "%s_%s", e.prefix, name)
	if label != "" {
		fmt.Fprintf(e, "{%s=\"%s\"}", label, labelEscaper.Replace(labelValue))
	}
	fmt.Fprintf(e, " %s\n", value)
}

var labelEscaper = strings.NewReplacer(`\`, `\\`, `"`, `\"`, "\n", `\n`)

// render converts a stats reply to the Prometheus text format. Each metric
// family gets exactly one HELP and TYPE line.
func render(prefix, reply string) (string, error) {
	stats := parseStats(reply)
	values := make(map[string]string, len(stats))
	threadSet := map[int]bool{}
	for _, s := range stats {
		values[s.key] = s.value
		if head, _, ok := strings.Cut(s.key, "."); ok && strings.HasPrefix(head, "thread") {
			if n, err := strconv.Atoi(strings.TrimPrefix(head, "thread")); err == nil {
				threadSet[n] = true
			}
		}
	}
	if _, ok := values["total.num.queries"]; !ok {
		return "", errors.New("reply contains no Unbound statistics")
	}
	threads := make([]int, 0, len(threadSet))
	for n := range threadSet {
		threads = append(threads, n)
	}
	sort.Ints(threads)

	lookup := func(scope string, keys []string) (string, bool) {
		for _, k := range keys {
			if v, ok := values[scope+"."+k]; ok {
				return v, true
			}
		}
		return "", false
	}

	e := &exposition{prefix: prefix}
	for _, m := range singleMetrics {
		if v, ok := values[m.key]; ok {
			e.header(m.metric)
			e.sample(m.name, "", "", v)
		}
	}
	for _, m := range serverMetrics {
		if v, ok := lookup("total", m.keys); ok {
			e.header(metric{m.total, m.kind, m.help})
			e.sample(m.total, "", "", v)
		}
		first := true
		for _, n := range threads {
			v, ok := lookup("thread"+strconv.Itoa(n), m.keys)
			if !ok {
				continue
			}
			if first {
				e.header(metric{m.thread, m.kind, m.help + " per thread"})
				first = false
			}
			e.sample(m.thread, "thread", strconv.Itoa(n), v)
		}
	}
	for _, m := range labelledMetrics {
		first := true
		for _, s := range stats {
			labelValue, ok := strings.CutPrefix(s.key, m.prefix)
			if !ok {
				continue
			}
			if first {
				e.header(m.metric)
				first = false
			}
			e.sample(m.name, m.label, labelValue, s.value)
		}
	}
	writeHistogram(e, stats, values)
	return e.String(), nil
}

// writeHistogram turns Unbound's per-bucket recursion time counts, keyed
// "histogram.<sec>.<usec>.to.<sec>.<usec>", into a cumulative histogram.
func writeHistogram(e *exposition, stats []stat, values map[string]string) {
	type bucket struct{ le, count float64 }
	var buckets []bucket
	for _, s := range stats {
		bounds, ok := strings.CutPrefix(s.key, "histogram.")
		if !ok {
			continue
		}
		_, upper, ok := strings.Cut(bounds, ".to.")
		if !ok {
			continue
		}
		le, err1 := strconv.ParseFloat(upper, 64)
		count, err2 := strconv.ParseFloat(s.value, 64)
		if err1 != nil || err2 != nil {
			continue
		}
		buckets = append(buckets, bucket{le, count})
	}
	if len(buckets) == 0 {
		return
	}
	sort.Slice(buckets, func(i, j int) bool { return buckets[i].le < buckets[j].le })

	const name = "query_duration_seconds"
	format := func(f float64) string { return strconv.FormatFloat(f, 'f', -1, 64) }
	e.header(metric{name, "histogram", "Recursion time histogram"})
	total := 0.0
	for _, b := range buckets {
		total += b.count
		e.sample(name+"_bucket", "le", format(b.le), format(total))
	}
	e.sample(name+"_bucket", "le", "+Inf", format(total))
	// Unbound reports only the average, so the sum is derived from it.
	avg, _ := strconv.ParseFloat(values["total.recursion.time.avg"], 64)
	replies, _ := strconv.ParseFloat(values["total.num.recursivereplies"], 64)
	e.sample(name+"_sum", "", "", format(avg*replies))
	e.sample(name+"_count", "", "", format(total))
}
