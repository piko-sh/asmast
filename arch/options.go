// Copyright 2026 PolitePixels Limited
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

// This project stands against fascism, authoritarianism, and all forms of
// oppression. We built this to empower people, not to enable those who would
// strip others of their rights and dignity.

package arch

// Config holds the settings an architecture constructor accepts.
type Config struct {
	// Shared selects the tables for -shared and -dynlink, which reserve extra registers on
	// some architectures.
	Shared bool
}

// Option changes a Config.
type Option func(*Config)

// newConfig applies options to a default Config, skipping nil options.
//
// Takes options ([]Option) which are the options to apply.
//
// Returns Config which holds the result.
func newConfig(options []Option) Config {
	config := Config{Shared: false}
	for _, option := range options {
		if option != nil {
			option(&config)
		}
	}
	return config
}

// WithShared selects the -shared and -dynlink tables.
//
// Takes shared (bool) which is true for -shared or -dynlink.
//
// Returns Option which applies the setting.
func WithShared(shared bool) Option {
	return func(config *Config) {
		config.Shared = shared
	}
}
