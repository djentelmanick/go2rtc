package onvif

import (
	"encoding/xml"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/AlexxIT/go2rtc/internal/rtsp"
	"github.com/AlexxIT/go2rtc/internal/streams"
	"github.com/AlexxIT/go2rtc/pkg/onvif"
	"github.com/stretchr/testify/require"
	"go.yaml.in/yaml/v3"
)

func TestVirtualONVIFDevices(t *testing.T) {
	const firstChannel = `front & side/"Вход"`
	for _, name := range []string{firstChannel, "parking"} {
		_, err := streams.New(name)
		require.NoError(t, err)
		t.Cleanup(func() { streams.Delete(name) })
	}
	savedPort := rtsp.Port
	rtsp.Port = "8554"
	t.Cleanup(func() { rtsp.Port = savedPort })

	defaults := onvif.DefaultDeviceIdentification("1.0")
	cfg := onvif.ServerConfig{Identification: defaults}
	require.NoError(t, yaml.Unmarshal([]byte(`name: Gateway
manufacturer: Global
serial_number: gateway
devices:
  entrance:
    listen: ':20001'
    channels: ['`+firstChannel+`']
    identification: {name: Entrance, serial_number: gateway-entrance}
  parking:
    listen: ':20002'
    channels: [parking]
    use_global_identification: false
    identification: {manufacturer: Camera}
`), &cfg))
	user := url.UserPassword("viewer", "test-password")
	auth := onvif.NewAuth("viewer", "test-password")
	first := deviceService{auth: auth, channel: firstChannel, port: "20001",
		identification: cfg.Devices["entrance"].Identification("entrance", defaults, cfg.Identification)}
	second := deviceService{auth: auth, channel: "parking", port: "20002",
		identification: cfg.Devices["parking"].Identification("parking", defaults, cfg.Identification)}
	global := deviceService{identification: cfg.Identification}

	request := func(handler http.HandlerFunc, path, operation, content string, auth *url.Userinfo) *httptest.ResponseRecorder {
		t.Helper()
		env := onvif.NewEnvelopeWithUser(auth)
		env.Appendf("<trt:%s>%s</trt:%s>", operation, content, operation)
		r := httptest.NewRequest(http.MethodPost, "http://[2001:db8::1]:20002"+path, strings.NewReader(string(env.Bytes())))
		w := httptest.NewRecorder()
		handler(w, r)
		return w
	}
	for _, test := range []struct {
		service                          deviceService
		name, serialNumber, manufacturer string
	}{
		{first, "Entrance", "gateway-entrance", "Global"},
		{second, "parking", "[2001:db8::1]:20002", "Camera"},
	} {
		s := test.service
		w := request(s.serveDeviceHTTP, onvif.PathDevice, onvif.DeviceGetDeviceInformation, "", user)
		require.Equal(t, http.StatusOK, w.Code, w.Body.String())
		require.Equal(t, test.serialNumber, onvif.FindTagValue(w.Body.Bytes(), "SerialNumber"))
		require.Equal(t, test.manufacturer, onvif.FindTagValue(w.Body.Bytes(), "Manufacturer"))
		w = request(s.serveDeviceHTTP, onvif.PathDevice, onvif.DeviceGetScopes, "", user)
		require.Contains(t, w.Body.String(), "/name/"+test.name)
		for _, operation := range []string{onvif.DeviceGetServices, onvif.DeviceGetCapabilities} {
			w = request(s.serveDeviceHTTP, onvif.PathDevice, operation, "", nil)
			require.Equal(t, http.StatusOK, w.Code, w.Body.String())
			require.Contains(t, w.Body.String(), "http://[2001:db8::1]:"+s.port+onvif.PathDevice)
			require.Contains(t, w.Body.String(), "http://[2001:db8::1]:"+s.port+onvif.PathMedia)
		}
		for _, operation := range []string{onvif.MediaGetProfiles, onvif.MediaGetVideoSources, onvif.MediaGetVideoSourceConfigurations} {
			w = request(s.serveDeviceHTTP, onvif.PathMedia, operation, "", user)
			require.Equal(t, http.StatusOK, w.Code, w.Body.String())
			var result struct {
				Body struct {
					Response struct {
						Items []struct {
							Token string `xml:"token,attr"`
						} `xml:",any"`
					} `xml:",any"`
				}
			}
			require.NoError(t, xml.Unmarshal(w.Body.Bytes(), &result))
			require.Len(t, result.Body.Response.Items, 1)
			require.Equal(t, s.channel, result.Body.Response.Items[0].Token)
		}
		var token strings.Builder
		require.NoError(t, xml.EscapeText(&token, []byte(s.channel)))
		w = request(s.serveDeviceHTTP, onvif.PathMedia, onvif.MediaGetStreamUri, "<trt:ProfileToken>"+token.String()+"</trt:ProfileToken>", user)
		require.Equal(t, http.StatusOK, w.Code, w.Body.String())
		var media struct {
			URI string `xml:"Body>GetStreamUriResponse>MediaUri>Uri"`
		}
		require.NoError(t, xml.Unmarshal(w.Body.Bytes(), &media))
		require.Equal(t, "rtsp://[2001:db8::1]:8554/"+url.PathEscape(s.channel), media.URI)

		w = request(s.serveDeviceHTTP, onvif.PathMedia, onvif.MediaGetSnapshotUri, "<trt:ProfileToken>"+token.String()+"</trt:ProfileToken>", user)
		require.Equal(t, http.StatusOK, w.Code, w.Body.String())
		var snapshot struct {
			URI     string `xml:"Body>GetSnapshotUriResponse>MediaUri>Uri"`
			Timeout string `xml:"Body>GetSnapshotUriResponse>MediaUri>Timeout"`
		}
		require.NoError(t, xml.Unmarshal(w.Body.Bytes(), &snapshot))
		require.Equal(t, "http://[2001:db8::1]:"+s.port+deviceSnapshotPath+"?profile="+url.QueryEscape(s.channel), snapshot.URI)
		require.Equal(t, "PT0S", snapshot.Timeout)
	}

	for _, test := range []struct{ operation, tag string }{
		{onvif.MediaGetProfile, "ProfileToken"},
		{onvif.MediaGetStreamUri, "ProfileToken"},
		{onvif.MediaGetSnapshotUri, "ProfileToken"},
		{onvif.MediaGetVideoSourceConfiguration, "ConfigurationToken"},
	} {
		w := request(first.serveDeviceHTTP, onvif.PathMedia, test.operation, "<trt:"+test.tag+">parking</trt:"+test.tag+">", user)
		require.Equal(t, http.StatusBadRequest, w.Code)
	}
	w := request(first.serveDeviceHTTP, onvif.PathMedia, onvif.MediaGetProfiles, "", nil)
	require.Equal(t, http.StatusUnauthorized, w.Code)
	w = request(first.serveDeviceHTTP, onvif.PathDevice, onvif.DeviceSystemReboot, "", user)
	require.Equal(t, http.StatusBadRequest, w.Code)
	for _, path := range []string{"/", "/api/config", onvif.PathDevice + "/parking"} {
		w = request(first.serveDeviceHTTP, path, onvif.DeviceGetServices, "", nil)
		require.Equal(t, http.StatusNotFound, w.Code)
	}
	w = request(global.serveHTTP, onvif.PathMedia, onvif.MediaGetProfiles, "", nil)
	require.Equal(t, http.StatusOK, w.Code)
	require.Equal(t, 2, strings.Count(w.Body.String(), "<trt:Profiles token="))
}

