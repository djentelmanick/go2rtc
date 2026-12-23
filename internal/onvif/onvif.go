package onvif

import (
	"html"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/AlexxIT/go2rtc/internal/api"
	"github.com/AlexxIT/go2rtc/internal/app"
	"github.com/AlexxIT/go2rtc/internal/rtsp"
	"github.com/AlexxIT/go2rtc/internal/streams"
	"github.com/AlexxIT/go2rtc/pkg/core"
	"github.com/AlexxIT/go2rtc/pkg/onvif"
	"github.com/rs/zerolog"
)

func Init() {
	log = app.GetLogger("onvif")

	var cfg struct {
		API struct {
			Username  string `yaml:"username"`
			Password  string `yaml:"password"`
			TLSListen string `yaml:"tls_listen"`
		} `yaml:"api"`
		RTSP struct {
			Username string `yaml:"username"`
			Password string `yaml:"password"`
		} `yaml:"rtsp"`
		ONVIF onvif.ServerConfig `yaml:"onvif"`
	}
	defaults := onvif.DefaultDeviceIdentification(app.Version)
	cfg.ONVIF.Identification = defaults
	app.LoadConfig(&cfg)

	service := deviceService{identification: cfg.ONVIF.Identification}
	if cfg.RTSP.Username != "" {
		service.auth = onvif.NewAuth(cfg.RTSP.Username, cfg.RTSP.Password)
	} else if cfg.API.Username != "" {
		service.auth = onvif.NewAuth(cfg.API.Username, cfg.API.Password)
	}

	streams.HandleFunc("onvif", streamOnvif)

	// ONVIF server on all suburls
	api.HandleFuncNoAuth("/onvif/", service.serveHTTP)

	// ONVIF client autodiscovery
	api.HandleFunc("api/onvif", apiOnvif)

	if len(cfg.ONVIF.Devices) != 0 {
		if err := startDevices(cfg.ONVIF, defaults, service.auth, cfg.API.TLSListen); err != nil {
			log.Error().Err(err).Msg("[onvif] device listeners")
		}
	}
}

var log zerolog.Logger

type deviceService struct {
	auth           *onvif.Auth
	identification onvif.DeviceIdentification
	channel        string
	port           string
}

func streamOnvif(rawURL string) (core.Producer, error) {
	client, err := onvif.NewClient(rawURL)
	if err != nil {
		return nil, err
	}

	uri, err := client.GetURI()
	if err != nil {
		return nil, err
	}

	// Append hash-based arguments to the retrieved URI
	if i := strings.IndexByte(rawURL, '#'); i > 0 {
		uri += rawURL[i:]
	}

	log.Debug().Msgf("[onvif] new uri=%s", uri)

	if err = streams.Validate(uri); err != nil {
		return nil, err
	}

	return streams.GetProducer(uri)
}

