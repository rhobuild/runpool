// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package rest

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"strings"
)

const oneFile = "/repos/{repository}/contents/{path}"

// Digest is the SHA-256 of a file as it is installed, on the default branch.
func (c *Client) Digest(ctx context.Context, repo Repository, path string) (string, error) {
	var file struct {
		Encoding string `json:"encoding"`
		Content  []byte `json:"content"` // which encoding/json reads as base64
	}
	err := c.call(ctx, http.MethodGet, oneFile,
		strings.NewReplacer("{repository}", string(repo), "{path}", path), nil, &file)
	if err != nil {
		return "", err
	}
	if file.Encoding != "base64" { // as for a large file, whose content does not come
		return "", fmt.Errorf("%s %s: the content of the file did not come in base64", http.MethodGet, oneFile)
	}
	sum := sha256.Sum256(file.Content)
	return hex.EncodeToString(sum[:]), nil
}
