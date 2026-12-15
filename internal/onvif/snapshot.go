package onvif

import (
	"context"
	"net/http"
	"net/url"
	"time"

	"github.com/AlexxIT/go2rtc/internal/mjpeg"
	"github.com/AlexxIT/go2rtc/internal/streams"
)

const deviceSnapshotPath = "/onvif/snapshot"

// Одновременные запросы с разных портов могут запускать отдельные процессы FFmpeg.
var snapshotSlots = make(chan struct{}, 4)

func (s deviceService) serveSnapshot(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", http.MethodGet)
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if s.auth != nil {
		username, password, ok := r.BasicAuth()
		if !ok || !s.auth.ValidateCredentials(username, password) {
			// Сохраняем написание WWW как в RTSP для совместимости с m.sphere.
			w.Header()["WWW-Authenticate"] = []string{`Basic realm="ONVIF"`}
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
	}

	query, err := url.ParseQuery(r.URL.RawQuery)
	if err != nil || len(query) != 1 || len(query["profile"]) != 1 {
		http.Error(w, "expected one profile", http.StatusBadRequest)
		return
	}
	stream := streams.GetChannelProfile(s.channel, query.Get("profile"))
	if stream == nil {
		http.NotFound(w, r)
		return
	}

	select {
	case snapshotSlots <- struct{}{}:
		defer func() { <-snapshotSlots }()
	default:
		w.Header().Set("Retry-After", "1")
		http.Error(w, "snapshot service busy", http.StatusServiceUnavailable)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	mjpeg.ServeSnapshot(w, r.WithContext(ctx), stream)
}
