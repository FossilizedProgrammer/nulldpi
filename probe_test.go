package main

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestProbeAcceptsHealthyPage(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(make([]byte, 200000))
	}))
	defer srv.Close()

	client := &http.Client{Transport: &http.Transport{}, Timeout: 2 * time.Second}
	res := probeURL(client, srv.URL, 2*time.Second)
	if !res.OK {
		t.Fatalf("healthy page reported as failure: %s", res.Err)
	}
}

func TestProbeAcceptsSmallPage(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("<html>ok</html>"))
	}))
	defer srv.Close()

	client := &http.Client{Transport: &http.Transport{}, Timeout: 2 * time.Second}
	if res := probeURL(client, srv.URL, 2*time.Second); !res.OK {
		t.Fatalf("small page reported as failure: %s", res.Err)
	}
}

// TestProbeDetectsStall reproduces the browser symptom: headers and a first
// burst arrive, then the connection freezes. A status-only probe would call
// this a success.
func TestProbeDetectsStall(t *testing.T) {
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Length", "100000")
		_, _ = w.Write(make([]byte, 1024))
		w.(http.Flusher).Flush()
		select {
		case <-r.Context().Done():
		case <-release:
		}
	}))
	defer srv.Close()
	defer close(release)

	client := &http.Client{Transport: &http.Transport{}, Timeout: 400 * time.Millisecond}
	res := probeURL(client, srv.URL, 400*time.Millisecond)
	if res.OK {
		t.Fatalf("stalled response was reported as OK")
	}
}

func TestProbeRejectsServerError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write(make([]byte, 8192))
	}))
	defer srv.Close()

	client := &http.Client{Transport: &http.Transport{}, Timeout: 2 * time.Second}
	if res := probeURL(client, srv.URL, 2*time.Second); res.OK {
		t.Fatalf("status 500 was reported as OK")
	}
}
