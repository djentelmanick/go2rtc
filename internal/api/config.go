package api

import (
	"bytes"
	"errors"
	"io"
	"net/http"
	"os"

	"github.com/AlexxIT/go2rtc/internal/app"
	streamsconfig "github.com/AlexxIT/go2rtc/internal/streams/config"
	"github.com/AlexxIT/go2rtc/pkg/onvif"
	"go.yaml.in/yaml/v3"
)

const maxConfigSize = 16 << 20

var configOriginProtection = http.NewCrossOriginProtection()

func configHandler(w http.ResponseWriter, r *http.Request) {
	if app.ConfigPath == "" {
		http.Error(w, "", http.StatusGone)
		return
	}

	switch r.Method {
	case "GET":
		data, err := os.ReadFile(app.ConfigPath)
		if err != nil {
			http.Error(w, "", http.StatusNotFound)
			return
		}
		// https://www.ietf.org/archive/id/draft-ietf-httpapi-yaml-mediatypes-00.html
		Response(w, data, "application/yaml")

	case "POST", "PATCH":
		if err := configOriginProtection.Check(r); err != nil {
			http.Error(w, err.Error(), http.StatusForbidden)
			return
		}
		data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxConfigSize))
		if err != nil {
			status := http.StatusBadRequest
			var limitErr *http.MaxBytesError
			if errors.As(err, &limitErr) {
				status = http.StatusRequestEntityTooLarge
			}
			http.Error(w, err.Error(), status)
			return
		}

		if r.Method == "PATCH" {
			data, err = mergeYAML(app.ConfigPath, data)
			if err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
		}
		if err = validateConfig(data); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}

		if err = os.WriteFile(app.ConfigPath, data, 0644); err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
	}
}

func configDocument(data []byte) (yaml.Node, error) {
	decoder := yaml.NewDecoder(bytes.NewReader(data))
	var doc yaml.Node
	if err := decoder.Decode(&doc); err != nil {
		if errors.Is(err, io.EOF) {
			return doc, nil
		}
		return doc, err
	}
	var next yaml.Node
	if err := decoder.Decode(&next); !errors.Is(err, io.EOF) {
		if err == nil {
			err = errors.New("expected a single YAML document")
		}
		return doc, err
	}
	return doc, nil
}

func validateConfig(data []byte) error {
	doc, err := configDocument(data)
	if err != nil {
		return err
	}
	var raw map[string]any
	if err = doc.Decode(&raw); err != nil {
		return err
	}
	var cfg struct {
		ONVIF   onvif.ServerConfig `yaml:"onvif"`
		Streams map[string]any     `yaml:"streams"`
	}
	if err = doc.Decode(&cfg); err != nil {
		return err
	}
	if _, _, err = streamsconfig.Expand(cfg.Streams); err != nil || len(cfg.ONVIF.Devices) == 0 {
		return err
	}
	var endpoints struct {
		API struct {
			Listen    string `yaml:"listen"`
			TLSListen string `yaml:"tls_listen"`
		} `yaml:"api"`
		RTSP struct {
			Listen string `yaml:"listen"`
		} `yaml:"rtsp"`
	}
	endpoints.API.Listen = ":1984"
	endpoints.RTSP.Listen = ":8554"
	if err = doc.Decode(&endpoints); err != nil {
		return err
	}
	return cfg.ONVIF.ValidateDevices(func(name string) bool {
		_, ok := cfg.Streams[name]
		return ok
	}, endpoints.RTSP.Listen, endpoints.API.Listen, endpoints.API.TLSListen)
}

func mergeYAML(file1 string, yaml2 []byte) ([]byte, error) {
	// Read the contents of the first YAML file
	data1, err := os.ReadFile(file1)
	if err != nil {
		return nil, err
	}

	// Unmarshal the first YAML file into a map
	var config1 map[string]any
	if err = yaml.Unmarshal(data1, &config1); err != nil {
		return nil, err
	}

	// Unmarshal the second YAML document into a map
	var config2 map[string]any
	doc, err := configDocument(yaml2)
	if err != nil {
		return nil, err
	}
	if err = doc.Decode(&config2); err != nil {
		return nil, err
	}

	// Merge the two maps
	config1 = merge(config1, config2)

	// Marshal the merged map into YAML
	return yaml.Marshal(&config1)
}

func merge(dst, src map[string]any) map[string]any {
	if dst == nil {
		return src
	}
	for k, v := range src {
		oldMap, oldOK := dst[k].(map[string]any)
		newMap, newOK := v.(map[string]any)
		if oldOK && newOK {
			v = merge(oldMap, newMap)
		}
		dst[k] = v
	}
	return dst
}
