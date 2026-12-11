package onvif

import (
	"encoding/xml"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/AlexxIT/go2rtc/internal/rtsp"
	"github.com/AlexxIT/go2rtc/internal/streams"
	"github.com/AlexxIT/go2rtc/pkg/onvif"
	"github.com/stretchr/testify/require"
	"go.yaml.in/yaml/v3"
)

func routeRequest(handler http.Handler, target, operation, args string) *httptest.ResponseRecorder {
	body := `<s:Envelope xmlns:s="http://www.w3.org/2003/05/soap-envelope"><s:Body><` +
		operation + `>` + args + `</` + operation + `></s:Body></s:Envelope>`
	r := httptest.NewRequest(http.MethodPost, target, strings.NewReader(body))
	if r.URL.Host == "" {
		r.Host = "go2rtc.test:1984"
	}
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, r)
	return w
}

func loadDeviceRouter(t *testing.T, auth *onvif.Auth, config string) deviceRouter {
	t.Helper()
	defaults := onvif.DefaultDeviceIdentification("1.9.14")
	cfg := onvif.ServerConfig{Identification: defaults}
	require.NoError(t, yaml.Unmarshal([]byte(config), &cfg))
	return newDeviceRouter(cfg, defaults, auth)
}

func TestDeviceRoutes(t *testing.T) {
	const main = "front_main"
	const sub = "front_sub & aux"
	const other = "back_main"
	for _, name := range []string{main, sub, other} {
		_, err := streams.New(name)
		require.NoError(t, err)
		t.Cleanup(func() { streams.Delete(name) })
	}
	oldPort := rtsp.Port
	rtsp.Port = "8554"
	t.Cleanup(func() { rtsp.Port = oldPort })

	router := loadDeviceRouter(t, nil, `manufacturer: HIKVISION
serial_number: gateway
routes:
  front:
    model: Front camera
    profiles: [front_main, "front_sub & aux"]
  back:
    serial_number: rear-123
    profiles: [back_main]
`)
	mux := http.NewServeMux()
	mux.HandleFunc("/onvif/", router.serveHTTP)
	mux.HandleFunc("/onvif_device", router.serveHTTP)
	mux.HandleFunc("/onvif_device/", router.serveHTTP)

	request := func(path, operation, args string) []byte {
		result := routeRequest(mux, path, operation, args)
		require.Equal(t, http.StatusOK, result.Code, result.Body.String())
		return result.Body.Bytes()
	}
	for _, path := range []string{"/onvif/device_service", "/onvif_device"} {
		info := request(path, onvif.DeviceGetDeviceInformation, "")
		require.Equal(t, "gateway", onvif.FindTagValue(info, "SerialNumber"))
		require.Equal(t, "go2rtc", onvif.FindTagValue(info, "Model"))
	}
	info := request("/onvif_device/front", onvif.DeviceGetDeviceInformation, "")
	require.Equal(t, "HIKVISION", onvif.FindTagValue(info, "Manufacturer"))
	require.Equal(t, "Front camera", onvif.FindTagValue(info, "Model"))
	require.Equal(t, "1.9.14", onvif.FindTagValue(info, "FirmwareVersion"))
	require.Equal(t, "go2rtc.test:1984/onvif_device/front", onvif.FindTagValue(info, "SerialNumber"))
	require.Equal(t, info, request("/onvif/device_service/front", onvif.DeviceGetDeviceInformation, ""))
	info = request("http://go2rtc.test:1985/onvif/device_service/front", onvif.DeviceGetDeviceInformation, "")
	require.Equal(t, "go2rtc.test:1985/onvif_device/front", onvif.FindTagValue(info, "SerialNumber"))
	info = request("http://other.go2rtc.test:1984/onvif/device_service/front", onvif.DeviceGetDeviceInformation, "")
	require.Equal(t, "other.go2rtc.test:1984/onvif_device/front", onvif.FindTagValue(info, "SerialNumber"))
	info = request("/onvif_device/back", onvif.DeviceGetDeviceInformation, "")
	require.Equal(t, "rear-123", onvif.FindTagValue(info, "SerialNumber"))
	require.Equal(t, "go2rtc", onvif.FindTagValue(info, "Model"))

	const frontURL = "http://go2rtc.test:1984/onvif_device/front"
	for _, operation := range []string{onvif.DeviceGetCapabilities, onvif.DeviceGetServices} {
		body := request("/onvif_device/front", operation, "")
		require.Equal(t, 2, strings.Count(string(body), "<tt:XAddr>"+frontURL+"</tt:XAddr>")+
			strings.Count(string(body), "<tds:XAddr>"+frontURL+"</tds:XAddr>"))

		body = request("/onvif/device_service/front", operation, "")
		require.Contains(t, string(body), "http://go2rtc.test:1984/onvif/device_service/front</")
		require.Contains(t, string(body), "http://go2rtc.test:1984/onvif/media_service/front</")
	}

	profiles := func(path string) []string {
		body := request(path, onvif.MediaGetProfiles, "")
		var response struct {
			Profiles []struct {
				Token string `xml:"token,attr"`
			} `xml:"Body>GetProfilesResponse>Profiles"`
		}
		require.NoError(t, xml.Unmarshal(body, &response))
		names := make([]string, 0, len(response.Profiles))
		for _, profile := range response.Profiles {
			names = append(names, profile.Token)
		}
		return names
	}
	require.ElementsMatch(t, []string{main, sub, other}, profiles("/onvif/device_service"))
	require.ElementsMatch(t, []string{main, sub, other}, profiles("/onvif_device"))
	require.Equal(t, []string{main, sub}, profiles("/onvif_device/front"))
	require.Equal(t, []string{main, sub}, profiles("/onvif/media_service/front"))
	require.Equal(t, []string{other}, profiles("/onvif_device/back"))

	const subToken = "<ProfileToken>front_sub &amp; aux</ProfileToken>"
	b := request("/onvif_device/front", onvif.MediaGetStreamUri, subToken)
	require.Equal(t, "rtsp://go2rtc.test:8554/front_sub%20&%20aux", strings.ReplaceAll(onvif.FindTagValue(b, "Uri"), "&amp;", "&"))
	b = request("/onvif_device/front", onvif.MediaGetSnapshotUri, subToken)
	require.Equal(t, "http://go2rtc.test:1984/api/frame.jpeg?src=front_sub+%26+aux", onvif.FindTagValue(b, "Uri"))

	for _, operation := range []string{onvif.MediaGetProfile, onvif.MediaGetStreamUri, onvif.MediaGetSnapshotUri} {
		result := routeRequest(mux, "/onvif_device/front", operation, "<ProfileToken>back_main</ProfileToken>")
		require.Equal(t, http.StatusBadRequest, result.Code, result.Body.String())
	}
	result := routeRequest(mux, "/onvif_device/front", onvif.MediaGetVideoSourceConfiguration,
		"<ConfigurationToken>back_main</ConfigurationToken>")
	require.Equal(t, http.StatusBadRequest, result.Code, result.Body.String())

	streams.Delete(sub)
	require.Equal(t, []string{main}, profiles("/onvif_device/front"))
	result = routeRequest(mux, "/onvif_device/front", onvif.MediaGetStreamUri, subToken)
	require.Equal(t, http.StatusBadRequest, result.Code, result.Body.String())

	for _, path := range []string{
		"/onvif_device/missing", "/onvif_device/front/extra", "/onvif_device/%66ront",
		"/onvif/device_service/missing", "/onvif/media_service/missing", "/onvif/device%5fservice/front",
		"/onvif/device_service%2fother",
	} {
		result := routeRequest(mux, path, onvif.DeviceGetDeviceInformation, "")
		require.Equal(t, http.StatusNotFound, result.Code, path)
	}
}

