package display

import (
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/opencharly/sdk/plugintest"
	pb "github.com/opencharly/spec/proto"
	"github.com/opencharly/spec/spec"
)

const swayBox = `FROM docker.io/library/alpine:3.22
RUN apk add -q sway xwayland xterm foot grim wl-clipboard font-dejavu libcap-setcap && setcap -r /usr/bin/sway && adduser -D u
RUN printf '%s\n' 'output HEADLESS-1 resolution 1280x800' 'output HEADLESS-2 disable' 'font pango:DejaVu Sans 16' \
  'for_window [class="XTerm"] floating enable' 'exec xterm -T "an X11 window" -e sleep 100000' \
  'exec foot -T "a terminal" -f "DejaVu Sans Mono:size=24" sh -c "echo user@host; sleep 100000"' > /home/u/sway
USER u
ENV WLR_BACKENDS=headless WLR_HEADLESS_OUTPUTS=2 WLR_RENDERER=pixman WLR_LIBINPUT_NO_DEVICES=1
CMD ["sh", "-c", "mkdir -m 700 /tmp/run && XDG_RUNTIME_DIR=/tmp/run exec sway -c /home/u/sway"]
`

// swayPod starts a sway with one terminal in a container of its own, and the plugin for a check that runs in it.
func swayPod(t *testing.T) (plugin, asRoot pb.CharlyClient, run func(command string)) {
	t.Helper()
	if err := exec.Command("podman", "info").Run(); err != nil {
		t.Skip("this host has no podman to run a sway in: ", err)
	}
	podman := func(stdin string, args ...string) string {
		t.Helper()
		cmd := exec.Command("podman", args...)
		cmd.Stdin = strings.NewReader(stdin)
		var stderr strings.Builder
		cmd.Stderr = &stderr
		out, err := cmd.Output()
		if err != nil {
			t.Fatalf("podman %s: %v\n%s", args[0], err, stderr.String())
		}
		return strings.TrimSpace(string(out))
	}
	// A build in a container of its own asks systemd for a cgroup, which a user without a login session, as on a CI
	// runner, may not have. Running the image needs none.
	image := podman(swayBox, "build", "--isolation=chroot", "-q", "--layers=false", "-f", "-")
	t.Cleanup(func() { podman("", "rmi", image) })
	pod := podman("", "run", "-d", "--rm", image)
	t.Cleanup(func() { podman("", "stop", "-t", "1", pod) })
	in := func(user string) pb.CharlyClient {
		return plugintest.Start(t, "./cmd/serve", &place{command: []string{"podman", "exec", "--user", user, pod}})
	}
	return in("u"), in("root"), func(command string) {
		t.Helper()
		podman("", "exec", pod, "sh", "-c", "WAYLAND_DISPLAY=/tmp/run/wayland-1 "+command)
	}
}

func TestARealSway(t *testing.T) {
	plugin, asRoot, run := swayPod(t)
	// Each window opens in its own time, and the check says when it is there, as for a check with `retry`.
	for app, title := range map[string]string{"foot": "a terminal", "XTerm": "an X11 window"} {
		var seen spec.CheckOutput
		for deadline := time.Now().Add(30 * time.Second); time.Now().Before(deadline); time.Sleep(200 * time.Millisecond) {
			var failed string
			if seen, failed = look(t, plugin, "window", object{"app_id": app}); failed != "" {
				t.Fatal(failed)
			}
			if seen.ExitStatus == 0 {
				break
			}
		}
		if seen.Stdout != app+"\t"+title+"\n" {
			t.Fatalf("observed %+v; want the window of %s", seen, app)
		}
	}
	expect := func(operation string, input object, status int, stdout, stderr string) {
		t.Helper()
		seen, failed := look(t, plugin, operation, input)
		if failed != "" || seen.ExitStatus != status || !strings.HasPrefix(seen.Stdout, stdout) || !strings.Contains(seen.Stderr, stderr) {
			t.Errorf("%s %v: observed %+v, error %q; want exit status %d, %q and %q", operation, input, seen, failed, status, stdout, stderr)
		}
	}
	expect("status", object{}, 0, "sway 1.", "")
	expect("screen", object{"present": true, "name": "HEADLESS-1", "width": 1280, "height": 800}, 0, "HEADLESS-1\tHEADLESS-1\t1280x800\n", "")
	expect("screen", object{"present": false, "name": "HEADLESS-2"}, 0, "", "") // it is disabled
	expect("clipboard", object{}, 1, "", "Nothing is copied")
	run("wl-copy 'echo hello'")
	expect("clipboard", object{}, 0, "echo hello", "")
	if seen, failed := look(t, asRoot, "clipboard", object{}); failed != "" || seen.Stdout != "echo hello" {
		t.Errorf("as root: observed %+v, error %q; want the same", seen, failed)
	}

	picture := filepath.Join(t.TempDir(), "new", "desktop.png")
	expect("screenshot", object{"artifact": picture, "artifact_min_bytes": 1000, "artifact_min_dimensions": "1280x800", "artifact_not_uniform": true}, 0, "1280x800\n", "")
	f, err := os.Open(picture)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	if size, err := png.DecodeConfig(f); err != nil || size.Width != 1280 {
		t.Errorf("the artifact is %+v, %v; want the picture", size, err)
	}
	expect("screenshot", object{}, 0, "1280x800\n", "")
	expect("screenshot", object{"artifact_min_dimensions": "1281x800"}, 1, "1280x800\n", "required min 1281x800")
	expect("screenshot", object{"artifact_min_bytes": 10000000}, 1, "1280x800\n", "< required min_bytes")
	if _, failed := look(t, plugin, "screenshot", object{"artifact_min_dimensions": "big"}); !strings.HasPrefix(failed, "invalid: ") {
		t.Errorf("error %q; want invalid", failed)
	}
	t.Run("text", func(t *testing.T) {
		if _, err := exec.LookPath("tesseract"); err != nil {
			t.Skip("this host has no tesseract to read a picture with: ", err)
		}
		expect("screenshot", object{"artifact_contains_text": "user@host"}, 0, "1280x800\n", "")
		expect("screenshot", object{"artifact_contains_text": "no such text"}, 1, "1280x800\n", "not found in the text")
	})

	run("SWAYSOCK=$(echo /tmp/run/sway-ipc.*) swaymsg output HEADLESS-1 power off")
	expect("screenshot", object{}, 1, "", "the screen HEADLESS-1 is switched off")
	expect("screen", object{"present": true, "name": "HEADLESS-1"}, 0, "HEADLESS-1", "")
}
