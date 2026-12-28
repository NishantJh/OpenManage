package main

import (
	"encoding/json"
	"net/http"
	"sync"
)

// streamJSON answers one JSON object per line, sent as each thing happens, so a slow
// diagnostic can show what it is doing. The client treats a stream without a "done" line
// as cut off. Safe to call from several goroutines.
func streamJSON(w http.ResponseWriter) func(any) {
	w.Header().Set("Content-Type", "application/x-ndjson")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Accel-Buffering", "no")
	var mu sync.Mutex
	enc := json.NewEncoder(w)
	flush := http.NewResponseController(w)
	return func(v any) {
		mu.Lock()
		defer mu.Unlock()
		// A reader that left cancels the request context; there is nobody to tell.
		_ = enc.Encode(normalizeJSON(v))
		_ = flush.Flush()
	}
}
