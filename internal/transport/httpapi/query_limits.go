package httpapi

import (
	"fmt"
	"net/http"
)

func (s *HTTPServer) rejectIfQueryTooLarge(w http.ResponseWriter, sampleCount int) bool {
	if s.maxQuerySamples <= 0 || sampleCount <= s.maxQuerySamples {
		return false
	}
	writeError(w, http.StatusRequestEntityTooLarge,
		fmt.Sprintf("query returned %d samples, exceeding query.max_samples=%d; narrow idx_start/idx_end or use downsample",
			sampleCount, s.maxQuerySamples))
	return true
}

func (s *HTTPServer) rejectIndexWindowTooLarge(w http.ResponseWriter, startIndex, endIndex uint64, channels int) bool {
	if s.maxQuerySamples <= 0 || channels <= 0 || endIndex == ^uint64(0) {
		return false
	}
	if endIndex < startIndex {
		writeError(w, http.StatusBadRequest, "idx_end must be greater than or equal to idx_start")
		return true
	}
	width := endIndex - startIndex
	if width == 0 {
		return false
	}
	if width > uint64(s.maxQuerySamples)/uint64(channels) {
		writeError(w, http.StatusRequestEntityTooLarge,
			fmt.Sprintf("query range requests %d samples, exceeding query.max_samples=%d; narrow idx_start/idx_end or use downsample",
				width*uint64(channels), s.maxQuerySamples))
		return true
	}
	return false
}
