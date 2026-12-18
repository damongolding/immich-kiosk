package immich

import (
	"bytes"
	"errors"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"charm.land/log/v2"
)

func TestMarkOffline(t *testing.T) {
	const immichURL = "http://immich-mark-offline.test:2283"
	t.Cleanup(func() { MarkOnline(immichURL) })

	start := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)

	since, started := MarkOffline(immichURL, start)
	if !started || !since.Equal(start) {
		t.Fatalf("first MarkOffline = (%v, %v), want (%v, true)", since, started, start)
	}

	since, started = MarkOffline(immichURL, start.Add(time.Minute))
	if started || !since.Equal(start) {
		t.Errorf("second MarkOffline = (%v, %v), want (%v, false)", since, started, start)
	}

	if !IsMarkedOffline(immichURL + "/api/search/random?kiosk=1") {
		t.Error("API URL on the same host is not marked offline")
	}
	if IsMarkedOffline("http://other-immich.test:2283/api/search/random") {
		t.Error("API URL on another host is marked offline")
	}

	since, wasOffline := MarkOnline(immichURL)
	if !wasOffline || !since.Equal(start) {
		t.Errorf("MarkOnline = (%v, %v), want (%v, true)", since, wasOffline, start)
	}
	if IsMarkedOffline(immichURL) {
		t.Error("still marked offline after MarkOnline")
	}
	if _, wasOffline = MarkOnline(immichURL); wasOffline {
		t.Error("second MarkOnline reports an outage")
	}
}

func TestLogRequestFailure_QuietWhileOffline(t *testing.T) {
	const immichURL = "http://immich-quiet-logs.test:2283"
	apiURL := immichURL + "/api/search/random"

	var buf bytes.Buffer
	prevLevel := log.GetLevel()
	log.SetOutput(&buf)
	log.SetLevel(log.WarnLevel)
	t.Cleanup(func() {
		log.SetOutput(os.Stderr)
		log.SetLevel(prevLevel)
		MarkOnline(immichURL)
	})

	err := errors.New("connection refused")

	logRequestFailure(0, apiURL, http.MethodPost, err)
	if !strings.Contains(buf.String(), "Request failed") {
		t.Fatalf("failure not logged while online; got %q", buf.String())
	}

	buf.Reset()
	MarkOffline(immichURL, time.Now())
	logRequestFailure(0, apiURL, http.MethodPost, err)
	if buf.Len() != 0 {
		t.Errorf("failure logged above debug while offline; got %q", buf.String())
	}
}

func TestImmichAPICall_SuccessEndsOutage(t *testing.T) {
	srv := newFakeImmich(t, respondJSON(http.StatusOK, `{"ok":true}`))
	a := newTestAsset(t, testConfig(srv.URL))

	var buf bytes.Buffer
	prevLevel := log.GetLevel()
	log.SetOutput(&buf)
	log.SetLevel(log.WarnLevel)
	t.Cleanup(func() {
		log.SetOutput(os.Stderr)
		log.SetLevel(prevLevel)
	})

	MarkOffline(srv.URL, time.Now())

	for range 2 {
		if _, _, _, err := a.immichAPICall(t.Context(), http.MethodGet, srv.URL+"/api/x", nil); err != nil {
			t.Fatalf("immichAPICall() error = %v", err)
		}
	}

	if IsMarkedOffline(srv.URL) {
		t.Error("still marked offline after Immich answered")
	}
	if n := strings.Count(buf.String(), "Immich is back online"); n != 1 {
		t.Errorf("back online logged %d times, want 1; log:\n%s", n, buf.String())
	}
}
