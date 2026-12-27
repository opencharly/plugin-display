package display

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/png"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/opencharly/plugin-display/params"
	"github.com/opencharly/sdk/plugintest"
	"github.com/opencharly/spec/callerror"
	pb "github.com/opencharly/spec/proto"
	"github.com/opencharly/spec/spec"
)

type object = map[string]any

// place is core for a check that runs there: it answers `exec`, and runs the script with this command before it.
type place struct {
	pb.UnimplementedCharlyServer
	command []string
	env     []string
	below   string // when set, the place has only the sockets below this directory
}

func (p *place) Exec(stream pb.Charly_ExecServer) error {
	first, err := stream.Recv()
	if err != nil {
		return err
	}
	var in spec.ExecInput
	if err := json.Unmarshal(first.GetInputJson(), &in); err != nil || len(in.Command) != 3 {
		return callerror.Errorf("invalid", "%q: %v", in.Command, err)
	}
	words := append(append([]string{}, p.command...), "sh", "-c", string(in.Command[2]))
	cmd := exec.CommandContext(stream.Context(), words[0], words[1:]...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr, cmd.Env = &stdout, &stderr, p.env
	var status *exec.ExitError
	if err := cmd.Run(); err != nil && !errors.As(err, &status) {
		return err
	}
	seen := stdout.String()
	if string(in.Command[2]) == listeners && p.below != "" {
		var mine strings.Builder
		for line := range strings.Lines(seen) {
			if strings.HasPrefix(line, p.below+"/") {
				mine.WriteString(line)
			}
		}
		seen = mine.String()
	}
	for _, out := range [][2]string{{"stdout", seen}, {"stderr", stderr.String()}} {
		chunk := fmt.Appendf(nil, `{"chunk":{"stream":%q,"data":%q}}`, out[0], base64.StdEncoding.EncodeToString([]byte(out[1])))
		if err := stream.Send(&pb.TerminalFrame{StreamJson: chunk}); err != nil {
			return err
		}
	}
	return stream.Send(&pb.TerminalFrame{StreamJson: fmt.Appendf(nil, `{"exit":{"exit_status":%d}}`, cmd.ProcessState.ExitCode())})
}

const signature = "abc_1_2"

// desk is a place on this machine with the tools of a compositor, each a script.
func desk(t *testing.T, tools map[string]string) (plugin pb.CharlyClient, dir string) {
	t.Helper()
	dir, err := os.MkdirTemp("", "d") // t.TempDir is too long for the path of a socket
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	for name, script := range tools {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("#!/bin/sh\n"+script+"\n"), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	return plugintest.Start(t, "./cmd/serve", &place{below: dir, env: []string{"PATH=" + dir + ":" + os.Getenv("PATH"), "TMPDIR=" + os.TempDir()}}), dir
}

// listen makes a program of this machine listen on the socket.
func listen(t *testing.T, path string) net.Listener {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	l, err := net.Listen("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = l.Close() })
	return l
}

func look(t *testing.T, plugin pb.CharlyClient, operation string, input object) (spec.CheckOutput, string) {
	t.Helper()
	return plugintest.Check(t.Context(), t, plugin, "display", object{operation: input}, nil)
}

func TestTheSessionIsTheOneThatListens(t *testing.T) {
	plugin, dir := desk(t, map[string]string{
		"hyprctl": `echo "{\"tag\": \"v1 $HYPRLAND_INSTANCE_SIGNATURE $XDG_RUNTIME_DIR $WAYLAND_DISPLAY\"}"`,
		"swaymsg": `echo "{\"human_readable\": \"2 $SWAYSOCK $WAYLAND_DISPLAY\"}"`,
	})
	expect := func(status int, stdout, stderr, failure string) {
		t.Helper()
		seen, failed := look(t, plugin, "status", object{})
		if seen.ExitStatus != status || seen.Stdout != stdout || !strings.Contains(seen.Stderr, stderr) || !strings.HasPrefix(failed, failure) || (failure == "") != (failed == "") {
			t.Errorf("observed %+v, error %q; want exit status %d, %q, %q and the error %q", seen, failed, status, stdout, stderr, failure)
		}
	}
	expect(1, "", "no compositor runs here", "")

	// The file of a session that has ended is no session.
	if err := os.MkdirAll(filepath.Join(dir, "run"), 0o700); err != nil {
		t.Fatal(err)
	}
	dead := listen(t, filepath.Join(dir, "run", "wayland-0")).(*net.UnixListener)
	dead.SetUnlinkOnClose(false)
	if err := dead.Close(); err != nil {
		t.Fatal(err)
	}
	expect(1, "", "no compositor runs here", "")

	ipc := listen(t, filepath.Join(dir, "run", "sway-ipc.1000.7.sock"))
	expect(1, "", "sway has no Wayland display yet", "")
	wayland := filepath.Join(dir, "run", "wayland-1")
	listen(t, wayland)
	expect(0, "sway 2 "+filepath.Join(dir, "run", "sway-ipc.1000.7.sock")+" "+wayland+"\n", "", "")

	// Two programs that serve no display, and a display that this user may not open.
	listen(t, filepath.Join(dir, "run", "wayland-proxy-77"))
	listen(t, filepath.Join(dir, "run", "wayland-1-awww-daemon.sock"))
	closed := filepath.Join(dir, "run", "wayland-2")
	listen(t, closed)
	if err := os.Chmod(closed, 0); err != nil {
		t.Fatal(err)
	}
	expect(0, "sway 2 "+filepath.Join(dir, "run", "sway-ipc.1000.7.sock")+" "+wayland+"\n", "", "")

	nested := listen(t, filepath.Join(dir, "run", "wayland-kde"))
	expect(0, "", "", "conflict: more than one session runs here")
	if err := nested.Close(); err != nil {
		t.Fatal(err)
	}

	hypr := listen(t, filepath.Join(dir, "run", "hypr", signature, ".socket.sock"))
	expect(0, "", "", "conflict: more than one session runs here")
	if err := ipc.Close(); err != nil {
		t.Fatal(err)
	}
	expect(0, "Hyprland v1 "+signature+" "+filepath.Join(dir, "run")+" "+wayland+"\n", "", "")

	if err := hypr.Close(); err != nil {
		t.Fatal(err)
	}
	expect(0, "", "", "unavailable: no socket of sway or Hyprland was found for "+wayland+", so display cannot ask its compositor")
}

func TestASessionIsFoundInAListThatChanges(t *testing.T) {
	// The first reading misses every socket. $0.n has a line for each reading.
	plugin, dir := desk(t, map[string]string{
		"cat":     `echo >> "$0.n"; [ "$(wc -l < "$0.n")" = 1 ] || exec /bin/cat "$@"`,
		"swaymsg": `echo '{"human_readable": "2"}'`,
	})
	listen(t, filepath.Join(dir, "sway-ipc.1000.7.sock"))
	listen(t, filepath.Join(dir, "wayland-1"))
	if seen, failed := look(t, plugin, "status", object{}); failed != "" || seen.Stdout != "sway 2\n" {
		t.Errorf("observed %+v, error %q; want the session", seen, failed)
	}
	if readings, err := os.ReadFile(filepath.Join(dir, "cat.n")); err != nil || len(readings) != 3 {
		t.Errorf("the list was read %d times through cat, %v; want 3", len(readings), err)
	}
}

func TestAListThatCannotBeReadIsNoEmptyList(t *testing.T) {
	plugin, _ := desk(t, map[string]string{"cat": `echo "no list" >&2; exit 4`})
	if seen, failed := look(t, plugin, "status", object{}); failed != "" || seen.ExitStatus != 4 || seen.Stderr != "no list\n" {
		t.Errorf("observed %+v, error %q; want the exit status and the text of cat", seen, failed)
	}
}

func TestAPictureThatNobodyCanReadIsAnError(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	var picture bytes.Buffer
	if err := png.Encode(&picture, image.NewGray(image.Rect(0, 0, 9, 9))); err != nil {
		t.Fatal(err)
	}
	in := params.DisplayScreenshot{Artifact_contains_text: "a"}
	if seen, err := judge(in, picture.Bytes(), "9x9\n"); err == nil || !strings.HasPrefix(err.Error(), "unavailable: ") {
		t.Errorf("observed %+v, error %v; want unavailable, because this host has no tesseract", seen, err)
	}
}

func TestACompositorThatDoesNotAnswerIsSeen(t *testing.T) {
	plugin, dir := desk(t, map[string]string{"swaymsg": `echo "no answer" >&2; exit 5`})
	listen(t, filepath.Join(dir, "sway-ipc.1000.7.sock"))
	listen(t, filepath.Join(dir, "wayland-1"))
	for operation, input := range map[string]object{"status": {}, "window": {}, "screen": {"present": false}, "screenshot": {}} {
		if seen, failed := look(t, plugin, operation, input); failed != "" || seen.ExitStatus != 5 || seen.Stderr != "no answer\n" {
			t.Errorf("%s: observed %+v, error %q; want the exit status and the text of swaymsg", operation, seen, failed)
		}
	}
}

func TestAToolThatFailsIsSeen(t *testing.T) {
	plugin, dir := desk(t, map[string]string{"swaymsg": `[ "$3" = get_version ] && echo "{}" || echo "[]"`, "grim": `echo "no output" >&2; exit 3`})
	listen(t, filepath.Join(dir, "sway-ipc.1000.7.sock"))
	listen(t, filepath.Join(dir, "wayland-1"))
	if seen, failed := look(t, plugin, "screenshot", object{}); failed != "" || seen.ExitStatus != 3 || seen.Stderr != "no output\n" {
		t.Errorf("observed %+v, error %q; want the exit status and the text of grim", seen, failed)
	}
	for operation, failure := range map[string]string{ // the list is no tree, and the version is missing
		"window": `internal: the answer of sway to "swaymsg -r -t get_tree": `,
		"status": `internal: the answer of sway to "swaymsg -r -t get_version": it has no human_readable`,
	} {
		if _, failed := look(t, plugin, operation, object{}); !strings.HasPrefix(failed, failure) {
			t.Errorf("%s: error %q; want %q", operation, failed, failure)
		}
	}

	if _, failed := look(t, plugin, "surface", object{"present": false, "name": "a"}); failed != "unavailable: sway does not say which surfaces it shows" {
		t.Errorf("error %q; want one that names sway", failed)
	}
}

// TestAnInputTheSchemaRefusesIsNoCheck: the call ends before the plugin looks for a session.
func TestAnInputTheSchemaRefusesIsNoCheck(t *testing.T) {
	plugin := plugintest.Start(t, "./cmd/serve", plugintest.NewVenue("no program runs"))
	for operation, input := range map[string]object{"click": {"x": 1}, "window": {"app": "foot"}} {
		if seen, failed := look(t, plugin, operation, input); !strings.HasPrefix(failed, "invalid: check input: #DisplayCheck: ") {
			t.Errorf("%s: observed %+v, error %q; want that the input is refused", operation, seen, failed)
		}
	}
}
