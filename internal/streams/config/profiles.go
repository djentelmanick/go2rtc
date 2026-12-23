package config

import (
	"errors"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"
)

var profileName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]*$`)

// Expand сохраняет имя основного потока для клиентов, которые уже его используют.
func Expand(streams map[string]any) (map[string]any, map[string]string, error) {
	sources := maps.Clone(streams)
	owners := make(map[string]string)
	var validationErr error
	for _, channel := range slices.Sorted(maps.Keys(streams)) {
		entry, _ := streams[channel].(map[string]any)
		profiles, grouped := entry["profiles"]
		if !grouped {
			continue
		}
		delete(sources, channel)
		group, groupErr := expandGroup(channel, profiles, entry, streams, owners)
		if groupErr != nil {
			validationErr = errors.Join(validationErr, fmt.Errorf("streams.%s.profiles: %w", channel, groupErr))
			continue
		}
		for name, source := range group {
			sources[name] = source
			owners[name] = channel
		}
	}
	return sources, owners, validationErr
}

func expandGroup(channel string, value any, entry, streams map[string]any, owners map[string]string) (map[string]any, error) {
	profiles, ok := value.(map[string]any)
	if !ok || profiles["main"] == nil {
		return nil, errors.New("must be a mapping with a main profile")
	}
	if _, ok := entry["url"]; ok {
		return nil, errors.New("cannot be combined with url")
	}
	if strings.TrimSpace(channel) == "" {
		return nil, errors.New("requires a non-empty stream name")
	}
	group := make(map[string]any, len(profiles))
	for _, profile := range slices.Sorted(maps.Keys(profiles)) {
		if !profileName.MatchString(profile) {
			return nil, fmt.Errorf("invalid profile name %q", profile)
		}
		source := profiles[profile]
		if !validSource(source) {
			return nil, fmt.Errorf("%s must be a non-empty source or list of sources", profile)
		}
		name := StreamName(channel, profile)
		if profile != "main" {
			if _, ok := streams[name]; ok || owners[name] != "" {
				return nil, fmt.Errorf("generated stream %q already exists", name)
			}
		}
		group[name] = source
	}
	return group, nil
}

func StreamName(channel, profile string) string {
	if profile == "main" {
		return channel
	}
	return channel + "_" + profile
}

func validSource(value any) bool {
	switch source := value.(type) {
	case string:
		return strings.TrimSpace(source) != ""
	case []any:
		if len(source) == 0 {
			return false
		}
		for _, item := range source {
			url, ok := item.(string)
			if !ok || strings.TrimSpace(url) == "" {
				return false
			}
		}
		return true
	default:
		return false
	}
}