func TestRouteIdentificationWithoutGlobalValues(t *testing.T) {
	router := loadDeviceRouter(t, nil, `name: Gateway
location: Warehouse
manufacturer: Gateway brand
model: Gateway model
hardware_id: "88"
firmware_version: Gateway firmware
serial_number: gateway-123
onvif_version: "20.06"
routes:
  front:
    use_global_identification: false
    name: Front
    profiles: [front_main]
  rear:
    use_global_identification: false
    serial_number: rear-123
    profiles: [rear_main]
  side:
    use_global_identification: true
    profiles: [side_main]
  unnamed:
    name: ""
    profiles: [unnamed_main]
`)
	handler := http.HandlerFunc(router.serveHTTP)
	request := func(path, operation string) []byte {
		result := routeRequest(handler, path, operation, "")
		require.Equal(t, http.StatusOK, result.Code, result.Body.String())
		return result.Body.Bytes()
	}

	body := request("/onvif/device_service/front", onvif.DeviceGetDeviceInformation)
	require.Empty(t, onvif.FindTagValue(body, "Manufacturer"))
	require.Equal(t, "go2rtc", onvif.FindTagValue(body, "Model"))
	require.Equal(t, "1.00", onvif.FindTagValue(body, "HardwareId"))
	require.Equal(t, "1.9.14", onvif.FindTagValue(body, "FirmwareVersion"))
	require.Equal(t, "go2rtc.test:1984/onvif_device/front", onvif.FindTagValue(body, "SerialNumber"))
	require.Equal(t, body, request("/onvif_device/front", onvif.DeviceGetDeviceInformation))

	body = request("/onvif_device/front", onvif.DeviceGetScopes)
	require.Contains(t, string(body), "onvif://www.onvif.org/name/Front")
	require.Contains(t, string(body), "onvif://www.onvif.org/location/github")
	body = request("/onvif_device/front", onvif.DeviceGetCapabilities)
	require.NotContains(t, string(body), "SupportedVersions")

	body = request("/onvif_device/rear", onvif.DeviceGetDeviceInformation)
	require.Equal(t, "rear-123", onvif.FindTagValue(body, "SerialNumber"))
	body = request("/onvif_device/side", onvif.DeviceGetDeviceInformation)
	require.Equal(t, "Gateway brand", onvif.FindTagValue(body, "Manufacturer"))
	require.Equal(t, "Gateway firmware", onvif.FindTagValue(body, "FirmwareVersion"))
	require.Equal(t, "go2rtc.test:1984/onvif_device/side", onvif.FindTagValue(body, "SerialNumber"))

	body = request("/onvif_device", onvif.DeviceGetScopes)
	require.Contains(t, string(body), "onvif://www.onvif.org/name/Gateway</")
	body = request("/onvif_device/rear", onvif.DeviceGetScopes)
	require.Contains(t, string(body), "onvif://www.onvif.org/name/rear</")
	body = request("/onvif_device/side", onvif.DeviceGetScopes)
	require.Contains(t, string(body), "onvif://www.onvif.org/name/side</")
	body = request("/onvif_device/unnamed", onvif.DeviceGetScopes)
	require.NotContains(t, string(body), "onvif://www.onvif.org/name/")
}

