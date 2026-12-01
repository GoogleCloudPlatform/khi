// Copyright 2024 Google LLC
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//     http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

// Package flag provides helper functions to parse command-line arguments and environment variables.
// It mirrors the standard library flag package while supporting environment variables as a fallback and dumping resolved flag values.
// Package-level helpers operate on shared global state and are not safe for concurrent use.
package flag

import (
	"context"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"strconv"
	"strings"
)

var (
	flagParsed       bool
	flagParsers      []FlagParser
	flagValueDumpers []FlagValueDumper
	envFalsyValues   = map[string]struct{}{
		"false": {},
	}
)

// FlagParser parses a registered flag value from command-line arguments or environment variables.
type FlagParser func() error

// FlagValueDumper returns a formatted string representation of a registered flag value.
type FlagValueDumper func() string

// Parse parses command-line flags and resolves any fallback environment variables.
// It runs registered parsers in registration order, stops on the first error, and sets Parsed to true only when all parsers succeed.
func Parse() error {
	flag.Parse()
	for _, parser := range flagParsers {
		if err := parser(); err != nil {
			return err
		}
	}
	flagParsed = true
	return nil
}

// Parsed reports whether Parse has completed without error since startup or the last Reset.
func Parsed() bool {
	return flagParsed
}

// Reset clears all registered flag parsers and value dumpers and resets parsed state.
// It does not reset stdlib flag.CommandLine.
func Reset() {
	flagParsed = false
	flagParsers = nil
	flagValueDumpers = nil
}

// DumpAll logs all registered flag names and their resolved values.
func DumpAll(ctx context.Context) {
	var builder strings.Builder
	for _, dumper := range flagValueDumpers {
		builder.WriteString(dumper())
		builder.WriteByte('\n')
	}
	slog.InfoContext(ctx, builder.String())
}

// PrintDefaults prints usage defaults for all registered command-line flags.
func PrintDefaults() {
	flag.PrintDefaults()
}

// String defines a string flag with the specified name, default value, and usage string, falling back to envKey when omitted on the command line.
// Environment variables are ignored when envKey is empty.
func String(name string, value string, usage string, envKey string) *string {
	cmdValue := flag.String(name, value, formatUsageWithEnvKey(usage, envKey))
	return registerFlag(name, value, envKey, cmdValue, func(envValue string) (string, error) {
		return envValue, nil
	})
}

// Bool defines a bool flag with the specified name, default value, and usage string, falling back to envKey when omitted on the command line.
// Environment variables are ignored when envKey is empty; when set, case-insensitive "false" evaluates to false and any other value (including "") evaluates to true.
func Bool(name string, value bool, usage string, envKey string) *bool {
	cmdValue := flag.Bool(name, value, formatUsageWithEnvKey(usage, envKey))
	return registerFlag(name, value, envKey, cmdValue, func(envValue string) (bool, error) {
		if _, found := envFalsyValues[strings.ToLower(envValue)]; found {
			return false, nil
		}
		return true, nil
	})
}

// Int defines an int flag with the specified name, default value, and usage string, falling back to envKey when omitted on the command line.
// Environment variables are ignored when envKey is empty.
func Int(name string, value int, usage string, envKey string) *int {
	cmdValue := flag.Int(name, value, formatUsageWithEnvKey(usage, envKey))
	return registerFlag(name, value, envKey, cmdValue, func(envValue string) (int, error) {
		intEnv, err := strconv.Atoi(envValue)
		if err != nil {
			return 0, fmt.Errorf("failed to parse int environment variable %q for flag %q: %w", envKey, name, err)
		}
		return intEnv, nil
	})
}

// Float64 defines a float64 flag with the specified name, default value, and usage string, falling back to envKey when omitted on the command line.
// Environment variables are ignored when envKey is empty.
func Float64(name string, value float64, usage string, envKey string) *float64 {
	cmdValue := flag.Float64(name, value, formatUsageWithEnvKey(usage, envKey))
	return registerFlag(name, value, envKey, cmdValue, func(envValue string) (float64, error) {
		floatEnv, err := strconv.ParseFloat(envValue, 64)
		if err != nil {
			return 0, fmt.Errorf("failed to parse float64 environment variable %q for flag %q: %w", envKey, name, err)
		}
		return floatEnv, nil
	})
}

func registerFlag[T any](name string, defaultValue T, envKey string, cmdValue *T, parseEnv func(string) (T, error)) *T {
	result := defaultValue
	resultPtr := &result
	flagParsers = append(flagParsers, func() error {
		if isProvidedFromCommandLineArgs(name) {
			*resultPtr = *cmdValue
			return nil
		}
		if envValue, found := lookupEnvValue(envKey); found {
			parsedValue, err := parseEnv(envValue)
			if err != nil {
				return err
			}
			*resultPtr = parsedValue
		}
		return nil
	})
	flagValueDumpers = append(flagValueDumpers, func() string {
		return fmt.Sprintf("%s: %v", name, *resultPtr)
	})
	return resultPtr
}

func formatUsageWithEnvKey(usage string, envKey string) string {
	if envKey == "" {
		return usage
	}
	return fmt.Sprintf("%s [environment variable key: \"%s\"]", usage, envKey)
}

func isProvidedFromCommandLineArgs(flagName string) bool {
	found := false
	flag.Visit(func(f *flag.Flag) {
		if f.Name == flagName {
			found = true
		}
	})
	return found
}

func lookupEnvValue(envKey string) (string, bool) {
	if envKey == "" {
		return "", false
	}
	return os.LookupEnv(envKey)
}
