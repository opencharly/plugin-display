package display

import (
	"context"
	"regexp"
	"slices"
	"strings"

	"github.com/opencharly/sdk"
	"github.com/opencharly/spec/callerror"
	"github.com/opencharly/spec/shellquote"
	"github.com/opencharly/spec/spec"
)

// session is the running compositor of the place the check runs in, and how a program there reaches it.
type session struct {
	check *sdk.VerbCheck
	of    *compositor
	env   string
}

// listeners prints the socket of each compositor and of each Wayland display that a program listens on and that
// the user of the check may open. The kernel lists them with their whole path, so this needs no variable of the
// session and no right to read its processes. A socket file that nobody listens on is not in the list.
//
// Two kinds of sockets have the name of a display and are none: a Firefox relays its own windows through
// wayland-proxy-<pid>, and a wallpaper program takes its orders on wayland-1-<program>.sock.
//
// Programs open and close sockets while the list is read, and a line can then be missed. So it is read until two readings
// agree. It is read through cat, because a shell goes back in the file after each line, which misses far more.
const listeners = `list() {
all=$(cat /proc/net/unix) || return
printf '%s\n' "$all" | while read -r _ _ _ flags _ _ _ path; do
case "$flags$path" in
*/wayland-proxy-*|*/wayland-*.sock) ;;
00010000/*/wayland-*|00010000/*/sway-ipc.*|00010000/*/hypr/*) if [ -w "$path" ]; then printf '%s\n' "$path"; fi;;
esac
done
}
now=$(list) || exit
until before=$now; now=$(list) || exit; [ "$now" = "$before" ]; do :; done
printf '%s\n' "$now"`

var waylandSocket = regexp.MustCompile(`/wayland-[^/]+$`)

// findSession finds the one session the check can mean. Without one, seen is what the check sees. With several, no
// rule says which one is meant, so that is an error (D-DISPLAY-5).
func findSession(ctx context.Context, check *sdk.VerbCheck) (s *session, seen spec.CheckOutput, err error) {
	stdout, stderr, exit, err := check.Run(ctx, listeners)
	if err != nil || exit != 0 {
		return nil, spec.CheckOutput{ExitStatus: exit, Stderr: stderr}, err
	}
	var displays, found []string
	for path := range strings.Lines(stdout) {
		path = strings.TrimSuffix(path, "\n")
		if waylandSocket.MatchString(path) {
			displays = append(displays, path)
		}
		for i := range compositors {
			if env := compositors[i].reach(path); env != "" {
				found = append(found, path)
				s = &session{check: check, of: &compositors[i], env: env}
			}
		}
	}
	slices.Sort(displays)
	displays = slices.Compact(displays)
	switch {
	case len(found) == 0 && len(displays) == 0:
		return nil, missing("no compositor runs here"), nil
	case len(found) == 0:
		return nil, seen, callerror.Errorf("unavailable", "no socket of %s was found for %s, so display cannot ask its compositor", names(), strings.Join(displays, " and "))
	case len(found) > 1 || len(displays) > 1:
		return nil, seen, callerror.Errorf("conflict", "more than one session runs here: %s", strings.Join(append(found, displays...), ", "))
	case len(displays) == 0:
		return nil, missing("%s has no Wayland display yet", s.of.name), nil
	}
	s.env += " WAYLAND_DISPLAY=" + shellquote.ShellQuote(displays[0])
	return s, seen, nil
}

// run runs a command of the session.
func (s *session) run(ctx context.Context, command string) (spec.CheckOutput, error) {
	stdout, stderr, exit, err := s.check.Run(ctx, "export "+s.env+"\n"+command)
	return spec.CheckOutput{ExitStatus: exit, Stdout: stdout, Stderr: stderr}, err
}

// ask reads the answer of the compositor to a query into the value.
func (s *session) ask(ctx context.Context, q query, into any) (spec.CheckOutput, error) {
	out, err := s.run(ctx, q.command)
	if err != nil || out.ExitStatus != 0 {
		return out, err
	}
	if err := q.read([]byte(out.Stdout), into); err != nil {
		return out, callerror.Errorf("internal", "the answer of %s to %q: %s", s.of.name, q.command, err)
	}
	return out, nil
}
