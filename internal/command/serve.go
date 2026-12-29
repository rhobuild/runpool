// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package command

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/signal"
	"runtime"
	"syscall"

	"github.com/spf13/cobra"

	"github.com/rhobuild/runpool/v2/internal/config"
	"github.com/rhobuild/runpool/v2/internal/controller"
)

// Serve runs the controller that the configuration asks for, until a signal ends it. The program ends
// with the code that it gives, and at once: what hangs in it is left as it is.
func (c Command) Serve(ctx context.Context, words []string) int {
	return c.serve(ctx, words, served{folder, controller.From, controller.Run})
}

// served is what serve works with: the folder of the state, and the controller.
type served struct {
	folder string
	from   func(ctx context.Context, f *config.File, dir string, log *slog.Logger) (controller.Parts, error)
	run    func(ctx context.Context, stop <-chan struct{}, p controller.Parts) error
}

func (c Command) serve(ctx context.Context, words []string, with served) int {
	command := &cobra.Command{
		Use:   "serve",
		Short: "Run the controller",
		Long: fmt.Sprintf(`Run the controller, which gives this machine the jobs that its configuration asks for.

The first SIGTERM or SIGINT stops it in order, which takes up to %s: whoever stops
its container has to give it more, since Docker by itself gives it ten seconds.
A second one ends it at once. The jobs that run go on after both, and the next
controller takes them up.`, leaves),
	}
	path := configured(command)
	return c.call(command, words, func() int { return c.control(ctx, *path, with) })
}

// configured gives a command the option that names the configuration, and refuses an empty one.
func configured(command *cobra.Command) (path *string) {
	path = command.Flags().String("config", config.Path, "read the configuration from this `file`")
	command.PreRunE = func(*cobra.Command, []string) error {
		if *path == "" { // As with a variable of the shell or of Compose that nobody has set.
			return errors.New("--config names no file")
		}
		return nil
	}
	return path
}

// control reads all that the operator wrote before it opens anything, so a file that is wrong leaves
// the machine as it was.
func (c Command) control(ctx context.Context, path string, with served) int {
	f, err := config.Load(path, with.folder, runtime.GOARCH, c.Environ)
	if err != nil {
		return c.fails(err, nil)
	}
	files, log := f.ReadFiles(path), logTo(c.Err, f.Log)
	log.Info("the controller starts", "version", c.Version.Version, "commit", c.Version.Commit)
	for _, one := range f.Warnings {
		log.Warn("the configuration has what a person has to know", "warning", one.String())
	}
	// Until here a signal ends the program by itself, and there is nothing to leave.
	signals := make(chan os.Signal, 2)
	signal.Notify(signals, syscall.SIGTERM, syscall.SIGINT)
	defer signal.Stop(signals)
	return c.obey(ctx, signals, log, func(starting context.Context, stop <-chan struct{}) error {
		p, err := with.from(starting, f, with.folder, log)
		select {
		case <-stop: // It may be what cut the start. There is nothing to leave yet, and nothing more is opened.
			return nil
		default:
		}
		if err != nil {
			return err
		}
		p.Files = files
		return with.run(ctx, stop, p)
	})
}

// logTo gives the log that the configuration asks for.
func logTo(to io.Writer, as config.Log) *slog.Logger {
	level := slog.LevelInfo
	switch as.Level {
	case config.LevelDebug:
		level = slog.LevelDebug
	case config.LevelInfo:
	case config.LevelWarn:
		level = slog.LevelWarn
	case config.LevelError:
		level = slog.LevelError
	}
	options := &slog.HandlerOptions{Level: level}
	if as.Format == config.FormatText {
		return slog.New(slog.NewTextHandler(to, options))
	}
	return slog.New(slog.NewJSONHandler(to, options))
}
