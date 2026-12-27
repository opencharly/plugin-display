package display

import (
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Hyprland needs a parent to start in, and labwc is one that has what it asks for. Its own two screens are virtual ones,
// and the third is disabled.
const hyprlandBox = `FROM docker.io/library/alpine:edge
RUN apk add -q hyprland labwc foot grim wl-clipboard swaybg waybar dbus font-dejavu mesa-dri-gallium mesa-egl mesa-gbm mesa-gles && adduser -D u
RUN printf '%s\n' 'monitor = A, 1280x800, 0x0, 1' 'monitor = B, 1920x1080, 1280x0, 1.5, transform, 1' 'monitor = C, disable' \
  'misc:disable_hyprland_logo = true' 'animations:enabled = false' > /home/u/hyprland
RUN printf '%s\n' '[{"output": "A", "height": 26, "modules-left": ["clock"]},' \
  '{"output": "B", "height": 26, "margin-top": -26, "exclusive": false, "modules-left": ["clock"]}]' > /home/u/bars
USER u
ENV XDG_RUNTIME_DIR=/tmp/run WLR_BACKENDS=headless WLR_LIBINPUT_NO_DEVICES=1
CMD ["sh", "-c", "mkdir -m 700 /tmp/run; labwc & until [ -S /tmp/run/wayland-0 ]; do sleep 0.1; done; WAYLAND_DISPLAY=wayland-0 exec Hyprland -c /home/u/hyprland"]
`

func TestARealHyprland(t *testing.T) {
	gpus, err := filepath.Glob("/dev/dri/renderD*")
	if err != nil || len(gpus) == 0 {
		t.Skip("this host has no GPU, and Hyprland does not start without one")
	}
	in, run := pod(t, hyprlandBox, "--device", gpus[0])
	plugin := in("u")

	// Hyprland runs inside labwc, and the user of the check can open both.
	var failed string
	for deadline := time.Now().Add(30 * time.Second); failed == "" || strings.HasPrefix(failed, "unavailable: "); time.Sleep(200 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("error %q; want one that names both sessions", failed)
		}
		_, failed = look(t, plugin, "status", object{})
	}
	if !strings.HasPrefix(failed, "conflict: more than one session runs here: ") {
		t.Fatalf("error %q; want one that names both sessions", failed)
	}
	run("chmod 0 $XDG_RUNTIME_DIR/wayland-0") // labwc is now out of reach for the check
	await(t, plugin, "status", object{}, "Hyprland v0.")

	run(`export HYPRLAND_INSTANCE_SIGNATURE=$(ls $XDG_RUNTIME_DIR/hypr)
for screen in A B C; do hyprctl output create headless $screen; done
for program in 'swaybg -c "#336699"' 'dbus-run-session waybar -c /home/u/bars' 'foot -T "a terminal" sleep 100000'; do
	eval "setsid $program" > /dev/null 2>&1 &
done`)
	await(t, plugin, "window", object{"app_id": "foot"}, "foot\ta terminal\n")
	await(t, plugin, "surface", object{"present": true, "name": "wallpaper"}, "wallpaper\tA\t1280x800\nwallpaper\tB\t720x1280\n")
	await(t, plugin, "surface", object{"present": true, "name": "waybar"}, "waybar\tA\t1280x26\n")

	expect := expects(t, plugin)
	expect("window", object{"app_id": "foot", "title": "a term"}, 1, "", "no window of the application \"foot\" with the title \"a term\" is open")
	expect("screen", object{"present": true}, 0, "A\tA\t1280x800\nB\tB\t720x1280\n", "")
	expect("screen", object{"present": true, "name": "B", "width": 720, "height": 1280}, 0, "B\tB\t720x1280\n", "")
	expect("screen", object{"present": true, "name": "B", "width": 1920}, 1, "B\tB\t720x1280\n", "no screen named \"B\" has this size")
	expect("screen", object{"present": false, "name": "B", "height": 1281}, 0, "", "")
	expect("screen", object{"present": false, "name": "C"}, 0, "", "")
	expect("screen", object{"present": true, "name": "C"}, 1, "", "there is no screen named \"C\"")
	expect("screen", object{"present": false, "name": "A"}, 1, "A\tA\t1280x800\n", "there is a screen named \"A\"")
	expect("surface", object{"present": false, "name": "launcher"}, 0, "", "")
	expect("surface", object{"present": true, "name": "waybar", "height": 27}, 1, "waybar\tA\t1280x26\n", "has this size")
	expect("clipboard", object{}, 1, "", "Nothing is copied")
	run("wl-copy 'echo hello'")
	expect("clipboard", object{}, 0, "echo hello", "")
	expect("screenshot", object{"artifact_not_uniform": true, "artifact_min_dimensions": "2000x1280"}, 0, "3000x1920\n", "")
}
