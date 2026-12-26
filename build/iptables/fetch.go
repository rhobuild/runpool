// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package iptables

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"time"

	"github.com/rhobuild/runpool/v2/check/again"
)

// maxArchive is more than any of the archives has, and stops an address that
// never ends its answer.
const maxArchive = 16 << 20

// fetchTime is how long one address has to give its whole answer. The job of ci
// asks the four authors twice, for the program and for its sources: when all of
// them hang, the mirror still leaves it three of its eleven minutes.
const fetchTime = time.Minute

// fetch gives the archive of a source, from its author or from the mirror, and
// no other bytes than those of its checksum.
func fetch(ctx context.Context, client *http.Client, s Source) (body []byte, err error) {
	err = again.Do(ctx, tell, func(ctx context.Context) error {
		var failures []error
		for _, address := range []string{s.URL, mirror + s.Archive()} {
			got, err := download(ctx, client, address)
			if err == nil {
				err = isSum(got, s.SHA256)
			}
			if err == nil {
				body = got
				return nil
			}
			failures = append(failures, fmt.Errorf("%s: %w", address, err))
		}
		return errors.Join(failures...)
	})
	if err != nil {
		return nil, fmt.Errorf("fetch %s %s: %w", s.Name, s.Version, err)
	}
	return body, nil
}

// tell says why something is tried once more.
func tell(why string) { fmt.Fprintln(os.Stderr, why) }

// isSum compares some bytes with the checksum that they have to have.
func isSum(content []byte, want string) error {
	sum := sha256.Sum256(content)
	if got := hex.EncodeToString(sum[:]); got != want {
		return fmt.Errorf("its SHA-256 is %s and not %s", got, want)
	}
	return nil
}

func download(ctx context.Context, client *http.Client, address string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, fetchTime)
	defer cancel()
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return nil, err
	}
	answer, err := client.Do(request)
	if err != nil {
		return nil, err
	}
	defer func() { _ = answer.Body.Close() }() // The bytes are judged by their checksum.
	if answer.StatusCode != http.StatusOK {
		return nil, errors.New(answer.Status)
	}
	body, err := io.ReadAll(io.LimitReader(answer.Body, maxArchive+1))
	if err != nil {
		return nil, err
	}
	if len(body) > maxArchive {
		return nil, fmt.Errorf("it has more than %d bytes", maxArchive)
	}
	return body, nil
}
