package onvif

import (
	"encoding/xml"
	"fmt"
	"html"
	"maps"
	"net"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/AlexxIT/go2rtc/internal/api"
	"github.com/AlexxIT/go2rtc/internal/rtsp"
	"github.com/AlexxIT/go2rtc/internal/streams"
	"github.com/AlexxIT/go2rtc/pkg/onvif"
)

func startDevices(cfg onvif.ServerConfig, defaults onvif.DeviceIdentification, auth *onvif.Auth, tlsListen string) error {
	if err := cfg.ValidateDevices(func(name string) bool { return len(streams.GetChannels(name)) != 0 },
		":"+rtsp.Port, ":"+strconv.Itoa(api.Port), tlsListen); err != nil {
		return err
	}

	// Сначала занимаем все порты, чтобы ошибка привязки не запустила часть устройств.
	listeners := make(map[string]net.Listener, len(cfg.Devices))
	for _, name := range slices.Sorted(maps.Keys(cfg.Devices)) {
		listener, err := net.Listen("tcp", cfg.Devices[name].Listen)
		if err != nil {
			for _, opened := range listeners {
				_ = opened.Close()
			}
			return fmt.Errorf("onvif.devices.%s.listen: %w", name, err)
		}
		listeners[name] = listener
	}

	for name, listener := range listeners {
		device := cfg.Devices[name]
		service := deviceService{
			auth: auth, identification: device.Identification(name, defaults, cfg.Identification),
			channel: device.Channel, port: strconv.Itoa(listener.Addr().(*net.TCPAddr).Port),
		}
		server := &http.Server{
			Handler:                      http.HandlerFunc(service.serveDeviceHTTP),
			ReadHeaderTimeout:            5 * time.Second,
			ReadTimeout:                  10 * time.Second,
			WriteTimeout:                 15 * time.Second,
			IdleTimeout:                  30 * time.Second,
			MaxHeaderBytes:               16 << 10,
			DisableGeneralOptionsHandler: true,
		}
		log.Info().Str("device", name).Str("addr", listener.Addr().String()).Msg("[onvif] listen")
		go func() {
			if err := server.Serve(listener); err != nil && err != http.ErrServerClosed {
				log.Error().Err(err).Str("device", name).Msg("[onvif] serve")
			}
		}()
	}
	return nil
}

func (s deviceService) serveDeviceHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("X-Content-Type-Options", "nosniff")
	switch r.URL.EscapedPath() {
	case deviceSnapshotPath:
		s.serveSnapshot(w, r)
		return
	case onvif.PathDevice, onvif.PathMedia:
	default:
		http.NotFound(w, r)
		return
	}
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	s.serveHTTP(w, r)
}

func (s deviceService) authority(r *http.Request) string {
	if s.port == "" {
		return r.Host
	}
	// Порт из Host не должен переводить клиента на другое виртуальное устройство.
	return net.JoinHostPort(requestHostname(r), s.port)
}

func requestHostname(r *http.Request) string {
	if host, _, err := net.SplitHostPort(r.Host); err == nil {
		return host
	}
	if r.Host == "" {
		if local, ok := r.Context().Value(http.LocalAddrContextKey).(*net.TCPAddr); ok {
			return local.IP.String()
		}
	}
	return strings.Trim(r.Host, "[]")
}

func (s deviceService) mediaSources() onvif.VideoSources {
	return streams.GetChannels(s.channel)
}

func (s deviceService) mediaToken(w http.ResponseWriter, body []byte, tag string, sources onvif.VideoSources) (token, source string, ok bool) {
	var tokens []string
	if s.channel == "" {
		token = html.UnescapeString(onvif.FindTagValue(body, tag))
	} else {
		var request struct {
			Body struct {
				Operation struct {
					Profiles       []string `xml:"ProfileToken"`
					Configurations []string `xml:"ConfigurationToken"`
				} `xml:",any"`
			}
		}
		if err := xml.Unmarshal(body, &request); err != nil {
			http.Error(w, "malformed request body", http.StatusBadRequest)
			return "", "", false
		}
		tokens = request.Body.Operation.Profiles
		if tag == "ConfigurationToken" {
			tokens = request.Body.Operation.Configurations
		}
		if len(tokens) != 1 {
			http.Error(w, "unknown "+tag, http.StatusBadRequest)
			return "", "", false
		}
		token = tokens[0]
	}
	if tag == "ConfigurationToken" {
		if _, ok := sources[token]; ok {
			return token, token, true
		}
	} else {
		for source, profiles := range sources {
			if slices.Contains(profiles, token) {
				return token, source, true
			}
		}
	}
	if s.channel == "" {
		return token, token, true
	}
	http.Error(w, "unknown "+tag, http.StatusBadRequest)
	return "", "", false
}
