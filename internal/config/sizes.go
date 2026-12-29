// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package config

import (
	"errors"
	"fmt"
	"time"

	"github.com/rhobuild/runpool/v2/internal/capsule"
	"github.com/rhobuild/runpool/v2/internal/config/scalar"
)

func processorsOfJob(text string) (scalar.Processors, error) {
	return enough(scalar.Processors(capsule.Least().Processors), scalar.ParseProcessors)(text)
}

func memoryOfJob(text string) (scalar.Size, error) {
	return enough(scalar.Size(capsule.Least().Memory), scalar.ParseSize)(text)
}

// mostProcesses is the most that Linux takes as the limit of a group, which is as many
// as it can number.
const mostProcesses = 1 << 22

func processesOfJob(text string) (int64, error) {
	n, err := enough(capsule.Least().Processes, scalar.ParseWhole)(text)
	if err == nil && n > mostProcesses {
		return 0, fmt.Errorf("it is over %d, the largest limit that Linux takes", mostProcesses)
	}
	return n, err
}

// enough gives a reader of what a profile gives to a job and to its gateway together,
// which refuses what is too little for both.
func enough[N ~int64](least N, read func(string) (N, error)) func(string) (N, error) {
	return func(text string) (N, error) {
		n, err := read(text)
		if err == nil && n < least {
			return 0, fmt.Errorf("it has to be %v at least, for the job and its gateway together", least)
		}
		return n, err
	}
}

// LongestJob is the longest life that a job may be given. GitHub ends one that is so old.
const LongestJob = 5 * 24 * time.Hour

// timeOfJob takes the longest life of a job. In less than a minute no runner has begun.
func timeOfJob(text string) (time.Duration, error) {
	d, err := scalar.Positive(scalar.ParseDuration)(text)
	if err == nil && (d < time.Minute || d > LongestJob) {
		return 0, errors.New("it has to be from 1m to 120h, which is when GitHub ends any job")
	}
	return d, err
}

// caches refuses a repository that may have more than all of them together, also when
// one of the two is what a silence says.
func (j judge) caches() {
	const all, one = "cacheVolumes.maxSize", "cacheVolumes.maxSizePerRepository"
	c := j.CacheVolumes
	ofAll, saidAll := j.once(all)
	ofOne, saidOne := j.once(one)
	switch {
	case j.refused[all] || c.MaxSizePerRepository <= c.MaxSize: // A maxSizePerRepository that was refused is zero, and over nothing.
	case saidAll && saidOne:
		j.wrong(ofOne, "it is over maxSize, on line %d", ofAll.Place.Line)
	case j.refused["cacheVolumes"]: // The one that is not here may be a name that is written wrong.
	case saidOne:
		j.wrong(ofOne, "it is over maxSize, which is %v when the file does not say it", c.MaxSize)
	case saidAll:
		j.wrong(ofAll, "it is under maxSizePerRepository, which is %v when the file does not say it", c.MaxSizePerRepository)
	}
}
