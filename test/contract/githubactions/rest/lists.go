// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package rest

import (
	"context"
	"fmt"
	"net/http"
	"strings"
)

// page is one part of a list. Each list has things of one kind.
type page struct {
	Total        int   `json:"total_count"`
	Jobs         []Job `json:"jobs"`
	Repositories []struct {
		ID   int64      `json:"id"`
		Name Repository `json:"full_name"`
	} `json:"repositories"`
	Groups []struct {
		ID int64 `json:"id"`
	} `json:"runner_groups"`
}

func (p page) length() int { return len(p.Jobs) + len(p.Repositories) + len(p.Groups) }

// list reads a whole list, which GitHub gives in pages of at most a hundred.
// One that comes short is an error, and so is one that changes meanwhile, whose
// next page may repeat one thing and leave out another: what is missing would
// pass for what does not exist. The route ends where its query goes on.
func (c *Client) list(ctx context.Context, route string, names *strings.Replacer) (page, error) {
	var all page
	for number := 1; ; number++ {
		var next page
		asked := fmt.Sprintf("%sper_page=100&page=%d", route, number)
		if err := c.call(ctx, http.MethodGet, asked, names, nil, &next); err != nil {
			return page{}, err
		}
		if number > 1 && next.Total != all.Total {
			return page{}, fmt.Errorf("%s %s: the list went from %d to %d while it was read", http.MethodGet, asked, all.Total, next.Total)
		}
		all.Total = next.Total
		all.Jobs = append(all.Jobs, next.Jobs...)
		all.Repositories = append(all.Repositories, next.Repositories...)
		all.Groups = append(all.Groups, next.Groups...)
		if all.length() == next.Total {
			return all, nil
		}
		if next.length() == 0 || all.length() > next.Total {
			return page{}, fmt.Errorf("%s %s: GitHub tells of %d and gave %d", http.MethodGet, asked, next.Total, all.length())
		}
	}
}
