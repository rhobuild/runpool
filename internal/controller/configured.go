// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package controller

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/rhobuild/runpool/v2/internal/config"
	"github.com/rhobuild/runpool/v2/internal/runners"
	"github.com/rhobuild/runpool/v2/internal/state"
)

// Configured is the configuration as it is now, which a controller reads when it starts. One that runs
// goes on by what it read then.
type Configured struct {
	Path    string
	File    *config.File   // nil when it is refused
	Refused error          // why
	Files   []config.Files // of its profiles, as its ReadFiles gives them
}

// Attention gives what needs a person in the configuration, after what a reading told: that no controller
// would start with it, or that one would give no job to a profile, on a machine that has as much as the
// engine last said. A profile of which the reading tells is not told again.
func (c Configured) Attention(told []Attention, e state.Engine) []Attention {
	tells := func(about string, why error) {
		if !slices.ContainsFunc(told, func(a Attention) bool { return a.Code == configInvalid && strings.EqualFold(a.About, about) }) {
			told = append(told, Attention{Code: configInvalid, About: about, Message: oneLine(why)})
		}
	}
	if c.Refused != nil {
		tells(c.Path, fmt.Errorf("no controller starts with this configuration, and one that runs goes on by what it read before: %w", c.Refused))
		return told
	}
	for i, p := range c.File.Profiles {
		var never error
		if why := c.never(p, e); why != "" {
			never = errors.New("it can never run on this machine: " + why)
		}
		if err := errors.Join(never, c.Files[i].Err); err != nil {
			tells(p.Name, fmt.Errorf("a controller that starts with this configuration begins no job of this profile, and one that runs goes on by what it read before: %w", err))
		}
	}
	return told
}

// never says why no runner of a profile could ever start on the machine of an engine, as a controller does
// there, or nothing. Nobody knows it before the engine was seen.
func (c Configured) never(p config.Profile, e state.Engine) string {
	if e.Name == "" {
		return ""
	}
	var noSwap error
	if e.SwapError != "" {
		noSwap = errors.New(e.SwapError)
	}
	return runners.Never(sizeOf(p), runners.Resources(e.Capacity), reserved(c.File), noSwap)
}

// NotStarted is what needs a person where no controller ever began, by why there is no state.
func NotStarted(none error) []Attention {
	return []Attention{{Code: controllerStopped, Message: oneLine(none)}}
}
