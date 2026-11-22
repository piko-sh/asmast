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

package asmast

import (
	"errors"
)

var (
	// ErrNoArchitecture reports that neither the options nor the file name specify a target.
	ErrNoArchitecture = errors.New("asmast: no architecture given or implied by the file name")

	// ErrInvalidOption is returned when an option has an invalid value.
	ErrInvalidOption = errors.New("asmast: invalid option")

	// ErrInputTooLarge reports that the top-level file exceeds the size limit.
	ErrInputTooLarge = errors.New("asmast: input exceeds the maximum file size")

	// ErrRead reports a failure to read or close the source file or to prepare or close the
	// include sandboxes.
	ErrRead = errors.New("asmast: cannot read file")

	// ErrCancelled identifies cancellation during preprocessing or before parsing begins.
	// The returned error also wraps the context's cause.
	ErrCancelled = errors.New("asmast: parse cancelled")
)
