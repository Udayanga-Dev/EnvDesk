package webhook

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"log"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"sync"
	"time"
	"unicode/utf8"
)

const (
	Capacity     = 100
	MaxBodyBytes = 1 << 20
)

type Summary struct {
	ID        uint64    `json:"id"`
	Timestamp time.Time `json:"timestamp"`
	Method    string    `json:"method"`
	Path      string    `json:"path"`
	Status    int       `json:"status"`
	Size      int       `json:"size"`
	Truncated bool      `json:"truncated"`
}

type Request struct {
	Summary
	URI          string      `json:"uri"`
	Headers      http.Header `json:"headers"`
	Query        url.Values  `json:"query"`
	Body         string      `json:"body"`
	BodyEncoding string      `json:"bodyEncoding,omitempty"`
}

type Recorder struct {
	mu       sync.RWMutex
	requests []Request
	sequence uint64
	logger   *log.Logger
}

func New(output io.Writer) *Recorder {
	if output == nil {
		output = io.Discard
	}
	return &Recorder{
		requests: make([]Request, Capacity),
		logger:   log.New(output, "", 0),
	}
}

func (rec *Recorder) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet, http.MethodPost, http.MethodPut, http.MethodDelete:
	default:
		w.Header().Set("Allow", "GET, POST, PUT, DELETE")
		http.Error(w, "unsupported webhook method", http.StatusMethodNotAllowed)
		return
	}

	capture := Request{
		Summary: Summary{Timestamp: time.Now().UTC(), Method: r.Method, Path: r.URL.Path, Status: http.StatusOK},
		URI:     r.RequestURI,
		Headers: r.Header.Clone(),
		Query:   r.URL.Query(),
	}
	if r.Host != "" {
		capture.Headers.Set("Host", r.Host)
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, MaxBodyBytes))
	var limitError *http.MaxBytesError
	switch {
	case errors.As(err, &limitError):
		capture.Status = http.StatusRequestEntityTooLarge
		capture.Truncated = true
	case err != nil:
		capture.Status = http.StatusBadRequest
		capture.Truncated = true
	}
	capture.Size = len(body)
	capture.Body = string(body)
	if !utf8.Valid(body) {
		capture.Body = base64.StdEncoding.EncodeToString(body)
		capture.BodyEncoding = "base64"
	}
	capture.ID = rec.push(capture)
	if entry, err := json.Marshal(capture); err == nil {
		rec.logger.Print(string(entry))
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(capture.Status)
	_ = json.NewEncoder(w).Encode(struct {
		ID     uint64 `json:"id"`
		Status int    `json:"status"`
	}{capture.ID, capture.Status})
}

func (rec *Recorder) push(capture Request) uint64 {
	rec.mu.Lock()
	defer rec.mu.Unlock()
	rec.sequence++
	capture.ID = rec.sequence
	rec.requests[(rec.sequence-1)%uint64(len(rec.requests))] = capture
	return capture.ID
}

func (rec *Recorder) List() []Summary {
	rec.mu.RLock()
	defer rec.mu.RUnlock()
	total := min(rec.sequence, uint64(len(rec.requests)))
	summaries := make([]Summary, 0, total)
	for offset := uint64(0); offset < total; offset++ {
		entry := rec.requests[(rec.sequence-1-offset)%uint64(len(rec.requests))]
		summaries = append(summaries, entry.Summary)
	}
	return summaries
}

func (rec *Recorder) Get(id uint64) (Request, bool) {
	rec.mu.RLock()
	defer rec.mu.RUnlock()
	if id == 0 || id > rec.sequence || rec.sequence-id >= uint64(len(rec.requests)) {
		return Request{}, false
	}
	capture := rec.requests[(id-1)%uint64(len(rec.requests))]
	capture.Headers = capture.Headers.Clone()
	capture.Query = maps.Clone(capture.Query)
	for key, values := range capture.Query {
		capture.Query[key] = slices.Clone(values)
	}
	return capture, true
}
