package config

import (
	"bytes"
	"fmt"
	"io"
	"net"
	"regexp"
	"strconv"
	"time"

	"gopkg.in/yaml.v3"
)

var routeIDPattern = regexp.MustCompile(`^[A-Za-z0-9_.-]{1,64}$`)
var clientIDPattern = regexp.MustCompile(`^[A-Za-z0-9-]{1,63}$`)

type Common struct {
	LogFormat       string
	LogLevel        string
	MetricsListen   string
	ShutdownTimeout time.Duration
}

func DecodeYAMLStrict(data []byte, out any) error {
	decoder := yaml.NewDecoder(bytes.NewReader(data))
	decoder.KnownFields(true)
	if err := decoder.Decode(out); err != nil {
		return err
	}
	var extra any
	if err := decoder.Decode(&extra); err != io.EOF {
		if err == nil {
			return fmt.Errorf("configuration must contain exactly one YAML document")
		}
		return err
	}
	return nil
}

func ValidateRouteID(route string) error {
	if !routeIDPattern.MatchString(route) {
		return fmt.Errorf("invalid route id %q: use 1-64 chars from A-Z, a-z, 0-9, _, . or -", route)
	}
	return nil
}

func ValidateClientID(id string) error {
	if !clientIDPattern.MatchString(id) {
		return fmt.Errorf("invalid client id %q: use 1-63 chars from A-Z, a-z, 0-9 or -", id)
	}
	return nil
}

func ValidateTCPAddress(addr string) error {
	return validateHostPort(addr, false)
}

func ValidateListenAddress(addr string) error {
	return validateHostPort(addr, true)
}

func ValidateUDPAddress(addr string) error {
	return validateHostPort(addr, true)
}

func validateHostPort(addr string, allowEmptyHost bool) error {
	host, portText, err := net.SplitHostPort(addr)
	if err != nil {
		return fmt.Errorf("invalid address %q: %w", addr, err)
	}
	if host == "" && !allowEmptyHost {
		return fmt.Errorf("invalid address %q: host is required", addr)
	}
	port, err := strconv.Atoi(portText)
	if err != nil || port < 1 || port > 65535 {
		return fmt.Errorf("invalid address %q: port must be 1-65535", addr)
	}
	return nil
}

func ValidateLogFormat(v string) error {
	switch v {
	case "text", "json":
		return nil
	default:
		return fmt.Errorf("invalid log format %q", v)
	}
}

func ValidateLogLevel(v string) error {
	switch v {
	case "debug", "info", "warn", "error":
		return nil
	default:
		return fmt.Errorf("invalid log level %q", v)
	}
}
