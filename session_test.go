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

// desk is a place on this machine with the tools of a compositor, each a script that begins in testdata.
func desk(t *testing.T, tools map[string]string) (plugin pb.CharlyClient, dir string) {
	t.Helper()
	dir, err := os.MkdirTemp("", "d") // t.TempDir is too long for the path of a socket
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	testdata, err := filepath.Abs("testdata")
	if err != nil {
		t.Fatal(err)
	}
	for name, script := range tools {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("#!/bin/sh\ncd '"+testdata+"'\n"+script+"\n"), 0o700); err != nil {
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

// hyprlandDesk answers with what a Hyprland with two monitors said, and with two windows of the same form.
func hyprlandDesk(t *testing.T) pb.CharlyClient {
	t.Helper()
	plugin, dir := desk(t, map[string]string{"hyprctl": `cat "hyprland-$2.json"`, "wl-paste": `echo "Nothing is copied" >&2; exit 1`})
	listen(t, filepath.Join(dir, "hypr", signature, ".socket.sock"))
	listen(t, filepath.Join(dir, "wayland-1"))
	return plugin
}

func TestHyprlandSaysWhatIsOnItsScreens(t *testing.T) {
	plugin := hyprlandDesk(t)
	for what, c := range map[string]struct {
		operation      string
		input          object
		status         int
		stdout, stderr string
	}{
		"every screen":             {"screen", object{"present": true}, 0, "HDMI-A-1\tHDMI-A-1\t1920x1080\nDP-1\tDP-1\t1920x1080\n", ""},
		"one screen":               {"screen", object{"present": true, "name": "DP-1", "width": 1920, "height": 1080}, 0, "DP-1\tDP-1\t1920x1080\n", ""},
		"a screen of another size": {"screen", object{"present": true, "name": "DP-1", "width": 3840}, 1, "DP-1\tDP-1\t1920x1080\n", "no screen named \"DP-1\" has this size\n"},
		"no such screen":           {"screen", object{"present": true, "name": "eDP-1"}, 1, "", "there is no screen named \"eDP-1\"\n"},
		"none, as expected":        {"screen", object{"present": false, "name": "eDP-1"}, 0, "", ""},
		"one that must not be":     {"screen", object{"present": false, "name": "DP-1"}, 1, "DP-1\tDP-1\t1920x1080\n", "there is a screen named \"DP-1\"\n"},
		"the bar of each screen":   {"surface", object{"present": true, "name": "omarchy-bar"}, 0, "omarchy-bar\tHDMI-A-1\t1920x26\nomarchy-bar\tDP-1\t1920x26\n", ""},
		"a bar of another height":  {"surface", object{"present": false, "name": "omarchy-bar", "height": 27}, 0, "", ""},
		"a surface that is not":    {"surface", object{"present": true, "name": "launcher"}, 1, "", "there is no surface named \"launcher\"\n"},
		"every window":             {"window", object{}, 0, "foot\ta shell\norg.gnome.Nautilus\tHome\n", ""},
		"one window":               {"window", object{"app_id": "foot", "title": "a shell"}, 0, "foot\ta shell\n", ""},
		"no such window":           {"window", object{"app_id": "foot", "title": "a"}, 1, "", "no window of the application \"foot\" with the title \"a\" is open\n"},
		"the compositor":           {"status", object{}, 0, "Hyprland v0.57.2\n", ""},
		"an empty clipboard":       {"clipboard", object{}, 1, "", "Nothing is copied\n"},
	} {
		seen, failed := look(t, plugin, c.operation, c.input)
		if failed != "" || seen.ExitStatus != c.status || seen.Stdout != c.stdout || seen.Stderr != c.stderr {
			t.Errorf("%s: observed %+v, error %q; want exit status %d, %q and %q", what, seen, failed, c.status, c.stdout, c.stderr)
		}
	}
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

func TestAScreenIsMeasuredAsItHangs(t *testing.T) {
	// Of two screens the second is turned and scaled, and the bar of the second is moved above it.
	plugin, dir := desk(t, map[string]string{"hyprctl": `case $2 in
monitors) echo '[{"name": "A", "width": 1920, "height": 1080, "scale": 1},
	{"name": "B", "x": 1920, "width": 3840, "height": 2160, "scale": 1.5, "transform": 3}]';;
layers) echo '{"A": {"levels": {"2": [{"namespace": "bar", "w": 1920, "h": 26}]}},
	"B": {"levels": {"0": [{"namespace": "paper", "x": 1920, "w": 1440, "h": 2560}], "2": [{"namespace": "bar", "x": 1920, "y": -26, "w": 1440, "h": 26}]}}}';;
version) echo '{}';;
esac`})
	listen(t, filepath.Join(dir, "hypr", signature, ".socket.sock"))
	listen(t, filepath.Join(dir, "wayland-1"))
	for operation, stdout := range map[string]string{
		"screen":  "A\tA\t1920x1080\nB\tB\t1440x2560\n",
		"surface": "bar\tA\t1920x26\npaper\tB\t1440x2560\n",
	} {
		if seen, failed := look(t, plugin, operation, object{"present": true}); failed != "" || seen.Stdout != stdout {
			t.Errorf("%s: observed %+v, error %q; want %q", operation, seen, failed, stdout)
		}
	}
	if _, failed := look(t, plugin, "status", object{}); !strings.HasSuffix(failed, "it has no tag") {
		t.Errorf("error %q; want one that names the missing field", failed)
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
	plugin, dir := desk(t, map[string]string{"swaymsg": `echo "[]"`, "grim": `echo "no output" >&2; exit 3`})
	listen(t, filepath.Join(dir, "sway-ipc.1000.7.sock"))
	listen(t, filepath.Join(dir, "wayland-1"))
	if seen, failed := look(t, plugin, "screenshot", object{}); failed != "" || seen.ExitStatus != 3 || seen.Stderr != "no output\n" {
		t.Errorf("observed %+v, error %q; want the exit status and the text of grim", seen, failed)
	}
	for _, operation := range []string{"window", "status"} { // the list is no tree and no version
		if _, failed := look(t, plugin, operation, object{}); !strings.HasPrefix(failed, "internal: the answer of sway to ") {
			t.Errorf("%s: error %q; want one about the answer", operation, failed)
		}
	}
	if _, failed := look(t, plugin, "surface", object{"present": false, "name": "a"}); failed != "unavailable: sway does not say which surfaces it shows" {
		t.Errorf("error %q; want one that names sway", failed)
	}
}
