package onvif

import (
	"encoding/xml"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"slices"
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

const devicePath = "/onvif_device"

func Init() {
	log = app.GetLogger("onvif")

	var cfg struct {
		API struct {
			Username string `yaml:"username"`
			Password string `yaml:"password"`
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

	var auth *onvif.Auth
	if cfg.RTSP.Username != "" {
		auth = onvif.NewAuth(cfg.RTSP.Username, cfg.RTSP.Password)
	} else if cfg.API.Username != "" {
		auth = onvif.NewAuth(cfg.API.Username, cfg.API.Password)
	}

	streams.HandleFunc("onvif", streamOnvif)

	router := newDeviceRouter(cfg.ONVIF, defaults, auth)
	api.HandleFuncNoAuth("/onvif/", router.serveHTTP)
	api.HandleFuncNoAuth(devicePath, router.serveHTTP)
	api.HandleFuncNoAuth(devicePath+"/", router.serveHTTP)

	// ONVIF client autodiscovery
	api.HandleFunc("api/onvif", apiOnvif)
}

var log zerolog.Logger

type deviceService struct {
	auth           *onvif.Auth
	identification onvif.DeviceIdentification
	routeName      string
	profiles       []string
}

type deviceRouter struct {
	defaultService deviceService
	routes         map[string]deviceService
}

func newDeviceRouter(cfg onvif.ServerConfig, defaults onvif.DeviceIdentification, auth *onvif.Auth) deviceRouter {
	router := deviceRouter{
		defaultService: deviceService{auth: auth, identification: cfg.Identification},
		routes:         make(map[string]deviceService, len(cfg.Routes)),
	}
	for name, route := range cfg.Routes {
		identification, err := route.Identification(name, defaults, cfg.Identification)
		if err != nil {
			log.Warn().Err(err).Str("route", name).Msg("[onvif] invalid identification")
			continue
		}
		for _, profile := range route.Profiles {
			if streams.Get(profile) == nil {
				log.Warn().Str("route", name).Str("profile", profile).Msg("[onvif] stream not found")
			}
		}
		router.routes[name] = deviceService{
			auth: auth, identification: identification,
			routeName: name, profiles: route.Profiles,
		}
	}
	return router
}

func (d deviceRouter) serveHTTP(w http.ResponseWriter, r *http.Request) {
	path := r.URL.EscapedPath()
	for _, prefix := range []string{devicePath, onvif.PathDevice, onvif.PathMedia} {
		name, ok := strings.CutPrefix(r.URL.Path, prefix+"/")
		if !ok {
			continue
		}
		if name == "" && prefix != devicePath && path == prefix+"/" {
			break
		}
		if service, exists := d.routes[name]; exists && path == prefix+"/"+name {
			service.serveHTTP(w, r)
		} else {
			http.NotFound(w, r)
		}
		return
	}
	if path == devicePath || strings.HasPrefix(path, "/onvif/") {
		d.defaultService.serveHTTP(w, r)
		return
	}
	http.NotFound(w, r)
}

func (s deviceService) profileNames() []string {
	if s.profiles == nil {
		return streams.GetAllNames()
	}
	names := make([]string, 0, len(s.profiles))
	for _, profile := range s.profiles {
		if streams.Get(profile) != nil {
			names = append(names, profile)
		}
	}
	return names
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
	const maxSOAPRequest = 1 << 20
	b, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxSOAPRequest))
	if err != nil {
		var limitErr *http.MaxBytesError
		if errors.As(err, &limitErr) {
			http.Error(w, "SOAP request too large", http.StatusRequestEntityTooLarge)
			return
		}
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	operation := onvif.GetRequestAction(b)
	if operation == "" {
		http.Error(w, "malformed request body", http.StatusBadRequest)
		return
	}

	log.Trace().Msgf("[onvif] server request %s %s:\n%s", r.Method, r.RequestURI, b)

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
		deviceURL, mediaURL := s.serviceURLs(r)
		b = s.identification.CapabilitiesResponseAt(deviceURL, mediaURL)

	case onvif.DeviceGetServices:
		deviceURL, mediaURL := s.serviceURLs(r)
		b = onvif.ServicesResponseAt(deviceURL, mediaURL)

	case onvif.DeviceGetDeviceInformation:
		// important for Hass: SerialNumber (unique server ID)
		serial := r.Host
		if s.routeName != "" {
			// Оба пути дают один ID при обращении к одному адресу шлюза.
			serial += devicePath + "/" + s.routeName
		}
		b = s.identification.DeviceInformationResponse(serial)

	case onvif.DeviceGetScopes:
		b = s.identification.ScopesResponse()

	case onvif.DeviceGetNetworkInterfaces:
		b = networkInterfacesResponse(r)

	case onvif.DeviceSystemReboot:
		if s.profiles != nil {
			http.Error(w, "unsupported operation", http.StatusBadRequest)
			return
		}
		b = onvif.StaticResponse(operation)

		time.AfterFunc(time.Second, func() {
			os.Exit(0)
		})

	case onvif.MediaGetVideoSources:
		b = onvif.GetVideoSourcesResponse(s.profileNames())

	case onvif.MediaGetProfiles:
		// important for Hass: H264 codec, width, height
		b = onvif.GetProfilesResponse(s.profileNames())

	case onvif.MediaGetProfile:
		b = s.profileResponse(w, b, "ProfileToken", onvif.GetProfileResponse)

	case onvif.MediaGetVideoSourceConfigurations:
		// important for Happytime Onvif Client
		b = onvif.GetVideoSourceConfigurationsResponse(s.profileNames())

	case onvif.MediaGetVideoSourceConfiguration:
		b = s.profileResponse(w, b, "ConfigurationToken", onvif.GetVideoSourceConfigurationResponse)

	case onvif.MediaGetOSDs:
		var request struct {
			Token *string `xml:"Body>GetOSDs>VideoSourceConfigurationToken"`
		}
		if err := xml.Unmarshal(b, &request); err != nil {
			http.Error(w, "malformed request body", http.StatusBadRequest)
			return
		}
		if request.Token != nil && !s.hasProfile(*request.Token) {
			w.Header().Set("Content-Type", "application/soap+xml; charset=utf-8")
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write(onvif.NoConfigResponse())
			return
		}
		b = onvif.StaticResponse(operation)

	case onvif.MediaGetStreamUri:
		host, _, err := net.SplitHostPort(r.Host)
		if err != nil {
			host = r.Host // in case of Host without port
		}

		b = s.profileResponse(w, b, "ProfileToken", func(token string) []byte {
			// Экранирование сохраняет символы % и / в имени потока.
			uri := "rtsp://" + net.JoinHostPort(strings.Trim(host, "[]"), rtsp.Port) + "/" + url.PathEscape(token)
			return onvif.GetStreamUriResponse(uri)
		})

	case onvif.MediaGetSnapshotUri:
		b = s.profileResponse(w, b, "ProfileToken", func(token string) []byte {
			uri := serviceBaseURL(r) + api.BasePath() + "/api/frame.jpeg?src=" + url.QueryEscape(token)
			return onvif.GetSnapshotUriResponse(uri)
		})

	default:
		http.Error(w, "unsupported operation", http.StatusBadRequest)
		log.Warn().Msgf("[onvif] unsupported operation: %s", operation)
		log.Debug().Msgf("[onvif] unsupported request:\n%s", b)
		return
	}

	if b == nil {
		return
	}
	log.Trace().Msgf("[onvif] server response:\n%s", b)

	w.Header().Set("Content-Type", "application/soap+xml; charset=utf-8")
	if _, err = w.Write(b); err != nil {
		log.Error().Err(err).Caller().Send()
	}
}

func (s deviceService) profileResponse(w http.ResponseWriter, body []byte, tag string, response func(string) []byte) []byte {
	var request struct {
		Body struct {
			Operation struct {
				ProfileToken       string
				ConfigurationToken string
			} `xml:",any"`
		}
	}
	if err := xml.Unmarshal(body, &request); err != nil {
		http.Error(w, "malformed request body", http.StatusBadRequest)
		return nil
	}
	token := request.Body.Operation.ProfileToken
	if tag == "ConfigurationToken" {
		token = request.Body.Operation.ConfigurationToken
	}
	if s.profiles != nil && !s.hasProfile(token) {
		http.Error(w, "unknown "+tag, http.StatusBadRequest)
		return nil
	}
	return response(token)
}

func (s deviceService) hasProfile(token string) bool {
	return (s.profiles == nil || slices.Contains(s.profiles, token)) && streams.Get(token) != nil
}

func (s deviceService) serviceURLs(r *http.Request) (string, string) {
	base := serviceBaseURL(r)
	suffix := ""
	if s.routeName != "" {
		suffix = "/" + s.routeName
	}
	if r.URL.Path == devicePath+suffix {
		// Короткий адрес обслуживает оба сервиса.
		endpoint := base + devicePath + suffix
		return endpoint, endpoint
	}
	return base + onvif.PathDevice + suffix, base + onvif.PathMedia + suffix
}

func serviceBaseURL(r *http.Request) string {
	scheme := "http"
	if r.TLS != nil {
		scheme = "https"
	}
	return scheme + "://" + r.Host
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
