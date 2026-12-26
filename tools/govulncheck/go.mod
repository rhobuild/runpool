// govulncheck, which looks for a known fault in what the programs call. It
// has a module of its own, as golangci-lint has, so that no other program
// takes part in the versions of what it links. Run it from the root of the
// repository, with go tool -modfile=tools/govulncheck/go.mod govulncheck.
module github.com/rhobuild/runpool/tools/govulncheck

go 1.26.0

tool golang.org/x/vuln/cmd/govulncheck

require (
	github.com/google/go-cmp v0.7.0 // indirect
	golang.org/x/mod v0.44.0 // indirect
	golang.org/x/sync v0.25.0 // indirect
	golang.org/x/sys v0.51.0 // indirect
	golang.org/x/telemetry v0.0.0-20261209163622-71384a4e5764 // indirect
	golang.org/x/tools v0.54.0 // indirect
	golang.org/x/vuln v1.11.0 // indirect
)
