package onvif

import "net"

func GetNetworkInterfacesResponse(iface net.Interface, address *net.IPNet) []byte {
	prefix, _ := address.Mask.Size()
	e := NewEnvelope()
	e.Appendf(`<tds:GetNetworkInterfacesResponse><tds:NetworkInterfaces token="%d"><tt:Enabled>true</tt:Enabled>`, iface.Index)
	if len(iface.HardwareAddr) != 0 {
		e.Appendf(`<tt:Info><tt:Name>%s</tt:Name><tt:HwAddress>%s</tt:HwAddress><tt:MTU>%d</tt:MTU></tt:Info>`,
			escapeXML(iface.Name), iface.HardwareAddr.String(), iface.MTU)
	}
	if address.IP.To4() != nil {
		e.Appendf(`<tt:IPv4><tt:Enabled>true</tt:Enabled><tt:Config><tt:Manual><tt:Address>%s</tt:Address><tt:PrefixLength>%d</tt:PrefixLength></tt:Manual><tt:DHCP>false</tt:DHCP></tt:Config></tt:IPv4>`, address.IP, prefix)
	} else {
		e.Appendf(`<tt:IPv6><tt:Enabled>true</tt:Enabled><tt:Config><tt:DHCP>Off</tt:DHCP><tt:Manual><tt:Address>%s</tt:Address><tt:PrefixLength>%d</tt:PrefixLength></tt:Manual></tt:Config></tt:IPv6>`, address.IP, prefix)
	}
	e.Append(`</tds:NetworkInterfaces></tds:GetNetworkInterfacesResponse>`)
	return e.Bytes()
}
