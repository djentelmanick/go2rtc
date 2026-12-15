package onvif

import (
	"fmt"
	"maps"
	"net"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"go.yaml.in/yaml/v3"
)

type ServerConfig struct {
	Identification DeviceIdentification
	Devices        map[string]DeviceConfig
}

type DeviceConfig struct {
	Listen  string
	Channel string

	identification          yaml.Node
	serialNumber            string
	useGlobalIdentification bool
}

var deviceNamePattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]*$`)

func (c *ServerConfig) UnmarshalYAML(node *yaml.Node) error {
	var raw struct {
		Devices map[string]DeviceConfig `yaml:"devices"`
	}
	if err := node.Decode(&raw); err != nil {
		return fmt.Errorf("onvif.devices: %w", err)
	}
	identification := c.Identification
	if err := node.Decode(&identification); err != nil {
		return err
	}
	c.Identification = identification
	if c.Devices == nil {
		c.Devices = raw.Devices
	} else {
		maps.Copy(c.Devices, raw.Devices)
	}
	return nil
}

func (d *DeviceConfig) UnmarshalYAML(node *yaml.Node) error {
	var fields map[string]yaml.Node
	if err := node.Decode(&fields); err != nil {
		return err
	}
	for key := range fields {
		switch key {
		case "listen", "channels", "use_global_identification", "identification":
		default:
			return fmt.Errorf("unknown device field %q", key)
		}
	}

	var raw struct {
		Listen                  string      `yaml:"listen"`
		Channels                []yaml.Node `yaml:"channels"`
		UseGlobalIdentification yaml.Node   `yaml:"use_global_identification"`
		Identification          yaml.Node   `yaml:"identification"`
	}
	if err := node.Decode(&raw); err != nil {
		return err
	}
	var channel string
	if len(raw.Channels) != 1 || raw.Channels[0].ShortTag() != "!!str" || raw.Channels[0].Decode(&channel) != nil ||
		strings.TrimSpace(channel) == "" || !validIdentificationText(channel) {
		return fmt.Errorf("channels must contain exactly one non-empty stream name")
	}

	useGlobal := true
	if flag := raw.UseGlobalIdentification; !flag.IsZero() {
		if flag.ShortTag() != "!!bool" || flag.Decode(&useGlobal) != nil {
			return fmt.Errorf("use_global_identification must be a boolean")
		}
	}

	var checked DeviceIdentification
	if !raw.Identification.IsZero() {
		if raw.Identification.ShortTag() != "!!map" {
			return fmt.Errorf("identification must be a mapping")
		}
		var identification map[string]yaml.Node
		if err := raw.Identification.Decode(&identification); err != nil {
			return fmt.Errorf("identification: %w", err)
		}
		for key, value := range identification {
			switch key {
			case "name", "location", "manufacturer", "model", "hardware_id", "firmware_version", "onvif_version", "serial_number":
			default:
				return fmt.Errorf("unknown identification field %q", key)
			}
			if value.ShortTag() != "!!str" {
				return fmt.Errorf("identification.%s must be a string", key)
			}
		}
		if err := raw.Identification.Decode(&checked); err != nil {
			return err
		}
		if checked.SerialNumber != "" && strings.TrimSpace(checked.SerialNumber) == "" {
			return fmt.Errorf("identification.serial_number must not contain only whitespace")
		}
	}

	*d = DeviceConfig{
		Listen: raw.Listen, Channel: channel, identification: raw.Identification,
		serialNumber: checked.SerialNumber, useGlobalIdentification: useGlobal,
	}
	return nil
}

func (d DeviceConfig) Identification(name string, defaults, global DeviceIdentification) DeviceIdentification {
	if d.useGlobalIdentification {
		defaults = global
	}
	// Общие имя и идентификатор не должны объединять устройства в клиенте.
	defaults.Name, defaults.SerialNumber = name, ""
	if !d.identification.IsZero() {
		// Поля уже проверены при чтении YAML.
		_ = d.identification.Decode(&defaults)
	}
	return defaults
}

func (c ServerConfig) ValidateDevices(hasStream func(string) bool, rtspAddress string, reservedAddresses ...string) error {
	rtspPort := listenerPort(rtspAddress)
	if rtspPort == 0 {
		return fmt.Errorf("onvif.devices require rtsp.listen with a TCP port from 1 to 65535")
	}
	ports := map[uint64]string{rtspPort: rtspAddress}
	for _, addr := range reservedAddresses {
		if port := listenerPort(addr); port != 0 {
			ports[port] = addr
		}
	}
	ids := map[string]string{}
	if id := c.Identification.SerialNumber; id != "" {
		ids[id] = "onvif.serial_number"
	}
	for _, name := range slices.Sorted(maps.Keys(c.Devices)) {
		device := c.Devices[name]
		key := "onvif.devices." + name
		if !deviceNamePattern.MatchString(name) {
			return fmt.Errorf("invalid ONVIF device name %q: use letters, digits, underscores or hyphens, starting with a letter or digit", name)
		}
		port := listenerPort(device.Listen)
		if port == 0 {
			return fmt.Errorf("%s.listen must specify a TCP port from 1 to 65535", key)
		}
		if other, ok := ports[port]; ok {
			return fmt.Errorf("%s.listen: port %d already used by %s", key, port, other)
		}
		ports[port] = key
		if !hasStream(device.Channel) {
			return fmt.Errorf("%s.channels: stream %q not found", key, device.Channel)
		}
		if serial := device.serialNumber; serial != "" {
			if other, ok := ids[serial]; ok {
				return fmt.Errorf("%s.identification.serial_number already used by %s", key, other)
			}
			ids[serial] = key
		}
	}
	return nil
}

func listenerPort(addr string) uint64 {
	_, port, err := net.SplitHostPort(addr)
	if err != nil {
		return 0
	}
	n, err := strconv.ParseUint(port, 10, 16)
	if err != nil {
		return 0
	}
	return n
}
