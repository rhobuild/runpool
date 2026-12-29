// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

// Package v1 translates a configuration of Runpool 1.x into one of this version.
//
// A value whose meaning changed is written as what it meant, and each one that 1.x has by itself is
// written too, so no default of this version takes its place. It reads that file alone, and repeats
// nothing of it that may be a secret.
package v1

import (
	"bytes"
	"fmt"
	"time"

	"github.com/rhobuild/runpool/v2/internal/config"
	"github.com/rhobuild/runpool/v2/internal/config/document"
	"github.com/rhobuild/runpool/v2/internal/config/scalar"
)

// Translate gives the configuration of this version that asks for what a file of 1.x asked for, on a
// machine of this architecture. Look is what a person has to look at, and gone has one entry for each place
// of a field that this version does not have, by its path with no number of an item. The error is
// document.Problems, with all that 1.x does not read in the file or that cannot be read for certain, and
// then there is no translation of the rest.
func Translate(top document.Value, architecture string) (file []byte, look, gone document.Problems, err error) {
	o := open(top)
	t := &translation{old: o, architecture: architecture}
	f := config.File{
		Isolation: config.None,
		Reserve:   t.reserve(),
		CacheVolumes: config.CacheVolumes{
			MaxSize:              t.size("cache.global.maxManagedBytes", 150<<30),
			MaxSizePerRepository: t.size("cache.defaults.repositoryMaxBytes", 15<<30),
			UnusedFor:            t.atMost("cache.defaults.unusedTTL", 720*time.Hour, scalar.MostTime, span),
		},
		History: config.History{MaxAge: t.atMost("retention.leaseHistory", 2160*time.Hour, scalar.MostTime, orForever)},
		Log: config.Log{
			Level:  config.LogLevel(t.word("observability.log.level", "info", "debug", "warn", "error")),
			Format: config.LogFormat(t.word("observability.log.format", "json", "text")),
		},
	}
	t.network(&f)
	t.targets(&f)
	if wrong := o.refused(); len(wrong) > 0 {
		return nil, nil, nil, wrong
	}
	t.look.Sort()
	var text bytes.Buffer
	if err := layout.Execute(&text, f); err != nil {
		return nil, nil, nil, err
	}
	return text.Bytes(), t.look, o.gone(), nil
}

type translation struct {
	*old
	architecture string
	look         document.Problems
}

// tell has a person look at a thing of the old file.
func (t *translation) tell(at document.Value, what string, values ...any) {
	t.look = append(t.look, document.Problem{Place: at.Place, Field: at.Field, What: fmt.Sprintf(what, values...)})
}
