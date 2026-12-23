package streams

import (
	"errors"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/AlexxIT/go2rtc/internal/api"
	"github.com/AlexxIT/go2rtc/internal/app"
	streamsconfig "github.com/AlexxIT/go2rtc/internal/streams/config"
	"github.com/rs/zerolog"
)

func Init() {
	var cfg struct {
		Streams map[string]any    `yaml:"streams"`
		Publish map[string]any    `yaml:"publish"`
		Preload map[string]string `yaml:"preload"`
	}

	app.LoadConfig(&cfg)

	log = app.GetLogger("streams")

	sources, owners, err := streamsconfig.Expand(cfg.Streams)
	if err != nil {
		log.Error().Err(err).Msg("[streams] profiles")
	}
	profileOwners = owners
	for name, item := range sources {
		streams[name] = NewStream(item)
	}

	api.HandleFunc("api/streams", apiStreams)
	api.HandleFunc("api/streams.dot", apiStreamsDOT)
	api.HandleFunc("api/preload", apiPreload)
	api.HandleFunc("api/schemes", apiSchemes)

	if cfg.Publish == nil && cfg.Preload == nil {
		return
	}

	time.AfterFunc(time.Second, func() {
		// range for nil map is OK
		for name, dst := range cfg.Publish {
			if stream := Get(name); stream != nil {
				Publish(stream, dst)
			}
		}
		for name, rawQuery := range cfg.Preload {
			if err := AddPreload(name, rawQuery); err != nil {
				log.Error().Err(err).Caller().Send()
			}
		}
	})
}

func New(name string, sources ...string) (*Stream, error) {
	if err := validateSources(sources); err != nil {
		return nil, err
	}
	stream := NewStream(sources)

	streamsMu.Lock()
	streams[name] = stream
	streamsMu.Unlock()

	return stream, nil
}

func validateSources(sources []string) error {
	for _, source := range sources {
		if !HasProducer(source) {
			return errors.New("streams: source not supported")
		}

		if err := Validate(source); err != nil {
			return err
		}
	}
	return nil
}

func Patch(name string, source string) (*Stream, error) {
	streamsMu.Lock()
	defer streamsMu.Unlock()

	// check if source links to some stream name from go2rtc
	if u, err := url.Parse(source); err == nil && u.Scheme == "rtsp" && len(u.Path) > 1 {
		rtspName := u.Path[1:]
		if stream, ok := streams[rtspName]; ok {
			if streams[name] != stream {
				// link (alias) streams[name] to streams[rtspName]
				streams[name] = stream
			}
			return stream, nil
		}
	}

	if stream, ok := streams[source]; ok {
		if name != source {
			// link (alias) streams[name] to streams[source]
			streams[name] = stream
		}
		return stream, nil
	}

	// check if src has supported scheme
	if !HasProducer(source) {
		return nil, errors.New("streams: source not supported")
	}

	if err := Validate(source); err != nil {
		return nil, err
	}

	// check an existing stream with this name
	if stream, ok := streams[name]; ok {
		stream.SetSource(source)
		return stream, nil
	}

	// create new stream with this name
	stream := NewStream(source)
	streams[name] = stream
	return stream, nil
}

func GetOrPatch(query url.Values) (*Stream, error) {
	// check if src param exists
	source := query.Get("src")
	if source == "" {
		return nil, errors.New("streams: source empty")
	}

	// check if src is stream name
	if stream := Get(source); stream != nil {
		return stream, nil
	}

	// check if name param provided
	if name := query.Get("name"); name != "" {
		return Patch(name, source)
	}

	// return new stream with src as name
	return Patch(source, source)
}

var log zerolog.Logger

// streams map

var streams = map[string]*Stream{}
var profileOwners map[string]string
var streamsMu sync.Mutex

func Get(name string) *Stream {
	streamsMu.Lock()
	defer streamsMu.Unlock()
	return streams[name]
}

func RTSPPath(channel, streamName string) string {
	streamsMu.Lock()
	defer streamsMu.Unlock()

	if channel != "" && profileOwners[streamName] == channel {
		profile := "main"
		if streamName != channel {
			profile = strings.TrimPrefix(streamName, channel+"_")
		}
		// Существующий RTSP-путь имеет приоритет над производным.
		if streams[channel+"/"+profile] == nil {
			return "/" + url.PathEscape(channel) + "/" + profile
		}
	}
	return "/" + url.PathEscape(streamName)
}

func GetRTSPStream(path string) *Stream {
	streamsMu.Lock()
	defer streamsMu.Unlock()

	if stream := streams[path]; stream != nil {
		return stream
	}
	i := strings.LastIndexByte(path, '/')
	if i < 1 {
		return nil
	}
	channel, profile := path[:i], path[i+1:]
	streamName := streamsconfig.StreamName(channel, profile)
	if profileOwners[streamName] == channel {
		return streams[streamName]
	}
	return nil
}

func GetChannelProfile(channel, profile string) *Stream {
	streamsMu.Lock()
	defer streamsMu.Unlock()

	if channel == "" || streams[channel] == nil || (profileOwners[channel] != "" && profileOwners[channel] != channel) {
		return nil
	}
	if profile == channel || profileOwners[profile] == channel {
		return streams[profile]
	}
	return nil
}

func Delete(name string) {
	streamsMu.Lock()
	defer streamsMu.Unlock()
	deleteStreamLocked(name)
}

func deleteStreamLocked(name string) {
	delete(streams, name)
	if profileOwners[name] == name && name != "" {
		for profile, owner := range profileOwners {
			if owner == name {
				delete(streams, profile)
				delete(profileOwners, profile)
			}
		}
	} else {
		delete(profileOwners, name)
	}
}

func GetChannels(channel string) map[string][]string {
	streamsMu.Lock()
	defer streamsMu.Unlock()

	channels := make(map[string][]string)
	if channel != "" {
		if streams[channel] != nil && (profileOwners[channel] == "" || profileOwners[channel] == channel) {
			channels[channel] = []string{channel}
		}
	} else {
		for name := range streams {
			if owner := profileOwners[name]; owner == "" || owner == name {
				channels[name] = []string{name}
			}
		}
	}
	for name, owner := range profileOwners {
		if name != owner && streams[name] != nil && channels[owner] != nil {
			channels[owner] = append(channels[owner], name)
		}
	}
	for _, profiles := range channels {
		slices.Sort(profiles[1:])
	}
	return channels
}

func GetAllNames() []string {
	streamsMu.Lock()
	names := make([]string, 0, len(streams))
	for name := range streams {
		names = append(names, name)
	}
	streamsMu.Unlock()
	return names
}

func GetAllSources() map[string][]string {
	streamsMu.Lock()
	sources := make(map[string][]string, len(streams))
	for name, stream := range streams {
		sources[name] = stream.Sources()
	}
	streamsMu.Unlock()
	return sources
}
