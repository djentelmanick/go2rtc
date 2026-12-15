package onvif

import (
	"encoding/xml"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestProfilesShareVideoSource(t *testing.T) {
	sources := VideoSources{"entrance": {"entrance", "entrance_sub"}}
	type configuration struct {
		Token    string `xml:"token,attr"`
		Source   string `xml:"SourceToken"`
		UseCount int    `xml:"UseCount"`
	}
	type profile struct {
		Token         string        `xml:"token,attr"`
		Configuration configuration `xml:"VideoSourceConfiguration"`
	}
	var result struct {
		Profiles       []profile       `xml:"Body>GetProfilesResponse>Profiles"`
		Profile        profile         `xml:"Body>GetProfileResponse>Profile"`
		Configurations []configuration `xml:"Body>GetVideoSourceConfigurationsResponse>Configurations"`
		Configuration  configuration   `xml:"Body>GetVideoSourceConfigurationResponse>Configuration"`
		Sources        []struct {
			Token string `xml:"token,attr"`
		} `xml:"Body>GetVideoSourcesResponse>VideoSources"`
	}
	for _, response := range [][]byte{
		sources.ProfilesResponse(), sources.ProfileResponse("entrance_sub", "entrance"),
		sources.ConfigurationsResponse(), sources.ConfigurationResponse("entrance"), sources.SourcesResponse(),
	} {
		require.NoError(t, xml.Unmarshal(response, &result))
	}
	shared := configuration{Token: "entrance", Source: "entrance", UseCount: 2}
	require.Len(t, result.Sources, 1)
	require.Equal(t, "entrance", result.Sources[0].Token)
	require.Equal(t, []configuration{shared}, result.Configurations)
	require.Equal(t, shared, result.Configuration)
	require.Equal(t, []profile{{"entrance", shared}, {"entrance_sub", shared}}, result.Profiles)
	require.Equal(t, profile{"entrance_sub", shared}, result.Profile)
}
