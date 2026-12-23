package streams

import (
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/AlexxIT/go2rtc/internal/app"
	streamsconfig "github.com/AlexxIT/go2rtc/internal/streams/config"
	"github.com/AlexxIT/go2rtc/pkg/yaml"
	"github.com/stretchr/testify/require"
)

func TestStreamProfiles(t *testing.T) {
	const document = `streams:
  entrance:
    profiles:
      main: rtsp://camera/main
      sub: [rtsp://camera/sub]
      night: rtsp://camera/night
  parking: rtsp://other/live
`
	var cfg struct {
		Streams map[string]any
	}
	require.NoError(t, yaml.Unmarshal([]byte(document), &cfg))
	sources, owners, err := streamsconfig.Expand(cfg.Streams)
	require.NoError(t, err)
	previousStreams, previousOwners := streams, profileOwners
	t.Cleanup(func() { streams, profileOwners = previousStreams, previousOwners })
	streams, profileOwners = map[string]*Stream{}, owners
	for name, source := range sources {
		streams[name] = NewStream(source)
	}
	require.Equal(t, []string{"rtsp://camera/main"}, Get("entrance").Sources())
	require.Equal(t, []string{"rtsp://camera/sub"}, Get("entrance_sub").Sources())
	require.Equal(t, map[string][]string{
		"entrance": {"entrance", "entrance_night", "entrance_sub"},
		"parking":  {"parking"},
	}, GetChannels(""))
	require.Empty(t, GetChannels("entrance_sub"))

	require.Equal(t, "/entrance/main", RTSPPath("entrance", "entrance"))
	require.Equal(t, "/entrance/sub", RTSPPath("entrance", "entrance_sub"))
	require.Equal(t, "/entrance/night", RTSPPath("entrance", "entrance_night"))
	require.Equal(t, "/parking", RTSPPath("parking", "parking"))
	require.Same(t, Get("entrance"), GetRTSPStream("entrance/main"))
	require.Same(t, Get("entrance_sub"), GetRTSPStream("entrance/sub"))
	require.Same(t, Get("entrance_night"), GetRTSPStream("entrance/night"))
	require.Same(t, Get("entrance_sub"), GetRTSPStream("entrance_sub"))
	require.Same(t, Get("parking"), GetRTSPStream("parking"))
	require.Nil(t, GetRTSPStream("parking/sub"))
	require.Nil(t, GetRTSPStream("entrance/other"))
	require.Nil(t, GetRTSPStream("entrance_sub/main"))
	require.Nil(t, GetRTSPStream("parking/main"))

	colliding, err := New("entrance/sub")
	require.NoError(t, err)
	require.Equal(t, "/entrance_sub", RTSPPath("entrance", "entrance_sub"))
	require.Same(t, colliding, GetRTSPStream("entrance/sub"))
	Delete("entrance/sub")
	require.Equal(t, "/entrance/sub", RTSPPath("entrance", "entrance_sub"))

	previousPath, previousHandlers := app.ConfigPath, maps.Clone(handlers)
	t.Cleanup(func() { app.ConfigPath, handlers = previousPath, previousHandlers })
	app.ConfigPath = filepath.Join(t.TempDir(), "go2rtc.yaml")
	require.NoError(t, os.WriteFile(app.ConfigPath, []byte(document), 0600))
	HandleFunc("rtsp", nil)
	update := func(method, url string, status int) {
		t.Helper()
		w := httptest.NewRecorder()
		apiStreams(w, httptest.NewRequest(method, url, nil))
		require.Equal(t, status, w.Code, w.Body.String())
	}
	require.ErrorContains(t, storeStream("entrance_sub", nil, false), "requires at least one source")
	update(http.MethodPut, "/api/streams?name=entrance_sub&src=unsupported:test", http.StatusBadRequest)
	update(http.MethodPut, "/api/streams?name=entrance_sub&src=rtsp://camera/new-sub", http.StatusOK)
	require.Equal(t, []string{"rtsp://camera/new-sub"}, Get("entrance_sub").Sources())
	updated, err := os.ReadFile(app.ConfigPath)
	require.NoError(t, err)
	require.NoError(t, yaml.Unmarshal(updated, &cfg))
	sources, _, err = streamsconfig.Expand(cfg.Streams)
	require.NoError(t, err)
	require.Equal(t, []any{"rtsp://camera/new-sub"}, sources["entrance_sub"])
	require.Equal(t, []string{"streams", "entrance", "profiles", "main"}, streamConfigPath("entrance", false))
	require.Equal(t, []string{"streams", "entrance"}, streamConfigPath("entrance", true))

	update(http.MethodDelete, "/api/streams?src=entrance", http.StatusOK)
	require.Nil(t, Get("entrance_sub"))
	require.Nil(t, GetRTSPStream("entrance/main"))
	require.Nil(t, GetRTSPStream("entrance/sub"))
	require.Equal(t, map[string][]string{"parking": {"parking"}}, GetChannels(""))
}
