package httpapi

import (
	"context"
	"fmt"
	"net/http"
	"runtime"
	"sort"
	"strconv"
	"strings"

	"github.com/eegdb/eegdb/pkg/logging"
)

// handleMetrics godoc
// @Summary      Prometheus metrics
// @Description  Export database, HTTP, query, storage, and Go runtime metrics
// @Tags         system
// @Produce      text/plain
// @Success      200  {string}  string
// @Router       /metrics [get]
func (s *HTTPServer) handleMetrics(w http.ResponseWriter, r *http.Request) {
	databases, err := s.databaseMetricSnapshots(r.Context())
	if err != nil {
		writeServiceError(w, err)
		return
	}

	w.Header().Set("Content-Type", "text/plain; version=0.0.4; charset=utf-8")
	fmt.Fprintln(w, "# HELP eegdb_studies_total Number of studies in the catalog.")
	fmt.Fprintln(w, "# TYPE eegdb_studies_total gauge")
	for _, database := range databases {
		fmt.Fprintf(w, "eegdb_studies_total{database_id=\"%s\"} %d\n",
			escapeLabel(database.id), asInt(database.stats["studies"]))
	}

	fmt.Fprintln(w, "# HELP eegdb_memtable_studies Number of studies with active memtables.")
	fmt.Fprintln(w, "# TYPE eegdb_memtable_studies gauge")
	for _, database := range databases {
		fmt.Fprintf(w, "eegdb_memtable_studies{database_id=\"%s\"} %d\n",
			escapeLabel(database.id), asInt(database.mem["study_count"]))
	}

	fmt.Fprintln(w, "# HELP eegdb_memtable_bytes Active memtable bytes by study.")
	fmt.Fprintln(w, "# TYPE eegdb_memtable_bytes gauge")
	for _, database := range databases {
		if sizes, ok := database.mem["sizes"].(map[string]int64); ok {
			ids := make([]string, 0, len(sizes))
			for id := range sizes {
				ids = append(ids, id)
			}
			sort.Strings(ids)
			for _, id := range ids {
				fmt.Fprintf(w, "eegdb_memtable_bytes{database_id=\"%s\",study_id=\"%s\"} %d\n",
					escapeLabel(database.id), escapeLabel(id), sizes[id])
			}
		}
	}

	fmt.Fprintln(w, "# HELP eegdb_query_max_samples Configured max samples per HTTP query, 0 means unlimited.")
	fmt.Fprintln(w, "# TYPE eegdb_query_max_samples gauge")
	fmt.Fprintf(w, "eegdb_query_max_samples %d\n", s.maxQuerySamples)

	maxConcurrent := 0
	inFlight := 0
	if s.querySem != nil {
		maxConcurrent = cap(s.querySem)
		inFlight = len(s.querySem)
	}
	fmt.Fprintln(w, "# HELP eegdb_query_max_concurrent Configured max concurrent HTTP data queries, 0 means unlimited.")
	fmt.Fprintln(w, "# TYPE eegdb_query_max_concurrent gauge")
	fmt.Fprintf(w, "eegdb_query_max_concurrent %d\n", maxConcurrent)
	fmt.Fprintln(w, "# HELP eegdb_query_inflight Current HTTP data queries in flight.")
	fmt.Fprintln(w, "# TYPE eegdb_query_inflight gauge")
	fmt.Fprintf(w, "eegdb_query_inflight %d\n", inFlight)

	fmt.Fprintln(w, "# HELP eegdb_http_requests_total Total HTTP requests by response status.")
	fmt.Fprintln(w, "# TYPE eegdb_http_requests_total counter")
	s.httpMetrics.mu.RLock()
	statusCodes := make([]int, 0, len(s.httpMetrics.statuses))
	for status := range s.httpMetrics.statuses {
		statusCodes = append(statusCodes, status)
	}
	sort.Ints(statusCodes)
	for _, status := range statusCodes {
		fmt.Fprintf(w, "eegdb_http_requests_total{status=\"%d\"} %d\n", status, s.httpMetrics.statuses[status])
	}
	s.httpMetrics.mu.RUnlock()
	fmt.Fprintln(w, "# HELP eegdb_http_request_duration_seconds_total Total elapsed HTTP request time.")
	fmt.Fprintln(w, "# TYPE eegdb_http_request_duration_seconds_total counter")
	fmt.Fprintf(w, "eegdb_http_request_duration_seconds_total %f\n", float64(s.httpMetrics.durationNS.Load())/1e9)
	fmt.Fprintln(w, "# HELP eegdb_http_response_bytes_total Total HTTP response bytes.")
	fmt.Fprintln(w, "# TYPE eegdb_http_response_bytes_total counter")
	fmt.Fprintf(w, "eegdb_http_response_bytes_total %d\n", s.httpMetrics.bytes.Load())
	fmt.Fprintln(w, "# HELP eegdb_http_requests_inflight Current HTTP requests in flight.")
	fmt.Fprintln(w, "# TYPE eegdb_http_requests_inflight gauge")
	fmt.Fprintf(w, "eegdb_http_requests_inflight %d\n", s.httpMetrics.inflight.Load())
	fmt.Fprintln(w, "# HELP eegdb_http_errors_total Total HTTP 5xx responses.")
	fmt.Fprintln(w, "# TYPE eegdb_http_errors_total counter")
	fmt.Fprintf(w, "eegdb_http_errors_total %d\n", s.httpMetrics.errors.Load())

	opCounts, opDurations := logging.OperationMetrics()
	opNames := make([]string, 0, len(opCounts))
	for name := range opCounts {
		opNames = append(opNames, name)
	}
	sort.Strings(opNames)
	fmt.Fprintln(w, "# HELP eegdb_operations_total Total measured internal operations.")
	fmt.Fprintln(w, "# TYPE eegdb_operations_total counter")
	fmt.Fprintln(w, "# HELP eegdb_operation_duration_seconds_total Total elapsed internal operation time.")
	fmt.Fprintln(w, "# TYPE eegdb_operation_duration_seconds_total counter")
	for _, name := range opNames {
		label := escapeLabel(name)
		fmt.Fprintf(w, "eegdb_operations_total{operation=\"%s\"} %d\n", label, opCounts[name])
		fmt.Fprintf(w, "eegdb_operation_duration_seconds_total{operation=\"%s\"} %f\n", label, opDurations[name].Seconds())
	}

	var runtimeMem runtime.MemStats
	runtime.ReadMemStats(&runtimeMem)
	fmt.Fprintln(w, "# HELP go_goroutines Number of goroutines that currently exist.")
	fmt.Fprintln(w, "# TYPE go_goroutines gauge")
	fmt.Fprintf(w, "go_goroutines %d\n", runtime.NumGoroutine())
	fmt.Fprintln(w, "# HELP go_memstats_alloc_bytes Bytes of allocated heap objects.")
	fmt.Fprintln(w, "# TYPE go_memstats_alloc_bytes gauge")
	fmt.Fprintf(w, "go_memstats_alloc_bytes %d\n", runtimeMem.Alloc)
	fmt.Fprintln(w, "# HELP go_gc_cycles_total Completed garbage collection cycles.")
	fmt.Fprintln(w, "# TYPE go_gc_cycles_total counter")
	fmt.Fprintf(w, "go_gc_cycles_total %s\n", strconv.FormatUint(uint64(runtimeMem.NumGC), 10))

	fmt.Fprintln(w, "# HELP eegdb_sstables_referenced_total Active SSTable references in metadata.")
	fmt.Fprintln(w, "# TYPE eegdb_sstables_referenced_total gauge")
	for _, database := range databases {
		fmt.Fprintf(w, "eegdb_sstables_referenced_total{database_id=\"%s\"} %d\n",
			escapeLabel(database.id), asInt(database.storage["referenced_sstables"]))
	}

	fmt.Fprintln(w, "# HELP eegdb_sstable_referenced_bytes Total DataSize bytes recorded for active SSTable references.")
	fmt.Fprintln(w, "# TYPE eegdb_sstable_referenced_bytes gauge")
	for _, database := range databases {
		fmt.Fprintf(w, "eegdb_sstable_referenced_bytes{database_id=\"%s\"} %d\n",
			escapeLabel(database.id), asInt64(database.storage["referenced_bytes"]))
	}

	fmt.Fprintln(w, "# HELP eegdb_sstables_remote_only_total Active SSTable references with a remote_key.")
	fmt.Fprintln(w, "# TYPE eegdb_sstables_remote_only_total gauge")
	for _, database := range databases {
		fmt.Fprintf(w, "eegdb_sstables_remote_only_total{database_id=\"%s\"} %d\n",
			escapeLabel(database.id), asInt(database.storage["remote_only_sstables"]))
	}

	fmt.Fprintln(w, "# HELP eegdb_sstables_tombstoned_total Tombstoned SSTable references in metadata.")
	fmt.Fprintln(w, "# TYPE eegdb_sstables_tombstoned_total gauge")
	for _, database := range databases {
		fmt.Fprintf(w, "eegdb_sstables_tombstoned_total{database_id=\"%s\"} %d\n",
			escapeLabel(database.id), asInt(database.storage["tombstoned_sstables"]))
	}
}

