package onvif

import (
	"encoding/xml"
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"unicode/utf8"

	"go.yaml.in/yaml/v3"
)

type DeviceIdentification struct {
	Name            string          `yaml:"name"`
	Location        string          `yaml:"location"`
	Manufacturer    string          `yaml:"manufacturer"`
	Model           string          `yaml:"model"`
	HardwareID      string          `yaml:"hardware_id"`
	FirmwareVersion string          `yaml:"firmware_version"`
	SerialNumber    string          `yaml:"serial_number"`
	ONVIFVersion    ProtocolVersion `yaml:"onvif_version"`
}

func DefaultDeviceIdentification(firmware string) DeviceIdentification {
	return DeviceIdentification{
		Name: "go2rtc", Location: "github", Model: "go2rtc",
		HardwareID: "1.00", FirmwareVersion: firmware,
	}
}

func (d *DeviceIdentification) UnmarshalYAML(node *yaml.Node) error {
	type fields DeviceIdentification
	next := fields(*d)
	if err := node.Decode(&next); err != nil {
		return err
	}
	for _, field := range []struct{ key, value string }{
		{"name", next.Name},
		{"location", next.Location},
		{"manufacturer", next.Manufacturer},
		{"model", next.Model},
		{"hardware_id", next.HardwareID},
		{"firmware_version", next.FirmwareVersion},
		{"serial_number", next.SerialNumber},
	} {
		if !validIdentificationText(field.value) {
			return fmt.Errorf("onvif.%s contains an invalid XML character", field.key)
		}
	}
	*d = DeviceIdentification(next)
	return nil
}

func validIdentificationText(value string) bool {
	return utf8.ValidString(value) && !strings.ContainsFunc(value, invalidXMLChar)
}

func invalidXMLChar(r rune) bool {
	return (r < 0x20 && r != '\t' && r != '\n' && r != '\r') || r == 0xfffe || r == 0xffff
}

type ProtocolVersion struct {
	Major, Minor uint32
}

func (v *ProtocolVersion) UnmarshalYAML(node *yaml.Node) error {
	major, minor, _ := strings.Cut(node.Value, ".")
	a, majorErr := strconv.ParseUint(major, 10, 31)
	b, minorErr := strconv.ParseUint(minor, 10, 31)
	if node.Kind != yaml.ScalarNode || node.ShortTag() != "!!str" || majorErr != nil || minorErr != nil || a == 0 || len(minor) > 2 ||
		(a >= 16 && (len(minor) != 2 || b < 1 || b > 12)) {
		return errors.New(`onvif.onvif_version must be a quoted ONVIF major.minor version (for example "20.06")`)
	}
	*v = ProtocolVersion{Major: uint32(a), Minor: uint32(b)}
	return nil
}

func escapeXML(s string) string {
	var b strings.Builder
	_ = xml.EscapeText(&b, []byte(s))
	return b.String()
}

func (d DeviceIdentification) DeviceInformationResponse(host string) []byte {
	serial := d.SerialNumber
	if serial == "" {
		serial = host
	}
	e := NewEnvelope()
	e.Appendf(`<tds:GetDeviceInformationResponse>
	<tds:Manufacturer>%s</tds:Manufacturer>
	<tds:Model>%s</tds:Model>
	<tds:FirmwareVersion>%s</tds:FirmwareVersion>
	<tds:SerialNumber>%s</tds:SerialNumber>
	<tds:HardwareId>%s</tds:HardwareId>
</tds:GetDeviceInformationResponse>`, escapeXML(d.Manufacturer), escapeXML(d.Model),
		escapeXML(d.FirmwareVersion), escapeXML(serial), escapeXML(d.HardwareID))
	return e.Bytes()
}

func (d DeviceIdentification) ScopesResponse() []byte {
	e := NewEnvelope()
	e.Append(`<tds:GetScopesResponse>`)
	for _, scope := range []struct{ kind, value string }{
		{"name", d.Name},
		{"location", d.Location},
	} {
		if scope.value != "" {
			e.Appendf(`<tds:Scopes><tt:ScopeDef>Fixed</tt:ScopeDef><tt:ScopeItem>onvif://www.onvif.org/%s/%s</tt:ScopeItem></tds:Scopes>`,
				scope.kind, escapeXML(url.PathEscape(scope.value)))
		}
	}
	e.Append(`<tds:Scopes><tt:ScopeDef>Fixed</tt:ScopeDef><tt:ScopeItem>onvif://www.onvif.org/Profile/Streaming</tt:ScopeItem></tds:Scopes>`,
		`<tds:Scopes><tt:ScopeDef>Fixed</tt:ScopeDef><tt:ScopeItem>onvif://www.onvif.org/type/Network_Video_Transmitter</tt:ScopeItem></tds:Scopes>`,
		`</tds:GetScopesResponse>`)
	return e.Bytes()
}
