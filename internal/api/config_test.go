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
				`onvif: {devices: {camera: {listen: ':20001', channels: [missing]}}}`,
				"onvif: {name: Valid}\n---\nonvif: {name: Other}\n",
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

func TestConfigValidatesONVIFDevices(t *testing.T) {
	const valid = `streams: {entrance: 'rtsp://camera/live', parking: 'rtsp://other/live'}
onvif:
  serial_number: gateway
  devices:
    entrance:
      listen: ':20001'
      channels: [entrance]
      identification: {serial_number: gateway-entrance, onvif_version: '20.06'}
    parking:
      listen: ':20002'
      channels: [parking]
      use_global_identification: false
      identification: {serial_number: gateway-parking}
`
	require.NoError(t, validateConfig([]byte(valid)))
	for _, listen := range []string{`""`, `":0"`} {
		config := "rtsp: {listen: " + listen + "}\n" + valid
		require.ErrorContains(t, validateConfig([]byte(config)), "require rtsp.listen")
	}
	for _, test := range []struct{ old, replacement, message string }{
		{":20002", "127.0.0.1:20001", "port 20001 already used"},
		{":20002", ":1984", "port 1984 already used"},
		{":20002", ":8554", "port 8554 already used"},
		{":20002", ":65536", "port from 1 to 65535"},
		{"[parking]", "[]", "exactly one"},
		{"[parking]", "[entrance, parking]", "exactly one"},
		{"[parking]", "[missing]", `stream "missing" not found`},
		{"gateway-parking", "gateway-entrance", "serial_number already used"},
		{"gateway-parking", "gateway", "serial_number already used"},
		{"gateway-parking", "'   '", "serial_number must not contain only whitespace"},
		{"use_global_identification: false", "use_global_identification: 'false'", "must be a boolean"},
		{"serial_number: gateway-parking", "device_id: gateway-parking", `unknown identification field "device_id"`},
		{"serial_number: gateway-parking", "ip: '192.0.2.21'", "unknown identification field"},
	} {
		t.Run(test.old+"="+test.replacement, func(t *testing.T) {
			data := strings.Replace(valid, test.old, test.replacement, 1)
			require.ErrorContains(t, validateConfig([]byte(data)), test.message)
		})
	}
}

func TestConfigValidatesStreamProfiles(t *testing.T) {
	const valid = `streams:
  entrance:
    profiles:
      main: rtsp://camera/main
      sub: [rtsp://camera/sub]
onvif:
  devices:
    entrance:
      listen: ':20001'
      channels: [entrance]
`
	require.NoError(t, validateConfig([]byte(valid)))
	for _, test := range []struct{ old, replacement, message string }{
		{"main:", "other:", "must be a mapping with a main profile"},
		{"sub:", "sub/low:", "invalid profile name"},
		{"[rtsp://camera/sub]", "[]", "must be a non-empty source"},
		{"[rtsp://camera/sub]", "[rtsp://camera/sub, 42]", "must be a non-empty source"},
		{"    profiles:", "    url: rtsp://camera/live\n    profiles:", "cannot be combined with url"},
		{"onvif:", "  entrance_sub: rtsp://other/live\nonvif:", "generated stream"},
		{"[entrance]", "[entrance_sub]", `stream "entrance_sub" not found`},
	} {
		data := strings.Replace(valid, test.old, test.replacement, 1)
		require.ErrorContains(t, validateConfig([]byte(data)), test.message)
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
