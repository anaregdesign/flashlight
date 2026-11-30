// Package config reads Flashlight's process configuration from the environment.
package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// Lookup follows os.LookupEnv and distinguishes missing and empty variables.
type Lookup func(string) (string, bool)

type variable[T any] struct {
	name     string
	meaning  string
	parse    func(string) (T, error)
	fallback T
	required bool
}

type environment struct {
	lookup Lookup
	err    error
}

func read[T any](env *environment, setting variable[T]) T {
	var zero T
	if env.err != nil {
		return zero
	}
	raw, exists := env.lookup(setting.name)
	if !exists {
		if setting.required {
			env.err = fmt.Errorf("%s is required (%s)", setting.name, setting.meaning)
		}
		return setting.fallback
	}
	value, err := setting.parse(raw)
	if err != nil {
		env.err = fmt.Errorf("%s: %w (%s)", setting.name, err, setting.meaning)
	}
	return value
}

func nonempty(raw string) (string, error) {
	if strings.TrimSpace(raw) == "" {
		return "", errors.New("must not be empty or whitespace")
	}
	return raw, nil
}

func readinessURL(raw string) (*url.URL, error) {
	value, err := url.Parse(raw)
	if err != nil || value.Scheme != "https" || value.Hostname() == "" || value.User != nil ||
		value.EscapedPath() != "/readyz" || value.RawQuery != "" || value.ForceQuery || strings.Contains(raw, "#") {
		return nil, errors.New("must be an HTTPS URL with a host and /readyz path, without user info, query, or fragment")
	}
	return value, nil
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
