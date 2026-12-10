package webhook

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestCapture(t *testing.T) {
	var output bytes.Buffer
	recorder := New(&output)
	mux := http.NewServeMux()
	mux.Handle("/hook", recorder)
	mux.Handle("/hook/", recorder)
	server := httptest.NewServer(mux)
	defer server.Close()

	methods := []string{http.MethodGet, http.MethodPost, http.MethodPut, http.MethodDelete}
	for i, method := range methods {
		input := "{\"event\":\"fixture\"}"
		req, err := http.NewRequest(method, server.URL+"/hook/event?item=one&item=two", strings.NewReader(input))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Add("X-Test", "one")
		req.Header.Add("X-Test", "two")
		res, err := server.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		var acknowledgment struct{ ID uint64 }
		err = json.NewDecoder(res.Body).Decode(&acknowledgment)
		res.Body.Close()
		wantID := uint64(i + 1)
		if err != nil || res.StatusCode != http.StatusOK || acknowledgment.ID != wantID {
			t.Fatalf("response HTTP %d ID %d: %v", res.StatusCode, acknowledgment.ID, err)
		}
		request, ok := recorder.Get(wantID)
		if !ok || request.Method != method || request.Path != "/hook/event" || request.Status != http.StatusOK ||
			request.Body != input || request.Timestamp.IsZero() || request.Timestamp.Location() != time.UTC ||
			len(request.Headers.Values("X-Test")) != 2 || len(request.Query["item"]) != 2 {
			t.Fatalf("unexpected capture: %+v", request)
		}
	}
	if entries := recorder.List(); len(entries) != len(methods) || entries[0].Method != http.MethodDelete {
		t.Errorf("unexpected capture list: %+v", entries)
	}
	lines := strings.Split(strings.TrimSpace(output.String()), "\n")
	if len(lines) != len(methods) {
		t.Fatalf("captured %d log lines", len(lines))
	}
	for _, line := range lines {
		if !json.Valid([]byte(line)) {
			t.Errorf("capture log is not JSON: %q", line)
		}
	}
}

func TestRingEvictsOldCaptures(t *testing.T) {
	recorder := New(nil)
	for range Capacity + 2 {
		req := httptest.NewRequest(http.MethodPost, "/hook?value=original", nil)
		recorder.ServeHTTP(httptest.NewRecorder(), req)
	}
	list := recorder.List()
	if len(list) != Capacity || list[0].ID != Capacity+2 || list[len(list)-1].ID != 3 {
		t.Fatalf("unexpected ring size or order: %d entries", len(list))
	}
	if _, ok := recorder.Get(2); ok {
		t.Fatal("evicted capture was still returned")
	}
	capture, _ := recorder.Get(3)
	capture.Query["value"][0] = "changed"
	capture.Headers.Set("Host", "changed")
	original, _ := recorder.Get(3)
	if original.Query.Get("value") != "original" || original.Headers.Get("Host") == "changed" {
		t.Fatal("changing a returned capture mutated the ring")
	}
}

func TestCaptureLimitsAndBinaryPayload(t *testing.T) {
	recorder := New(nil)
	oversized := httptest.NewRecorder()
	recorder.ServeHTTP(oversized, httptest.NewRequest(http.MethodPut, "/hook", strings.NewReader(strings.Repeat("a", MaxBodyBytes+1))))
	truncated, ok := recorder.Get(1)
	if oversized.Code != http.StatusRequestEntityTooLarge || !ok || !truncated.Truncated || truncated.Size != MaxBodyBytes {
		t.Fatalf("body limit not enforced: HTTP %d, size %d", oversized.Code, truncated.Size)
	}

	recorder.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodPost, "/hook", bytes.NewReader([]byte{0x00, 0xff})))
	binary, ok := recorder.Get(2)
	if !ok || binary.Body != "AP8=" || binary.BodyEncoding != "base64" || binary.Size != 2 {
		t.Fatalf("unexpected binary capture: %+v", binary)
	}

	response := httptest.NewRecorder()
	recorder.ServeHTTP(response, httptest.NewRequest(http.MethodPatch, "/hook", nil))
	if response.Code != http.StatusMethodNotAllowed || response.Header().Get("Allow") == "" || len(recorder.List()) != 2 {
		t.Errorf("unsupported method returned HTTP %d or was captured", response.Code)
	}
}