func (s deviceService) serveHTTP(w http.ResponseWriter, r *http.Request) {
	b, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 1<<20))
	if err != nil {
		if _, ok := err.(*http.MaxBytesError); ok {
			http.Error(w, "SOAP request too large", http.StatusRequestEntityTooLarge)
			return
		}
		http.Error(w, "could not read SOAP request", http.StatusBadRequest)
		return
	}

	operation := onvif.GetRequestAction(b)
	if operation == "" {
		http.Error(w, "malformed request body", http.StatusBadRequest)
		return
	}

	log.Trace().Msgf("[onvif] server request %s %s: %s", r.Method, r.URL.Path, operation)

	if s.auth != nil {
		switch operation {
		case onvif.DeviceGetSystemDateAndTime:
		case onvif.DeviceGetServices:
		case onvif.DeviceGetCapabilities:
		case onvif.ServiceGetServiceCapabilities:
		case onvif.DeviceGetHostname:
		default:
			if !s.auth.Validate(b) {
				log.Debug().Str("addr", r.RemoteAddr).Msg("[onvif] auth failed")
				w.Header().Set("Content-Type", "application/soap+xml; charset=utf-8")
				w.WriteHeader(http.StatusUnauthorized)
				_, _ = w.Write(onvif.NotAuthorizedResponse())
				return
			}
		}
	}

	switch operation {
	case onvif.ServiceGetServiceCapabilities, // important for Hass
		onvif.DeviceGetSystemDateAndTime, // important for Hass
		onvif.DeviceSetSystemDateAndTime, // return just OK
		onvif.DeviceGetDiscoveryMode,
		onvif.DeviceGetDNS,
		onvif.DeviceGetHostname,
		onvif.DeviceGetNetworkDefaultGateway,
		onvif.DeviceGetNetworkProtocols,
		onvif.DeviceGetNTP,
		onvif.MediaGetVideoEncoderConfiguration,
		onvif.MediaGetVideoEncoderConfigurations,
		onvif.MediaGetAudioEncoderConfigurations,
		onvif.MediaGetVideoEncoderConfigurationOptions,
		onvif.MediaGetAudioSources,
		onvif.MediaGetAudioSourceConfigurations:
		b = onvif.StaticResponse(operation)

	case onvif.DeviceGetCapabilities:
		// important for Hass: Media section
		b = s.identification.CapabilitiesResponse(s.serviceBaseURL(r))

	case onvif.DeviceGetServices:
		b = onvif.ServicesResponse(s.serviceBaseURL(r))

	case onvif.DeviceGetDeviceInformation:
		// important for Hass: SerialNumber (unique server ID)
		b = s.identification.DeviceInformationResponse(s.authority(r))

	case onvif.DeviceGetScopes:
		b = s.identification.ScopesResponse()

	case onvif.DeviceGetNetworkInterfaces:
		b = networkInterfacesResponse(r)

	case onvif.DeviceSystemReboot:
		if s.channel != "" {
			http.Error(w, "unsupported operation", http.StatusBadRequest)
			return
		}
		b = onvif.StaticResponse(operation)

		time.AfterFunc(time.Second, func() {
			os.Exit(0)
		})

	case onvif.MediaGetVideoSources:
		b = s.mediaSources().SourcesResponse()

	case onvif.MediaGetProfiles:
		// important for Hass: H264 codec, width, height
		b = s.mediaSources().ProfilesResponse()

	case onvif.MediaGetProfile:
		sources := s.mediaSources()
		token, source, ok := s.mediaToken(w, b, "ProfileToken", sources)
		if !ok {
			return
		}
		b = sources.ProfileResponse(token, source)

	case onvif.MediaGetVideoSourceConfigurations:
		// important for Happytime Onvif Client
		b = s.mediaSources().ConfigurationsResponse()

	case onvif.MediaGetVideoSourceConfiguration:
		sources := s.mediaSources()
		_, source, ok := s.mediaToken(w, b, "ConfigurationToken", sources)
		if !ok {
			return
		}
		b = sources.ConfigurationResponse(source)

	case onvif.MediaGetStreamUri:
		token, source, ok := s.mediaToken(w, b, "ProfileToken", s.mediaSources())
		if !ok {
			return
		}
		uri := "rtsp://" + net.JoinHostPort(requestHostname(r), rtsp.Port) + streams.RTSPPath(source, token)
		b = onvif.GetStreamUriResponse(uri)

	case onvif.MediaGetSnapshotUri:
		if s.channel != "" {
			token, _, ok := s.mediaToken(w, b, "ProfileToken", s.mediaSources())
			if !ok {
				return
			}
			b = onvif.GetSnapshotUriResponse(s.serviceBaseURL(r) + deviceSnapshotPath + "?profile=" + url.QueryEscape(token))
		} else {
			token := html.UnescapeString(onvif.FindTagValue(b, "ProfileToken"))
			b = onvif.GetSnapshotUriResponse(s.serviceBaseURL(r) + "/api/frame.jpeg?src=" + url.QueryEscape(token))
		}

	default:
		http.Error(w, "unsupported operation", http.StatusBadRequest)
		log.Warn().Msgf("[onvif] unsupported operation: %s", operation)
		return
	}

	log.Trace().Msgf("[onvif] server response:\n%s", b)

	w.Header().Set("Content-Type", "application/soap+xml; charset=utf-8")
	if _, err = w.Write(b); err != nil {
		log.Error().Err(err).Caller().Send()
	}
}

func (s deviceService) serviceBaseURL(r *http.Request) string {
	scheme := "http"
	if r.TLS != nil {
		scheme = "https"
	}
	return scheme + "://" + s.authority(r)
}

func networkInterfacesResponse(r *http.Request) []byte {
	// Локальный адрес сокета указывает на интерфейс даже при обращении по DNS-имени.
	local, _ := r.Context().Value(http.LocalAddrContextKey).(*net.TCPAddr)
	if local != nil {
		interfaces, _ := net.Interfaces()
		for _, iface := range interfaces {
			if local.Zone != "" && local.Zone != iface.Name && local.Zone != strconv.Itoa(iface.Index) {
				continue
			}
			addrs, _ := iface.Addrs()
			for _, addr := range addrs {
				if ipNet, ok := addr.(*net.IPNet); ok && ipNet.IP.Equal(local.IP) {
					return onvif.GetNetworkInterfacesResponse(iface, ipNet)
				}
			}
		}
	}
	return onvif.StaticResponse(onvif.DeviceGetNetworkInterfaces)
}

func apiOnvif(w http.ResponseWriter, r *http.Request) {
	src := r.URL.Query().Get("src")

	var items []*api.Source

	if src == "" {
		devices, err := onvif.DiscoveryStreamingDevices()
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}

		for _, device := range devices {
			u, err := url.Parse(device.URL)
			if err != nil {
				log.Warn().Str("url", device.URL).Msg("[onvif] broken")
				continue
			}

			if u.Scheme != "http" {
				log.Warn().Str("url", device.URL).Msg("[onvif] unsupported")
				continue
			}

			u.Scheme = "onvif"
			u.User = url.UserPassword("user", "pass")

			if u.Path == onvif.PathDevice {
				u.Path = ""
			}

			items = append(items, &api.Source{
				Name: u.Host,
				URL:  u.String(),
				Info: device.Name + " " + device.Hardware,
			})
		}
	} else {
		client, err := onvif.NewClient(src)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}

		if l := log.Trace(); l.Enabled() {
			b, _ := client.MediaRequest(onvif.MediaGetProfiles)
			l.Msgf("[onvif] src=%s profiles:\n%s", src, b)
		}

		name, err := client.GetName()
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}

		tokens, err := client.GetProfilesTokens()
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}

		for i, token := range tokens {
			items = append(items, &api.Source{
				Name: name + " stream" + strconv.Itoa(i),
				URL:  src + "?subtype=" + token,
			})
		}

		if len(tokens) > 0 && client.HasSnapshots() {
			items = append(items, &api.Source{
				Name: name + " snapshot",
				URL:  src + "?subtype=" + tokens[0] + "&snapshot",
			})
		}
	}

	api.ResponseSources(w, items)
}
