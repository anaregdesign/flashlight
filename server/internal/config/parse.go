package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/netip"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/anaregdesign/flashlight/sdks/go"
	"github.com/anaregdesign/flashlight/sdks/go/direct/document"
	"github.com/anaregdesign/flashlight/sdks/go/direct/management"
)

func nonempty(raw string) (string, error) {
	if strings.TrimSpace(raw) == "" {
		return "", errors.New("must not be empty or whitespace")
	}
	return raw, nil
}

func parseListenAddr(raw string) (string, error) {
	_, port, err := net.SplitHostPort(raw)
	n, portErr := strconv.ParseUint(port, 10, 16)
	if err != nil || portErr != nil || n == 0 || strings.ContainsAny(raw, " \t\r\n") {
		return "", errors.New("expected host and numeric port between 1 and 65535")
	}
	return raw, nil
}

func duration(raw string) (time.Duration, error) {
	value, err := time.ParseDuration(raw)
	if err != nil || value <= 0 {
		return 0, errors.New("must be a positive Go duration, such as 15s")
	}
	return value, nil
}

func decimal(minimum, maximum int64) func(string) (int64, error) {
	return func(raw string) (int64, error) {
		unsigned, err := strconv.ParseUint(raw, 10, 63)
		value := int64(unsigned)
		if err != nil || value < minimum || value > maximum {
			return 0, fmt.Errorf("must be a decimal integer from %d to %d", minimum, maximum)
		}
		return value, nil
	}
}

func count(maximum int) func(string) (int, error) {
	parse := decimal(1, int64(maximum))
	return func(raw string) (int, error) {
		value, err := parse(raw)
		return int(value), err
	}
}

func jsonArray[T any](raw string) ([]T, error) {
	var values []T
	decoder := json.NewDecoder(strings.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&values); err != nil || values == nil {
		return nil, errors.New("must be a JSON array with valid entries")
	}
	if _, err := decoder.Token(); err != io.EOF {
		return nil, errors.New("must contain exactly one JSON array")
	}
	return values, nil
}

func parseNamespaces(raw string) ([]string, error) {
	var names []string
	if err := json.Unmarshal([]byte(raw), &names); err != nil || len(names) == 0 {
		return nil, errors.New("expected a nonempty JSON array of namespace names")
	}
	seen := make(map[string]bool, len(names))
	for _, name := range names {
		if _, err := keyspaceName(name); err != nil {
			return nil, err
		}
		if seen[name] {
			return nil, errors.New("duplicate namespace")
		}
		seen[name] = true
	}
	return names, nil
}

func parseWorkloads(raw string) (Workloads, error) {
	var selected Workloads
	for _, name := range strings.Split(raw, ",") {
		switch name {
		case "ttl":
			if selected.TTL {
				return Workloads{}, errors.New("duplicate workload")
			}
			selected.TTL = true
		case "projection":
			if selected.Projection {
				return Workloads{}, errors.New("duplicate workload")
			}
			selected.Projection = true
		default:
			return Workloads{}, fmt.Errorf("unknown or empty workload %q", name)
		}
	}
	if !selected.Selected() {
		return Workloads{}, errors.New("at least one workload is required")
	}
	return selected, nil
}

func keyspaceName(raw string) (string, error) {
	return sdk.NamespaceKeyspace(raw)
}

func parseTTL(raw string) ([]string, error) {
	names, err := jsonArray[string](raw)
	if err != nil {
		return nil, err
	}
	return names, document.ValidateTTL(names)
}

func parseFeed(raw string) (*document.ChangeFeed, error) {
	var f document.ChangeFeed
	d := json.NewDecoder(strings.NewReader(raw))
	d.DisallowUnknownFields()
	if d.Decode(&f) != nil {
		return nil, errors.New("expected a change feed object")
	}
	if _, err := d.Token(); err != io.EOF {
		return nil, errors.New("unexpected trailing data")
	}
	return &f, f.Validate(nil)
}

func localMetrics(raw string) (string, error) {
	a, err := netip.ParseAddrPort(raw)
	if err != nil || !a.Addr().IsLoopback() || a.Addr().Zone() != "" || a.Port() == 0 {
		return "", errors.New("expected numeric loopback IP and nonzero port")
	}
	return a.String(), nil
}

func absoluteFile(raw string) (string, error) {
	if !filepath.IsAbs(raw) || filepath.Clean(raw) != raw || filepath.Dir(raw) == raw {
		return "", errors.New("expected a clean absolute file path")
	}
	return raw, nil
}

func parseResume(raw string) (bool, error) {
	switch raw {
	case "true":
		return true, nil
	case "false":
		return false, nil
	default:
		return false, errors.New("expected true or false")
	}
}

func parsePrincipal(raw string) (string, error) {
	if !management.ValidPrincipal(raw) {
		return "", errors.New("invalid coordinator ID")
	}
	return raw, nil
}

func parseConsumer(raw string) (string, error) {
	if !document.ValidMessagingName(raw) {
		return "", errors.New("invalid worker name")
	}
	return raw, nil
}

func parsePartition(raw string) (int, error) {
	n, err := decimal(0, document.MaxProjectionPartitions-1)(raw)
	return int(n), err
}
