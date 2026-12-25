package consistency

import (
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"
)

// adrStatuses are the words that a record may declare, which the index
// explains. A status is one of them alone, so that a reader learns whether
// the code has a decision without reading the record.
var adrStatuses = []string{"accepted", "amended", "implemented", "superseded"}

var (
	adrStatusLine = regexp.MustCompile(`(?m)^\*\*Status:\*\* (.*)$`)
	adrIndexRow   = regexp.MustCompile(`(?m)^\| (\d{4}-\d\d-\d\d) \| \[[^\]]+\]\(([^)]+)\)[^|]*\| ([^|]+)\|$`)
)

// TestEveryDecisionIsInTheIndexWithItsStatus holds each record to the form
// of its name, to the statuses, and to the row that repeats both.
func TestEveryDecisionIsInTheIndexWithItsStatus(t *testing.T) {
	records, problems, err := judgeDecisions(repoPath("docs", "adrs"))
	if err != nil {
		t.Fatal(err)
	}
	if records < 2 {
		t.Fatalf("found %d decision records, so this proves nothing", records)
	}
	for _, problem := range problems {
		t.Error(problem)
	}
}

// TestADecisionIsJudgedInAnyYear: a check that knows one year passes over
// every record of the next one, and says nothing.
func TestADecisionIsJudgedInAnyYear(t *testing.T) {
	const (
		record = "2027-01-02-a-choice.md"
		body   = "# A choice\n\n**Status:** accepted\n"
		row    = "| 2027-01-02 | [A choice](2027-01-02-a-choice.md) — why | accepted |\n"
	)
	for name, c := range map[string]struct {
		files map[string]string
		want  []string
	}{
		"in the index with its status": {
			map[string]string{record: body, "README.md": row}, nil},
		"not in the index": {
			map[string]string{record: body, "README.md": ""},
			[]string{record + " is not in the index"}},
		"another status in the index": {
			map[string]string{record: body, "README.md": strings.Replace(row, "accepted", "amended", 1)},
			[]string{record + ` declares "accepted" and the index says "amended"`}},
		"another date in the index": {
			map[string]string{record: body, "README.md": strings.Replace(row, "| 2027-01-02", "| 2027-01-03", 1)},
			[]string{record + " has the date 2027-01-03 in the index"}},
		"two rows in the index": {
			map[string]string{record: body, "README.md": row + row},
			[]string{record + " is in the index twice"}},
		"a status of its own": {
			map[string]string{record: strings.Replace(body, "accepted", "accepted, in part", 1), "README.md": row},
			[]string{record + ` declares the status "accepted, in part", which is not one of accepted, amended, implemented, superseded`}},
		"no status": {
			map[string]string{record: "# A choice\n", "README.md": row},
			[]string{record + " declares no status"}},
		"a row with no record": {
			map[string]string{"README.md": row},
			[]string{"the index lists " + record + ", which is not here"}},
		"no date in its name": {
			map[string]string{"a-choice.md": body, "README.md": strings.Replace(row, record, "a-choice.md", 1)},
			[]string{"a-choice.md is not named as a record is, YYYY-MM-DD-what-it-decides.md"}},
		"a date that does not exist": {
			map[string]string{"2027-13-02-a-choice.md": body, "README.md": ""},
			[]string{"2027-13-02-a-choice.md is not named as a record is, YYYY-MM-DD-what-it-decides.md"}},
		"another ending in its name": {
			map[string]string{"2027-01-02-a-choice.txt": body, "README.md": ""},
			[]string{"2027-01-02-a-choice.txt is not named as a record is, YYYY-MM-DD-what-it-decides.md"}},
		"a hidden file beside it": {
			map[string]string{record: body, "README.md": row, ".DS_Store": ""}, nil},
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			for file, text := range c.files {
				if err := os.WriteFile(filepath.Join(dir, file), []byte(text), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			_, problems, err := judgeDecisions(dir)
			if err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(problems, c.want) {
				t.Errorf("found %q, want %q", problems, c.want)
			}
		})
	}
}

// judgeDecisions reads every file of the folder but its index and the hidden
// ones, which a system leaves by itself. It gives how many are records and
// what is wrong with them.
func judgeDecisions(dir string) (records int, problems []string, err error) {
	index, err := os.ReadFile(filepath.Join(dir, "README.md"))
	if err != nil {
		return 0, nil, err
	}
	rows := map[string][][]string{}
	for _, row := range adrIndexRow.FindAllStringSubmatch(string(index), -1) {
		rows[row[2]] = append(rows[row[2]], row)
	}

	entries, err := os.ReadDir(dir)
	if err != nil {
		return 0, nil, err
	}
	report := func(format string, args ...any) { problems = append(problems, fmt.Sprintf(format, args...)) }
	for _, entry := range entries {
		name := entry.Name()
		if name == "README.md" || strings.HasPrefix(name, ".") {
			continue
		}
		listed := rows[name]
		delete(rows, name)
		date, ok := recordDate(name)
		if !ok {
			report("%s is not named as a record is, YYYY-MM-DD-what-it-decides.md", name)
			continue
		}
		records++

		body, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			return 0, nil, err
		}
		status := ""
		if found := adrStatusLine.FindSubmatch(body); found != nil {
			status = strings.TrimSpace(string(found[1]))
		}
		if status == "" {
			report("%s declares no status", name)
			continue
		}
		if !slices.Contains(adrStatuses, status) {
			report("%s declares the status %q, which is not one of %s", name, status, strings.Join(adrStatuses, ", "))
			continue
		}
		switch len(listed) {
		case 0:
			report("%s is not in the index", name)
			continue
		case 1:
		default:
			report("%s is in the index twice", name)
			continue
		}
		if listed[0][1] != date {
			report("%s has the date %s in the index", name, listed[0][1])
		}
		if said := strings.TrimSpace(listed[0][3]); said != status {
			report("%s declares %q and the index says %q", name, status, said)
		}
	}
	for _, name := range slices.Sorted(maps.Keys(rows)) {
		report("the index lists %s, which is not here", name)
	}
	return records, problems, nil
}

// recordDate gives the date that the name of a record begins with.
func recordDate(name string) (string, bool) {
	if len(name) < len(time.DateOnly) {
		return "", false
	}
	date, rest := name[:len(time.DateOnly)], name[len(time.DateOnly):]
	if _, err := time.Parse(time.DateOnly, date); err != nil {
		return "", false
	}
	return date, len(rest) > len("-.md") && strings.HasPrefix(rest, "-") && strings.HasSuffix(rest, ".md")
}
