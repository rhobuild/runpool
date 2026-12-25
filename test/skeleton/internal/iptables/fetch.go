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
	"path/filepath"
	"time"

	"github.com/rhobuild/runpool/v2/internal/atomicfile"
)

// maxArchive is more than any of the archives has, and stops an address that
// never ends its answer.
const maxArchive = 16 << 20

// fetchTime is how long one address has to give its whole answer.
const fetchTime = 2 * time.Minute

// Fetch brings the archive of a source into a folder and gives back its path.
// Nothing stays there unless the bytes have the checksum.
func Fetch(ctx context.Context, client *http.Client, s Source, folder string) (string, error) {
	var failures []error
	for _, address := range []string{s.URL, mirror + s.Archive()} {
		body, err := download(ctx, client, address)
		if err != nil {
			failures = append(failures, err)
			continue
		}
		sum := sha256.Sum256(body)
		if got := hex.EncodeToString(sum[:]); got != s.SHA256 {
			failures = append(failures, fmt.Errorf("%s: its checksum is %s and not %s", address, got, s.SHA256))
			continue
		}
		path := filepath.Join(folder, s.Archive())
		if err := atomicfile.Replace(path, body, 0o644, -1, -1); err != nil {
			return "", fmt.Errorf("keep %s: %w", s.Archive(), err)
		}
		return path, nil
	}
	return "", fmt.Errorf("fetch %s %s: %w", s.Name, s.Version, errors.Join(failures...))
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
		return nil, fmt.Errorf("%s: %s", address, answer.Status)
	}
	body, err := io.ReadAll(io.LimitReader(answer.Body, maxArchive+1))
	if err != nil {
		return nil, fmt.Errorf("%s: %w", address, err)
	}
	if len(body) > maxArchive {
		return nil, fmt.Errorf("%s: more than %d bytes", address, maxArchive)
	}
	return body, nil
}
