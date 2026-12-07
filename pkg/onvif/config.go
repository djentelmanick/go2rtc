package onvif

import (
	"fmt"
	"maps"
	"regexp"
	"strings"
	"unicode/utf8"

	"go.yaml.in/yaml/v3"
)

type ServerConfig struct {
	Identification DeviceIdentification
	Routes         map[string]RouteConfig
}

type RouteConfig struct {
	Profiles                []string
	fields                  yaml.Node
	useGlobalIdentification bool
}

var routeNamePattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]*$`)

func (c *ServerConfig) UnmarshalYAML(node *yaml.Node) error {
	var raw struct {
		Routes map[string]yaml.Node `yaml:"routes"`
	}
	if err := node.Decode(&raw); err != nil {
		return err
	}
	identification := c.Identification
	if err := node.Decode(&identification); err != nil {
		return err
	}

	routes := make(map[string]RouteConfig, len(raw.Routes))
	for name, fields := range raw.Routes {
		if !routeNamePattern.MatchString(name) {
			return fmt.Errorf("invalid ONVIF route name %q: use letters, digits, underscores or hyphens, starting with a letter or digit", name)
		}
		route, err := parseRoute(&fields)
		if err != nil {
			return fmt.Errorf("onvif.routes.%s: %w", name, err)
		}
		routes[name] = route
	}
	c.Identification = identification
	if len(routes) != 0 {
		if c.Routes == nil {
			c.Routes = routes
		} else {
			maps.Copy(c.Routes, routes)
		}
	}
	return nil
}

func parseRoute(node *yaml.Node) (RouteConfig, error) {
	var raw struct {
		Profiles                []yaml.Node `yaml:"profiles"`
		UseGlobalIdentification yaml.Node   `yaml:"use_global_identification"`
	}
	if err := node.Decode(&raw); err != nil {
		return RouteConfig{}, err
	}
	if len(raw.Profiles) == 0 {
		return RouteConfig{}, fmt.Errorf("profiles must contain at least one stream name")
	}
	route := RouteConfig{
		Profiles: make([]string, 0, len(raw.Profiles)), fields: *node, useGlobalIdentification: true,
	}
	if flag := raw.UseGlobalIdentification; !flag.IsZero() {
		if flag.ShortTag() != "!!bool" || flag.Decode(&route.useGlobalIdentification) != nil {
			return RouteConfig{}, fmt.Errorf("use_global_identification must be a boolean")
		}
	}
	seen := make(map[string]bool, len(raw.Profiles))
	for _, profile := range raw.Profiles {
		var name string
		if profile.ShortTag() != "!!str" || profile.Decode(&name) != nil ||
			strings.TrimSpace(name) == "" || !utf8.ValidString(name) || strings.ContainsFunc(name, invalidXMLChar) {
			return RouteConfig{}, fmt.Errorf("profiles must contain valid, non-empty stream names")
		}
		if seen[name] {
			return RouteConfig{}, fmt.Errorf("duplicate profile %q", name)
		}
		seen[name] = true
		route.Profiles = append(route.Profiles, name)
	}
	var identification DeviceIdentification
	err := node.Decode(&identification)
	return route, err
}

func (c RouteConfig) Identification(routeName string, defaults, global DeviceIdentification) (DeviceIdentification, error) {
	if c.useGlobalIdentification {
		defaults = global
	}
	// Имя и серийный номер по умолчанию различают маршруты одного шлюза.
	defaults.Name = routeName
	defaults.SerialNumber = ""
	err := c.fields.Decode(&defaults)
	return defaults, err
}
