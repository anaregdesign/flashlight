package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/url"
	"strconv"
	"strings"

	hitch "github.com/anaregdesign/hitch/sdk"
)

func parseDatabases(raw string) ([]string, error) {
	var names []string
	if err := json.Unmarshal([]byte(raw), &names); err != nil || len(names) == 0 {
		return nil, errors.New("expected a nonempty JSON array of database names")
	}
	seen := make(map[string]bool, len(names))
	for _, name := range names {
		if _, err := keyspaceName(name); err != nil {
			return nil, err
		}
		if seen[name] {
			return nil, errors.New("duplicate database")
		}
		seen[name] = true
	}
	return names, nil
}

func keyspaceName(raw string) (string, error) {
	if !hitch.ValidKeyspace(raw) {
		return "", errors.New("must be a canonical Hitch keyspace name")
	}
	return raw, nil
}

type HitchMode string

const (
	Direct  HitchMode = "direct"
	Gateway HitchMode = "gateway"
)

func parseHitchMode(raw string) (HitchMode, error) {
	mode := HitchMode(raw)
	if mode != Direct && mode != Gateway {
		return "", errors.New("unknown Hitch connection mode")
	}
	return mode, nil
}

func hitchOrigin(raw string) (*url.URL, error) {
	endpoint, err := url.Parse(raw)
	if err != nil || endpoint.Scheme != "https" || endpoint.Hostname() == "" || endpoint.User != nil ||
		endpoint.Path != "" || endpoint.String() != raw || strings.ContainsAny(raw, "?#,") ||
		strings.HasSuffix(endpoint.Host, ":") {
		return nil, errors.New("expected an HTTPS origin without user info, path, query or fragment")
	}
	if port := endpoint.Port(); port != "" {
		_, _, splitErr := net.SplitHostPort(endpoint.Host)
		n, err := strconv.ParseUint(port, 10, 16)
		if splitErr != nil || err != nil || n == 0 {
			return nil, errors.New("invalid HTTPS host or port")
		}
	}
	return endpoint, nil
}

func gatewayOrigin(raw string) (string, error) {
	_, err := hitchOrigin(raw)
	return raw, err
}

func seedStores(raw string) ([]hitch.SeedStore, error) {
	items := strings.Split(raw, ",")
	if len(items) != 3 {
		return nil, errors.New("must list exactly three seed Stores")
	}
	seeds := make([]hitch.SeedStore, 0, len(items))
	ids, origins := make(map[uint64]bool), make(map[string]bool)
	for _, item := range items {
		idText, origin, ok := strings.Cut(item, "=")
		id, err := strconv.ParseUint(idText, 10, 64)
		if !ok || err != nil || id == 0 || ids[id] || strconv.FormatUint(id, 10) != idText {
			return nil, errors.New("seed Store IDs must be distinct canonical positive integers")
		}
		endpoint, err := hitchOrigin(origin)
		if err != nil {
			return nil, fmt.Errorf("seed Store %d: %w", id, err)
		}
		if endpoint.Port() == "" || origins[strings.ToLower(origin)] {
			return nil, fmt.Errorf("seed Store %d must have a distinct origin with an explicit port", id)
		}
		ids[id], origins[strings.ToLower(origin)] = true, true
		seeds = append(seeds, hitch.SeedStore{StoreID: id, Origin: origin})
	}
	return seeds, nil
}
