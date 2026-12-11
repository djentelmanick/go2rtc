package onvif

import (
	"encoding/xml"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestVideoConfigurationResponseElements(t *testing.T) {
	const mediaNamespace = "http://www.onvif.org/ver10/media/wsdl"
	for _, test := range []struct {
		name, element, token string
		body                 []byte
	}{
		{"source list", "Configurations", "main & sub", GetVideoSourceConfigurationsResponse([]string{"main & sub"})},
		{"source", "Configuration", "main & sub", GetVideoSourceConfigurationResponse("main & sub")},
		{"encoder list", "Configurations", "vec", GetVideoEncoderConfigurationsResponse()},
		{"encoder", "Configuration", "vec", GetVideoEncoderConfigurationResponse()},
	} {
		t.Run(test.name, func(t *testing.T) {
			var envelope struct {
				Body struct {
					Response struct {
						Items []struct {
							XMLName xml.Name
							Token   string `xml:"token,attr"`
						} `xml:",any"`
					} `xml:",any"`
				}
			}
			require.NoError(t, xml.Unmarshal(test.body, &envelope))
			require.Len(t, envelope.Body.Response.Items, 1)
			item := envelope.Body.Response.Items[0]
			require.Equal(t, xml.Name{Space: mediaNamespace, Local: test.element}, item.XMLName)
			require.Equal(t, test.token, item.Token)
		})
	}
}

func TestProfileRequiredVideoConfigurationFields(t *testing.T) {
	var envelope struct {
		Profile struct {
			Source struct {
				UseCount    int    `xml:"http://www.onvif.org/ver10/schema UseCount"`
				SourceToken string `xml:"http://www.onvif.org/ver10/schema SourceToken"`
			} `xml:"http://www.onvif.org/ver10/schema VideoSourceConfiguration"`
			Encoder struct {
				Multicast struct {
					Address struct {
						Type        string `xml:"http://www.onvif.org/ver10/schema Type"`
						IPv4Address string `xml:"http://www.onvif.org/ver10/schema IPv4Address"`
					} `xml:"http://www.onvif.org/ver10/schema Address"`
					Port      string `xml:"http://www.onvif.org/ver10/schema Port"`
					TTL       string `xml:"http://www.onvif.org/ver10/schema TTL"`
					AutoStart string `xml:"http://www.onvif.org/ver10/schema AutoStart"`
				} `xml:"http://www.onvif.org/ver10/schema Multicast"`
			} `xml:"http://www.onvif.org/ver10/schema VideoEncoderConfiguration"`
		} `xml:"Body>GetProfilesResponse>Profiles"`
	}
	require.NoError(t, xml.Unmarshal(GetProfilesResponse([]string{"camera1"}), &envelope))
	require.Equal(t, 1, envelope.Profile.Source.UseCount)
	require.Equal(t, "camera1", envelope.Profile.Source.SourceToken)
	multicast := envelope.Profile.Encoder.Multicast
	require.Equal(t, "IPv4", multicast.Address.Type)
	require.Equal(t, "0.0.0.0", multicast.Address.IPv4Address)
	require.Equal(t, "0", multicast.Port)
	require.Equal(t, "0", multicast.TTL)
	require.Equal(t, "false", multicast.AutoStart)
}

func TestMediaURIResponseValidity(t *testing.T) {
	for _, test := range []struct {
		name, uri string
		response  func(string) []byte
	}{
		{"stream", "rtsp://go2rtc.test:8554/main", GetStreamUriResponse},
		{"snapshot", "http://go2rtc.test:1984/api/frame.jpeg?src=main&width=640", GetSnapshotUriResponse},
	} {
		t.Run(test.name, func(t *testing.T) {
			var envelope struct {
				Body struct {
					Response struct {
						MediaURI struct {
							URI                 string `xml:"http://www.onvif.org/ver10/schema Uri"`
							InvalidAfterConnect string `xml:"http://www.onvif.org/ver10/schema InvalidAfterConnect"`
							InvalidAfterReboot  string `xml:"http://www.onvif.org/ver10/schema InvalidAfterReboot"`
							Timeout             string `xml:"http://www.onvif.org/ver10/schema Timeout"`
						} `xml:"http://www.onvif.org/ver10/media/wsdl MediaUri"`
					} `xml:",any"`
				}
			}
			require.NoError(t, xml.Unmarshal(test.response(test.uri), &envelope))
			mediaURI := envelope.Body.Response.MediaURI
			require.Equal(t, test.uri, mediaURI.URI)
			require.Equal(t, "false", mediaURI.InvalidAfterConnect)
			require.Equal(t, "false", mediaURI.InvalidAfterReboot)
			require.Equal(t, "PT0S", mediaURI.Timeout)
		})
	}
}