type databaseMetricSnapshot struct {
	id      string
	stats   map[string]interface{}
	storage map[string]interface{}
	mem     map[string]interface{}
}

func (s *HTTPServer) databaseMetricSnapshots(ctx context.Context) ([]databaseMetricSnapshot, error) {
	names, err := s.serviceResolver.ListDatabases()
	if err != nil {
		return nil, err
	}
	snapshots := make([]databaseMetricSnapshot, 0, len(names))
	for _, name := range names {
		lease, err := s.serviceResolver.AcquireHTTP(name)
		if err != nil {
			return nil, err
		}
		runtime := lease.Services.RuntimeService
		stats, statsErr := runtime.Stats(ctx)
		storage, storageErr := runtime.StorageStats(ctx)
		mem := runtime.MemTableStats()
		lease.Release()
		if statsErr != nil {
			return nil, statsErr
		}
		if storageErr != nil {
			return nil, storageErr
		}
		snapshots = append(snapshots, databaseMetricSnapshot{
			id: name, stats: stats, storage: storage, mem: mem,
		})
	}
	return snapshots, nil
}

func asInt(v interface{}) int {
	switch n := v.(type) {
	case int:
		return n
	case int64:
		return int(n)
	case uint64:
		return int(n)
	default:
		return 0
	}
}

func asInt64(v interface{}) int64 {
	switch n := v.(type) {
	case int:
		return int64(n)
	case int64:
		return n
	case uint64:
		return int64(n)
	default:
		return 0
	}
}

func escapeLabel(s string) string {
	s = strings.ReplaceAll(s, `\`, `\\`)
	s = strings.ReplaceAll(s, "\n", `\n`)
	return strings.ReplaceAll(s, `"`, `\"`)
}
