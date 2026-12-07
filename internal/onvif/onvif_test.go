package onvif

import (
	"context"
	"encoding/xml"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/AlexxIT/go2rtc/internal/rtsp"
	"github.com/AlexxIT/go2rtc/pkg/onvif"
	"github.com/stretchr/testify/require"
	"go.yaml.in/yaml/v3"
)

func requestONVIF(t *testing.T, handler http.HandlerFunc, operation string, localAddr *net.TCPAddr) []byte {
	t.Helper()
	body := `<s:Envelope xmlns:s="http://www.w3.org/2003/05/soap-envelope" xmlns:tds="http://www.onvif.org/ver10/device/wsdl"><s:Body><tds:` + operation + ` /></s:Body></s:Envelope>`
	r := httptest.NewRequest(http.MethodPost, "http://go2rtc.test:1984/onvif/device_service", strings.NewReader(body))
	if localAddr != nil {
		r = r.WithContext(context.WithValue(r.Context(), http.LocalAddrContextKey, localAddr))
	}
	w := httptest.NewRecorder()
	handler(w, r)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	return w.Body.Bytes()
}

func TestNetworkInterfacesReportsLocalConnection(t *testing.T) {
	if _, err := net.Interfaces(); err != nil {
		t.Skipf("cannot read network interfaces: %v", err)
	}
	addr := &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 1984}
	service := deviceService{}
	body := requestONVIF(t, service.serveHTTP, onvif.DeviceGetNetworkInterfaces, addr)
	var result struct {
		Interfaces []struct {
			Enabled bool   `xml:"Enabled"`
			Address string `xml:"IPv4>Config>Manual>Address"`
		} `xml:"Body>GetNetworkInterfacesResponse>NetworkInterfaces"`
	}
	require.NoError(t, xml.Unmarshal(body, &result))
	require.Len(t, result.Interfaces, 1)
	require.True(t, result.Interfaces[0].Enabled)
	require.Equal(t, "127.0.0.1", result.Interfaces[0].Address)
}

func TestConfiguredDeviceIdentification(t *testing.T) {
	const config = `onvif:
  name: "Вход / A & B"
  location: "Building #1"
  manufacturer: "A & B <Video>"
  model: iDS-2CD7A26G0/P-IZHS
  hardware_id: "88"
  firmware_version: V5.8.60
  serial_number: "000123"
  onvif_version: "20.06"
`
	cfg := struct {
		ONVIF onvif.DeviceIdentification `yaml:"onvif"`
	}{ONVIF: onvif.DefaultDeviceIdentification("1.9.14")}
	require.NoError(t, yaml.Unmarshal([]byte(config), &cfg))
	service := deviceService{identification: cfg.ONVIF}

	body := requestONVIF(t, service.serveHTTP, onvif.DeviceGetDeviceInformation, nil)
	var info struct {
		Device struct {
			Manufacturer    string
			Model           string
			FirmwareVersion string
			SerialNumber    string
			HardwareID      string `xml:"HardwareId"`
		} `xml:"Body>GetDeviceInformationResponse"`
	}
	require.NoError(t, xml.Unmarshal(body, &info))
	require.Equal(t, "A & B <Video>", info.Device.Manufacturer)
	require.Equal(t, "iDS-2CD7A26G0/P-IZHS", info.Device.Model)
	require.Equal(t, "V5.8.60", info.Device.FirmwareVersion)
	require.Equal(t, "000123", info.Device.SerialNumber)
	require.Equal(t, "88", info.Device.HardwareID)

	body = requestONVIF(t, service.serveHTTP, onvif.DeviceGetScopes, nil)
	var scopes struct {
		Items []string `xml:"Body>GetScopesResponse>Scopes>ScopeItem"`
	}
	require.NoError(t, xml.Unmarshal(body, &scopes))
	require.Equal(t, []string{
		"onvif://www.onvif.org/name/%D0%92%D1%85%D0%BE%D0%B4%20%2F%20A%20&%20B",
		"onvif://www.onvif.org/location/Building%20%231",
		"onvif://www.onvif.org/Profile/Streaming",
		"onvif://www.onvif.org/type/Network_Video_Transmitter",
	}, scopes.Items)

	body = requestONVIF(t, service.serveHTTP, onvif.DeviceGetCapabilities, nil)
	var caps struct {
		Device struct {
			XAddr   string
			Version struct{ Major, Minor int } `xml:"System>SupportedVersions"`
		} `xml:"Body>GetCapabilitiesResponse>Capabilities>Device"`
	}
	require.NoError(t, xml.Unmarshal(body, &caps))
	require.Equal(t, "http://go2rtc.test:1984/onvif/device_service", caps.Device.XAddr)
	require.Equal(t, 20, caps.Device.Version.Major)
	require.Equal(t, 6, caps.Device.Version.Minor)
}

func TestDeviceIdentificationDefaults(t *testing.T) {
	service := deviceService{identification: onvif.DefaultDeviceIdentification("1.9.14")}
	body := requestONVIF(t, service.serveHTTP, onvif.DeviceGetDeviceInformation, nil)
	require.Equal(t, "go2rtc", onvif.FindTagValue(body, "Model"))
	require.Equal(t, "1.9.14", onvif.FindTagValue(body, "FirmwareVersion"))
	require.Equal(t, "go2rtc.test:1984", onvif.FindTagValue(body, "SerialNumber"))
	require.Equal(t, "1.00", onvif.FindTagValue(body, "HardwareId"))
}

func TestMediaURIEscapesStreamName(t *testing.T) {
	prev := rtsp.Port
	rtsp.Port = "8554"
	t.Cleanup(func() { rtsp.Port = prev })

	request := func(operation, token string) string {
		body := `<s:Envelope xmlns:s="http://www.w3.org/2003/05/soap-envelope"><s:Body>` +
			`<trt:` + operation + ` xmlns:trt="http://www.onvif.org/ver10/media/wsdl">` +
			`<trt:ProfileToken>` + token + `</trt:ProfileToken></trt:` + operation + `></s:Body></s:Envelope>`
		r := httptest.NewRequest("POST", "/onvif/device_service", strings.NewReader(body))
		r.Host = "192.168.1.10:1984"
		w := httptest.NewRecorder()
		deviceService{}.serveHTTP(w, r)
		return onvif.FindTagValue(w.Body.Bytes(), "Uri")
	}

	// Home Assistant names streams like camera_<percent-encoded unique id>
	name := "camera_FD%3A53"
	require.Equal(t, "rtsp://192.168.1.10:8554/camera_FD%253A53", request(onvif.MediaGetStreamUri, name))
	require.Equal(t, "http://192.168.1.10:1984/api/frame.jpeg?src=camera_FD%253A53", request(onvif.MediaGetSnapshotUri, name))

	require.Equal(t, "rtsp://192.168.1.10:8554/camera1", request(onvif.MediaGetStreamUri, "camera1"))
	require.Equal(t, "http://192.168.1.10:1984/api/frame.jpeg?src=camera1", request(onvif.MediaGetSnapshotUri, "camera1"))
}
