package workbench

import (
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"strconv"

	"envdesk/internal/env"
	"envdesk/internal/webhook"
)

type directoryRequest struct {
	Directory     string `json:"directory"`
	IncludeValues bool   `json:"includeValues"`
}

func Register(mux *http.ServeMux, directory string, recorder *webhook.Recorder) {
	registerAssets(mux)
	mux.HandleFunc("GET /api/config", func(w http.ResponseWriter, _ *http.Request) {
		respond(w, http.StatusOK, map[string]string{"directory": directory})
	})
	mux.HandleFunc("GET /api/browse", handleBrowse(directory))
	mux.HandleFunc("POST /api/audit", func(w http.ResponseWriter, r *http.Request) {
		input, err := readDirectory(w, r, directory)
		if err != nil {
			problem(w, http.StatusBadRequest, err)
			return
		}
		report, err := env.Audit(input.Directory, input.IncludeValues)
		if err != nil {
			problem(w, http.StatusBadRequest, err)
			return
		}
		respond(w, http.StatusOK, report)
	})
	mux.HandleFunc("POST /api/sync", func(w http.ResponseWriter, r *http.Request) {
		input, err := readDirectory(w, r, directory)
		if err != nil {
			problem(w, http.StatusBadRequest, err)
			return
		}
		path, err := env.Sync(input.Directory)
		if err != nil {
			problem(w, http.StatusBadRequest, err)
			return
		}
		respond(w, http.StatusOK, map[string]string{"path": path})
	})
	mux.HandleFunc("GET /api/requests", func(w http.ResponseWriter, _ *http.Request) {
		respond(w, http.StatusOK, recorder.List())
	})
	mux.HandleFunc("GET /api/requests/{id}", func(w http.ResponseWriter, r *http.Request) {
		id, err := strconv.ParseUint(r.PathValue("id"), 10, 64)
		if err != nil {
			problem(w, http.StatusBadRequest, errors.New("invalid capture ID"))
			return
		}
		capture, ok := recorder.Get(id)
		if !ok {
			problem(w, http.StatusNotFound, errors.New("capture is no longer available"))
			return
		}
		respond(w, http.StatusOK, capture)
	})
}

func readDirectory(w http.ResponseWriter, r *http.Request, fallback string) (directoryRequest, error) {
	var input directoryRequest
	if mediaType, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type")); mediaType != "application/json" {
		return input, errors.New("expected application/json")
	}
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&input); err != nil {
		return input, err
	}
	if err := decoder.Decode(new(json.RawMessage)); err != io.EOF {
		return input, errors.New("expected one JSON object")
	}
	if input.Directory == "" {
		input.Directory = fallback
	}
	return input, nil
}

func problem(w http.ResponseWriter, status int, err error) {
	respond(w, status, map[string]string{"error": err.Error()})
}

func respond(w http.ResponseWriter, status int, data any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(data)
}
