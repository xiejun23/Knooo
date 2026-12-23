package studio

import (
	"errors"
	"fmt"
	"maps"
	"strings"

	"github.com/xiejun23/Knooo/internal/distill"
)

func validEndpointProtocol(protocol string) bool {
	switch protocol {
	case "chat", "responses", "anthropic", "gemini":
		return true
	}
	return false
}

func endpointProtocol(config distill.Config) string {
	switch config.Provider {
	case "openai", "compatible", "gateway":
		return "chat"
	}
	return strings.TrimPrefix(config.Provider, "gateway-")
}

// Keep the default in the original fields so existing callers still use a single endpoint.
func (profile modelConnection) endpoints(config distill.Config) map[string]string {
	addresses := make(map[string]string, len(profile.OtherEndpoints)+1)
	maps.Copy(addresses, profile.OtherEndpoints)
	addresses[endpointProtocol(config)] = config.BaseURL
	return addresses
}

func (profile modelConnection) atEndpoint(protocol, base string) modelConnection {
	profile.BaseURL = base
	profile.OtherEndpoints = nil
	if profile.Preset == "gateway" {
		profile.GatewayAPI = protocol
	} else {
		profile.APIProtocol = protocol
	}
	return profile
}

func (profile modelConnection) normalizeOtherEndpoints(primary distill.Config) error {
	for protocol, address := range profile.OtherEndpoints {
		if !validEndpointProtocol(protocol) || protocol == endpointProtocol(primary) {
			return errors.New("端点协议无效或与默认端点重复")
		}
		if strings.TrimSpace(address) == "" || len(address) > 500 {
			return errors.New("请检查额外端点的 API 地址")
		}
		config, err := profile.atEndpoint(protocol, address).validatedConfig("")
		if err != nil {
			return fmt.Errorf("%s 端点：%w", protocol, err)
		}
		profile.OtherEndpoints[protocol] = config.BaseURL
	}
	return nil
}
