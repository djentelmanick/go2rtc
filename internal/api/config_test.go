package api

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/AlexxIT/go2rtc/internal/app"
	"github.com/stretchr/testify/require"
	"go.yaml.in/yaml/v3"
)

func TestConfigRejectsInvalidONVIFWithoutWriting(t *testing.T) {
	oldPath := app.ConfigPath
	app.ConfigPath = filepath.Join(t.TempDir(), "go2rtc.yaml")
	t.Cleanup(func() { app.ConfigPath = oldPath })
	const original = "onvif:\n  name: Original\n"

	for _, method := range []string{http.MethodPost, http.MethodPatch} {
		t.Run(method, func(t *testing.T) {
			require.NoError(t, os.WriteFile(app.ConfigPath, []byte(original), 0600))
			for _, body := range []string{
				"onvif: wrong\n",
				"onvif:\n  model: [camera]\n",
				"onvif:\n  onvif_version: '20.13'\n",
				"onvif:\n  onvif_version: 20.06\n",
				`onvif: {manufacturer: "Camera\x01"}`,
				`onvif: {manufacturer: !!binary /w==}`,
				"onvif: {name: Valid}\n---\nonvif: {name: Other}\n",
				"onvif: {routes: [front]}",
				"onvif: {routes: {front/side: {profiles: [entrance]}}}",
				"onvif: {routes: {front: {profiles: []}}}",
				"onvif: {routes: {front: {profiles: [entrance, entrance]}}}",
				"onvif: {routes: {front: {profiles: [42]}}}",
				"onvif: {routes: {front: {profiles: [entrance], onvif_version: '20.13'}}}",
				"onvif: {routes: {front: {profiles: [entrance], use_global_identification: 'false'}}}",
				"onvif: {routes: {front: {profiles: [entrance], use_global_identification: null}}}",
			} {
				r := httptest.NewRequest(method, "/api/config", strings.NewReader(body))
				w := httptest.NewRecorder()
				configHandler(w, r)
				require.Equal(t, http.StatusBadRequest, w.Code, body)
				data, err := os.ReadFile(app.ConfigPath)
				require.NoError(t, err)
				require.Equal(t, original, string(data))
			}
		})
	}
}

func TestConfigPatchUpdatesONVIFFields(t *testing.T) {
	oldPath := app.ConfigPath
	app.ConfigPath = filepath.Join(t.TempDir(), "go2rtc.yaml")
	t.Cleanup(func() { app.ConfigPath = oldPath })
	require.NoError(t, os.WriteFile(app.ConfigPath, []byte("onvif:\n  name: Original\n  location: Lobby\n"), 0600))

	body := "onvif:\n  name: Entrance\n  onvif_version: '20.10'\n"
	r := httptest.NewRequest(http.MethodPatch, "/api/config", strings.NewReader(body))
	w := httptest.NewRecorder()
	configHandler(w, r)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	data, err := os.ReadFile(app.ConfigPath)
	require.NoError(t, err)
	var config map[string]map[string]string
	require.NoError(t, yaml.Unmarshal(data, &config))
	require.Equal(t, map[string]string{"name": "Entrance", "location": "Lobby", "onvif_version": "20.10"}, config["onvif"])
}

func TestConfigRejectsCrossOriginWrites(t *testing.T) {
	oldPath := app.ConfigPath
	app.ConfigPath = filepath.Join(t.TempDir(), "go2rtc.yaml")
	t.Cleanup(func() { app.ConfigPath = oldPath })

	r := httptest.NewRequest(http.MethodPost, "http://go2rtc.test/api/config", strings.NewReader("onvif: {name: Camera}"))
	r.Header.Set("Origin", "https://other.example")
	r.Header.Set("Sec-Fetch-Site", "cross-site")
	w := httptest.NewRecorder()
	configHandler(w, r)
	require.Equal(t, http.StatusForbidden, w.Code)
	_, err := os.Stat(app.ConfigPath)
	require.ErrorIs(t, err, os.ErrNotExist)
}
