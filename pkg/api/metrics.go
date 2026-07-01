package api

import (
	"fmt"
	"net/http"
	"sort"
	"strings"
)

func (s *Server) handleMetrics(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}

	stats := s.database.Stats()
	storage := s.database.StorageStats()
	mem := s.database.MemTableStats()

	w.Header().Set("Content-Type", "text/plain; version=0.0.4; charset=utf-8")
	fmt.Fprintln(w, "# HELP eegdb_studies_total Number of studies in the catalog.")
	fmt.Fprintln(w, "# TYPE eegdb_studies_total gauge")
	fmt.Fprintf(w, "eegdb_studies_total %d\n", asInt(stats["studies"]))

	fmt.Fprintln(w, "# HELP eegdb_memtable_studies Number of studies with active memtables.")
	fmt.Fprintln(w, "# TYPE eegdb_memtable_studies gauge")
	fmt.Fprintf(w, "eegdb_memtable_studies %d\n", asInt(mem["study_count"]))

	fmt.Fprintln(w, "# HELP eegdb_memtable_bytes Active memtable bytes by study.")
	fmt.Fprintln(w, "# TYPE eegdb_memtable_bytes gauge")
	if sizes, ok := mem["sizes"].(map[string]int64); ok {
		ids := make([]string, 0, len(sizes))
		for id := range sizes {
			ids = append(ids, id)
		}
		sort.Strings(ids)
		for _, id := range ids {
			fmt.Fprintf(w, "eegdb_memtable_bytes{study_id=\"%s\"} %d\n", escapeLabel(id), sizes[id])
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

	fmt.Fprintln(w, "# HELP eegdb_sstables_referenced_total Active SSTable references in metadata.")
	fmt.Fprintln(w, "# TYPE eegdb_sstables_referenced_total gauge")
	fmt.Fprintf(w, "eegdb_sstables_referenced_total %d\n", asInt(storage["referenced_sstables"]))

	fmt.Fprintln(w, "# HELP eegdb_sstable_referenced_bytes Total DataSize bytes recorded for active SSTable references.")
	fmt.Fprintln(w, "# TYPE eegdb_sstable_referenced_bytes gauge")
	fmt.Fprintf(w, "eegdb_sstable_referenced_bytes %d\n", asInt64(storage["referenced_bytes"]))

	fmt.Fprintln(w, "# HELP eegdb_sstables_remote_only_total Active SSTable references with a remote_key.")
	fmt.Fprintln(w, "# TYPE eegdb_sstables_remote_only_total gauge")
	fmt.Fprintf(w, "eegdb_sstables_remote_only_total %d\n", asInt(storage["remote_only_sstables"]))

	fmt.Fprintln(w, "# HELP eegdb_sstables_tombstoned_total Tombstoned SSTable references in metadata.")
	fmt.Fprintln(w, "# TYPE eegdb_sstables_tombstoned_total gauge")
	fmt.Fprintf(w, "eegdb_sstables_tombstoned_total %d\n", asInt(storage["tombstoned_sstables"]))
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
