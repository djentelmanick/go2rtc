package onvif

import (
	"encoding/xml"
	"net"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestNetworkInterfacesResponseReportsAddressAndMAC(t *testing.T) {
	iface := net.Interface{Index: 2, Name: "LAN & camera", MTU: 1500, HardwareAddr: net.HardwareAddr{0x98, 0xF1, 0x12, 0xD6, 0x80, 0xEF}}
	addr := &net.IPNet{IP: net.IPv4(172, 16, 2, 55), Mask: net.CIDRMask(24, 32)}
	var result struct {
		Interface struct {
			Name    string `xml:"Info>Name"`
			MAC     string `xml:"Info>HwAddress"`
			Address string `xml:"IPv4>Config>Manual>Address"`
			Prefix  int    `xml:"IPv4>Config>Manual>PrefixLength"`
		} `xml:"Body>GetNetworkInterfacesResponse>NetworkInterfaces"`
	}
	require.NoError(t, xml.Unmarshal(GetNetworkInterfacesResponse(iface, addr), &result))
	require.Equal(t, "LAN & camera", result.Interface.Name)
	require.Equal(t, "98:f1:12:d6:80:ef", result.Interface.MAC)
	require.Equal(t, "172.16.2.55", result.Interface.Address)
	require.Equal(t, 24, result.Interface.Prefix)
}
