// Package display is the `display` check verb: it observes the screen of the place the check runs in, a picture
// of it, its windows, surfaces and outputs or its clipboard. Core compares what it saw with what the check
// expects (D-ROLE-5).
//
// One server serves it in both places a plugin runs: core calls NewServer in its own process for
// the copy its binary carries, and cmd/serve starts the same server as a process of its own
// (D-CORE-4, D-PROTO-3).
package display

import (
	"context"
	"embed"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/opencharly/plugin-display/params"
	"github.com/opencharly/sdk"
	"github.com/opencharly/spec/callerror"
	pb "github.com/opencharly/spec/proto"
	"github.com/opencharly/spec/spec"
)

//go:embed cue.mod schema
var schema embed.FS

// NewServer is the plugin's method-table server.
func NewServer() pb.CharlyServer {
	return sdk.NewVerbServer("github.com/opencharly/plugin-display", schema, "schema", "display", observe)
}

func observe(ctx context.Context, check *sdk.VerbCheck, in params.DisplayCheck) (spec.CheckOutput, error) {
	for operation, input := range in {
		s, seen, err := findSession(ctx, check)
		if s == nil || err != nil {
			return seen, err
		}
		switch operation {
		case "status":
			return s.status(ctx)
		case "screenshot":
			return with(input, func(in params.DisplayScreenshot) (spec.CheckOutput, error) { return s.screenshot(ctx, in) })
		case "window":
			return with(input, func(in params.DisplayWindow) (spec.CheckOutput, error) { return s.window(ctx, in) })
		case "clipboard":
			return s.run(ctx, "wl-paste --no-newline --type text")
		case "surface":
			return with(input, func(in params.DisplaySurface) (spec.CheckOutput, error) {
				return s.area(ctx, "surface", s.of.surfaces, in)
			})
		case "screen":
			return with(input, func(in params.DisplayScreen) (spec.CheckOutput, error) {
				return s.area(ctx, "screen", s.of.screens, params.DisplaySurface(in))
			})
		}
	}
	return spec.CheckOutput{}, callerror.Errorf("invalid", "display takes one of the operations status, screenshot, window, clipboard, surface and screen")
}

// with reads the input of an operation as the type generated for it.
func with[T any](input any, run func(T) (spec.CheckOutput, error)) (spec.CheckOutput, error) {
	var in T
	raw, err := json.Marshal(input)
	if err == nil {
		err = json.Unmarshal(raw, &in)
	}
	if err != nil {
		return spec.CheckOutput{}, callerror.Errorf("invalid", "the input of display: %s", err)
	}
	return run(in)
}

// status puts the name and the version of the compositor in stdout, once it answers.
func (s *session) status(ctx context.Context) (spec.CheckOutput, error) {
	var version string
	out, err := s.ask(ctx, s.of.version, &version)
	if err == nil && out.ExitStatus == 0 {
		out.Stdout = s.of.name + " " + version + "\n"
	}
	return out, err
}

// window puts the windows with this application and title in stdout, one per line, or has exit status 1 when there is none.
func (s *session) window(ctx context.Context, in params.DisplayWindow) (spec.CheckOutput, error) {
	var windows []window
	out, err := s.ask(ctx, s.of.windows, &windows)
	if err != nil || out.ExitStatus != 0 {
		return out, err
	}
	var found strings.Builder
	for _, w := range windows {
		if (in.App_id == "" || w.app == string(in.App_id)) && (in.Title == "" || w.title == string(in.Title)) {
			fmt.Fprintf(&found, "%s\t%s\n", w.app, w.title)
		}
	}
	if found.Len() == 0 {
		return missing("no window%s%s is open", quoted(" of the application", in.App_id), quoted(" with the title", in.Title)), nil
	}
	return spec.CheckOutput{Stdout: found.String()}, nil
}

// area judges the surfaces or the screens. It puts those with the name in stdout, one per line, with their screen and size.
func (s *session) area(ctx context.Context, what string, q query, in params.DisplaySurface) (spec.CheckOutput, error) {
	if q.command == "" {
		return spec.CheckOutput{}, callerror.Errorf("unavailable", "%s does not say which %ss it shows", s.of.name, what)
	}
	var all []area
	out, err := s.ask(ctx, q, &all)
	if err != nil || out.ExitStatus != 0 {
		return out, err
	}
	var named, fitting strings.Builder
	for _, a := range all {
		if in.Name != "" && a.name != string(in.Name) {
			continue
		}
		line := fmt.Sprintf("%s\t%s\t%dx%d\n", a.name, a.screen, a.width, a.height)
		named.WriteString(line)
		if (in.Width == 0 || a.width == int(in.Width)) && (in.Height == 0 || a.height == int(in.Height)) {
			fitting.WriteString(line)
		}
	}
	name := quoted(" named", in.Name)
	switch {
	case in.Present && fitting.Len() > 0:
		return spec.CheckOutput{Stdout: fitting.String()}, nil
	case in.Present && named.Len() > 0:
		out = missing("no %s%s has this size", what, name)
		out.Stdout = named.String()
		return out, nil
	case in.Present:
		return missing("there is no %s%s", what, name), nil
	case fitting.Len() > 0:
		out = missing("there is a %s%s", what, name)
		out.Stdout = fitting.String()
		return out, nil
	}
	return spec.CheckOutput{}, nil
}

// missing is what a check sees when the screen is not as it says.
func missing(format string, args ...any) spec.CheckOutput {
	return spec.CheckOutput{ExitStatus: 1, Stderr: fmt.Sprintf(format, args...) + "\n"}
}

// quoted is ` named "x"`, or nothing for a text the check does not write.
func quoted(words string, text spec.Text) string {
	if text == "" {
		return ""
	}
	return fmt.Sprintf("%s %q", words, text)
}
