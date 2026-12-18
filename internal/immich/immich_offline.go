package immich

import (
	"context"
	"net/url"
	"sync"
	"time"

	"charm.land/log/v2"
)

const pingTimeout = 5 * time.Second

// offline holds when each Immich host went offline.
var offline = struct {
	mu    sync.Mutex
	since map[string]time.Time
}{since: make(map[string]time.Time)}

func offlineKey(rawURL string) string {
	u, err := url.Parse(rawURL)
	if err != nil || u.Host == "" {
		return rawURL
	}
	return u.Host
}

// MarkOffline returns when the current outage started and whether this call started it.
func MarkOffline(immichURL string, now time.Time) (time.Time, bool) {
	offline.mu.Lock()
	defer offline.mu.Unlock()

	key := offlineKey(immichURL)
	if since, ok := offline.since[key]; ok {
		return since, false
	}

	offline.since[key] = now
	return now, true
}

// ReportOffline marks immichURL offline, logs once per outage and returns when the outage started.
func ReportOffline(immichURL string, now time.Time, err error) time.Time {
	since, started := MarkOffline(immichURL, now)
	if started {
		log.Warn("Immich is offline", "err", err)
	}
	return since
}

// confirmOffline marks the host of apiURL offline if Immich does not answer its ping.
func confirmOffline(ctx context.Context, apiURL string, err error) {
	if IsMarkedOffline(apiURL) {
		return
	}

	pingCtx, cancel := context.WithTimeout(ctx, pingTimeout)
	defer cancel()

	if !IsOnline(pingCtx, apiURL) {
		ReportOffline(apiURL, time.Now(), err)
	}
}

// ReportOnline ends the outage of immichURL and logs it once.
func ReportOnline(immichURL string) {
	if since, ok := MarkOnline(immichURL); ok {
		log.Warn("Immich is back online", "offline_for", time.Since(since).Round(time.Second))
	}
}

// MarkOnline ends the current outage and returns when it started, if there was one.
func MarkOnline(immichURL string) (time.Time, bool) {
	offline.mu.Lock()
	defer offline.mu.Unlock()

	key := offlineKey(immichURL)
	since, ok := offline.since[key]
	if ok {
		delete(offline.since, key)
	}
	return since, ok
}

// IsMarkedOffline reports whether rawURL belongs to an Immich host marked offline.
func IsMarkedOffline(rawURL string) bool {
	offline.mu.Lock()
	defer offline.mu.Unlock()

	_, ok := offline.since[offlineKey(rawURL)]
	return ok
}

// apiAttempts returns one attempt while the Immich host is known to be offline.
func apiAttempts(apiURL string) int {
	if IsMarkedOffline(apiURL) {
		return 1
	}
	return maxAPIRetries
}

// logRequestError logs at debug level while the Immich host is known to be offline.
func logRequestError(rawURL string, msg any, keyvals ...any) {
	if IsMarkedOffline(rawURL) {
		log.Debug(msg, keyvals...)
		return
	}
	log.Error(msg, keyvals...)
}
