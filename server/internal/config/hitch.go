package config

import (
	"errors"
	"fmt"
	"net"
	"net/url"
	"strconv"
	"strings"

	hitch "github.com/anaregdesign/hitch/sdk"
)

func keyspaceName(raw string) (string, error) {
	if !hitch.ValidKeyspace(raw) {
		return "", errors.New("must be a canonical Hitch keyspace name")
	}
	return raw, nil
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
		endpoint, err := url.Parse(origin)
		if err != nil || endpoint.Scheme != "https" || endpoint.User != nil || endpoint.Path != "" ||
			endpoint.String() != origin || strings.ContainsAny(origin, "?#") {
			return nil, fmt.Errorf("seed Store %d must have an HTTPS origin without user info, path, query or fragment", id)
		}
		host, portText, err := net.SplitHostPort(endpoint.Host)
		port, portErr := strconv.ParseUint(portText, 10, 16)
		if err != nil || host == "" || portErr != nil || port == 0 || origins[origin] {
			return nil, fmt.Errorf("seed Store %d must have a distinct origin with an explicit port", id)
		}
		ids[id], origins[origin] = true, true
		seeds = append(seeds, hitch.SeedStore{StoreID: id, Origin: origin})
	}
	return seeds, nil
}
