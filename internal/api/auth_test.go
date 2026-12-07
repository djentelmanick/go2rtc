package api

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestMiddlewareAuth(t *testing.T) {
	ok := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {})

	tests := []struct {
		name       string
		remoteAddr string
		localAuth  bool
		user, pass string
		setAuth    bool
		status     int
	}{
		{"lan without auth", "192.168.1.10:5000", false, "", "", false, http.StatusUnauthorized},
		{"lan wrong password", "192.168.1.10:5000", false, "admin", "wrong", true, http.StatusUnauthorized},
		{"lan password prefix", "192.168.1.10:5000", false, "admin", "secre", true, http.StatusUnauthorized},
		{"lan wrong user", "192.168.1.10:5000", false, "root", "secret", true, http.StatusUnauthorized},
		{"lan valid", "192.168.1.10:5000", false, "admin", "secret", true, http.StatusOK},
		{"loopback skips auth", "127.0.0.1:5000", false, "", "", false, http.StatusOK},
		{"loopback with local_auth", "127.0.0.1:5000", true, "", "", false, http.StatusUnauthorized},
		{"loopback with local_auth valid", "127.0.0.1:5000", true, "admin", "secret", true, http.StatusOK},
	}

	handler := middlewareAuth("admin", "secret", false, ok)
	handlerLocal := middlewareAuth("admin", "secret", true, ok)

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := httptest.NewRequest("GET", "/api/streams", nil)
			r.RemoteAddr = tt.remoteAddr
			if tt.setAuth {
				r.SetBasicAuth(tt.user, tt.pass)
			}
			w := httptest.NewRecorder()
			if tt.localAuth {
				handlerLocal.ServeHTTP(w, r)
			} else {
				handler.ServeHTTP(w, r)
			}
			require.Equal(t, tt.status, w.Code)
		})
	}
}

func TestBasicAuthONVIFPaths(t *testing.T) {
	mux, allowed, paths := http.DefaultServeMux, allowPaths, noAuthPaths
	http.DefaultServeMux = http.NewServeMux()
	allowPaths = []string{"/onvif_device", "/onvif_device/", "/onvif_device_private",
		"/onvif_device/private", "/onvif_device%2fother", "/onvif_device_disabled/private"}
	noAuthPaths = nil
	t.Cleanup(func() {
		http.DefaultServeMux, allowPaths, noAuthPaths = mux, allowed, paths
	})
	ok := func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}
	HandleFuncNoAuth("/onvif_device", ok)
	HandleFuncNoAuth("/onvif_device/", ok)
	HandleFuncNoAuth("/onvif_device_disabled/", ok)
	HandleFunc("/onvif_device_private", ok)
	HandleFunc("/onvif_device/private", ok)
	HandleFunc("/onvif_device%2fother", ok)
	HandleFunc("/onvif_device_disabled/private", ok)
	handler := middlewareAuth("user", "password", true, http.DefaultServeMux)

	for _, tt := range []struct {
		path string
		want int
	}{
		{"/onvif_device", http.StatusNoContent},
		{"/onvif_device/camera1", http.StatusNoContent},
		{"/onvif_device_private", http.StatusUnauthorized},
		{"/onvif_device/private", http.StatusUnauthorized},
		{"/onvif_device%2fother", http.StatusUnauthorized},
		{"/onvif_device_disabled/private", http.StatusUnauthorized},
	} {
		t.Run(tt.path, func(t *testing.T) {
			w := httptest.NewRecorder()
			handler.ServeHTTP(w, httptest.NewRequest(http.MethodPost, tt.path, nil))
			require.Equal(t, tt.want, w.Code)
		})
	}
}