func TestVirtualONVIFSnapshotAccess(t *testing.T) {
	for _, name := range []string{"entrance", "parking"} {
		_, err := streams.New(name)
		require.NoError(t, err)
		t.Cleanup(func() { streams.Delete(name) })
	}
	service := deviceService{channel: "entrance", auth: onvif.NewAuth("viewer", "test-password")}
	for _, test := range []struct {
		name, query, password string
		status                int
	}{
		{"no credentials", "profile=entrance", "", http.StatusUnauthorized},
		{"wrong password", "profile=entrance", "wrong", http.StatusUnauthorized},
		{"foreign profile", "profile=parking", "test-password", http.StatusNotFound},
		{"raw source URL", "profile=rtsp%3A%2F%2F192.0.2.21", "test-password", http.StatusNotFound},
		{"duplicate profile", "profile=entrance&profile=parking", "test-password", http.StatusBadRequest},
		{"extra options", "profile=entrance&width=100000", "test-password", http.StatusBadRequest},
		{"bad escape", "profile=%GG", "test-password", http.StatusBadRequest},
		{"configured profile reaches renderer", "profile=entrance", "test-password", http.StatusBadGateway},
	} {
		t.Run(test.name, func(t *testing.T) {
			r := httptest.NewRequest(http.MethodGet, deviceSnapshotPath+"?"+test.query, nil)
			if test.password != "" {
				r.SetBasicAuth("viewer", test.password)
			}
			w := httptest.NewRecorder()
			service.serveDeviceHTTP(w, r)
			require.Equal(t, test.status, w.Code, w.Body.String())
			require.Equal(t, "no-store", w.Header().Get("Cache-Control"))
			require.Equal(t, "nosniff", w.Header().Get("X-Content-Type-Options"))
			if test.status == http.StatusUnauthorized {
				require.Equal(t, []string{`Basic realm="ONVIF"`}, w.Header()["WWW-Authenticate"])
			}
		})
	}
	r := httptest.NewRequest(http.MethodPost, deviceSnapshotPath+"?profile=entrance", nil)
	w := httptest.NewRecorder()
	service.serveDeviceHTTP(w, r)
	require.Equal(t, http.StatusMethodNotAllowed, w.Code)
	require.Equal(t, http.MethodGet, w.Header().Get("Allow"))

	for range cap(snapshotSlots) {
		snapshotSlots <- struct{}{}
	}
	t.Cleanup(func() {
		for range cap(snapshotSlots) {
			<-snapshotSlots
		}
	})
	r = httptest.NewRequest(http.MethodGet, deviceSnapshotPath+"?profile=entrance", nil)
	r.SetBasicAuth("viewer", "test-password")
	w = httptest.NewRecorder()
	service.serveDeviceHTTP(w, r)
	require.Equal(t, http.StatusServiceUnavailable, w.Code)
}