func TestDeviceRouteRequiresONVIFCredentials(t *testing.T) {
	router := loadDeviceRouter(t, onvif.NewAuth("test-user", "test-password"),
		"routes: {front: {profiles: [front_main]}}")
	result := routeRequest(http.HandlerFunc(router.serveHTTP), "/onvif_device/front", onvif.DeviceGetDeviceInformation, "")
	require.Equal(t, http.StatusUnauthorized, result.Code)
	require.Contains(t, result.Header().Get("Content-Type"), "application/soap+xml")
	result = routeRequest(http.HandlerFunc(router.serveHTTP), "/onvif_device/front", onvif.DeviceGetCapabilities, "")
	require.Equal(t, http.StatusOK, result.Code)
}

func TestGetOSDs(t *testing.T) {
	for _, name := range []string{"osd & front", "osd_back"} {
		_, err := streams.New(name)
		require.NoError(t, err)
		t.Cleanup(func() { streams.Delete(name) })
	}
	user := url.UserPassword("test-user", "test-password")
	router := loadDeviceRouter(t, onvif.NewAuth(user.Username(), "test-password"), `routes:
  front:
    profiles: ["osd & front"]
`)

	const frontToken = `<trt:VideoSourceConfigurationToken>osd &amp; front</trt:VideoSourceConfigurationToken>`
	const backToken = `<trt:VideoSourceConfigurationToken>osd_back</trt:VideoSourceConfigurationToken>`
	const unknownToken = `<trt:VideoSourceConfigurationToken>unknown</trt:VideoSourceConfigurationToken>`
	for _, tc := range []struct {
		name, path, token string
		user              *url.Userinfo
		status            int
		fault             string
	}{
		{"all sources on default device", "/onvif/media_service", "", user, http.StatusOK, ""},
		{"all sources on named device", "/onvif/media_service/front", "", user, http.StatusOK, ""},
		{"known source on default device", "/onvif/media_service", backToken, user, http.StatusOK, ""},
		{"known source on named device", "/onvif_device/front", frontToken, user, http.StatusOK, ""},
		{"source from another route", "/onvif_device/front", backToken, user, http.StatusBadRequest, "ter:NoConfig"},
		{"unknown source on default device", "/onvif_device", unknownToken, user, http.StatusBadRequest, "ter:NoConfig"},
		{"unauthenticated", "/onvif/media_service/front", frontToken, nil, http.StatusUnauthorized, "ter:NotAuthorized"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			envelope := onvif.NewEnvelopeWithUser(tc.user)
			envelope.Append(`<trt:GetOSDs>`, tc.token, `</trt:GetOSDs>`)
			request := httptest.NewRequest(http.MethodPost, tc.path, strings.NewReader(string(envelope.Bytes())))
			result := httptest.NewRecorder()
			router.serveHTTP(result, request)
			require.Equal(t, tc.status, result.Code, result.Body.String())
			require.Contains(t, result.Header().Get("Content-Type"), "application/soap+xml")
			if tc.fault != "" {
				require.Contains(t, result.Body.String(), tc.fault)
				return
			}
			var response struct {
				OSDs *struct {
					XMLName xml.Name
					List    []struct{} `xml:"OSD"`
				} `xml:"Body>GetOSDsResponse"`
			}
			require.NoError(t, xml.Unmarshal(result.Body.Bytes(), &response))
			require.NotNil(t, response.OSDs)
			require.Equal(t, "http://www.onvif.org/ver10/media/wsdl", response.OSDs.XMLName.Space)
			require.Empty(t, response.OSDs.List)
		})
	}
}