func TestVirtualONVIFSnapshotChallengeCasing(t *testing.T) {
	service := deviceService{channel: "entrance", auth: onvif.NewAuth("viewer", "test-password")}
	server := httptest.NewServer(http.HandlerFunc(service.serveDeviceHTTP))
	t.Cleanup(server.Close)

	addr := server.Listener.Addr().String()
	conn, err := net.DialTimeout("tcp", addr, time.Second)
	require.NoError(t, err)
	t.Cleanup(func() { _ = conn.Close() })
	require.NoError(t, conn.SetDeadline(time.Now().Add(5*time.Second)))

	_, err = io.WriteString(conn, "GET "+deviceSnapshotPath+"?profile=entrance HTTP/1.1\r\nHost: "+addr+"\r\nConnection: close\r\n\r\n")
	require.NoError(t, err)
	response, err := io.ReadAll(conn)
	require.NoError(t, err)
	require.True(t, strings.HasPrefix(string(response), "HTTP/1.1 401 Unauthorized\r\n"))
	require.Contains(t, string(response), "\r\nWWW-Authenticate: Basic realm=\"ONVIF\"\r\n")
}

func TestONVIFClientReadsEscapedProfile(t *testing.T) {
	const channel = `front & side/"Вход"`
	_, err := streams.New(channel)
	require.NoError(t, err)
	t.Cleanup(func() { streams.Delete(channel) })
	previousPort := rtsp.Port
	rtsp.Port = "8554"
	t.Cleanup(func() { rtsp.Port = previousPort })

	server := httptest.NewUnstartedServer(nil)
	_, port, err := net.SplitHostPort(server.Listener.Addr().String())
	require.NoError(t, err)
	service := deviceService{channel: channel, port: port}
	server.Config.Handler = http.HandlerFunc(service.serveDeviceHTTP)
	server.Start()
	t.Cleanup(server.Close)

	client, err := onvif.NewClient(server.URL)
	require.NoError(t, err)
	profiles, err := client.GetProfilesTokens()
	require.NoError(t, err)
	require.Equal(t, []string{channel}, profiles)
	uri, err := client.GetURI()
	require.NoError(t, err)
	require.Equal(t, "rtsp://127.0.0.1:8554/"+url.PathEscape(channel), uri)
}

func TestVirtualONVIFRequestLimits(t *testing.T) {
	service := deviceService{channel: "entrance", port: "20001"}
	for _, test := range []struct {
		method string
		body   string
		status int
	}{
		{http.MethodGet, "", http.StatusMethodNotAllowed},
		{http.MethodPost, strings.Repeat(" ", (1<<20)+1), http.StatusRequestEntityTooLarge},
	} {
		r := httptest.NewRequest(test.method, onvif.PathDevice, strings.NewReader(test.body))
		w := httptest.NewRecorder()
		service.serveDeviceHTTP(w, r)
		require.Equal(t, test.status, w.Code)
		require.Equal(t, "nosniff", w.Header().Get("X-Content-Type-Options"))
	}
}
