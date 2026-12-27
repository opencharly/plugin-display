package display

import (
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/opencharly/sdk/plugintest"
	pb "github.com/opencharly/spec/proto"
	"github.com/opencharly/spec/spec"
)

// pod builds the image and runs it as a container of its own. in is the plugin for a check that runs there as this user,
// and run runs a command there.
func pod(t *testing.T, containerfile string, options ...string) (in func(user string) pb.CharlyClient, run func(command string)) {
	t.Helper()
	if err := exec.Command("podman", "info").Run(); err != nil {
		t.Skip("this host has no podman to run a compositor in: ", err)
	}
	podman := func(stdin string, args ...string) string {
		t.Helper()
		cmd := exec.Command("podman", args...)
		cmd.Stdin = strings.NewReader(stdin)
		var stderr strings.Builder
		cmd.Stderr = &stderr
		out, err := cmd.Output()
		if err != nil {
			t.Fatalf("podman %s: %v\n%s%s", args[0], err, out, stderr.String())
		}
		return strings.TrimSpace(string(out))
	}
	// A build in a container of its own asks systemd for a cgroup, which a user without a login session, as on a CI
	// runner, may not have. Running the image needs none.
	image := podman(containerfile, "build", "--isolation=chroot", "-q", "--layers=false", "-f", "-")
	t.Cleanup(func() { podman("", "rmi", image) })
	id := podman("", append(append([]string{"run", "-d", "--rm"}, options...), image)...)
	t.Cleanup(func() { podman("", "stop", "-t", "1", id) })
	return func(user string) pb.CharlyClient {
			return plugintest.Start(t, "./cmd/serve", &place{command: []string{"podman", "exec", "--user", user, id}})
		}, func(command string) {
			t.Helper()
			podman("", "exec", id, "sh", "-c", "export XDG_RUNTIME_DIR=/tmp/run WAYLAND_DISPLAY=wayland-1\n"+command)
		}
}

// await looks until the answer is the one a check with `retry` would wait for.
func await(t *testing.T, plugin pb.CharlyClient, operation string, input object, stdout string) {
	t.Helper()
	var seen spec.CheckOutput
	var failed string
	for deadline := time.Now().Add(30 * time.Second); time.Now().Before(deadline); time.Sleep(200 * time.Millisecond) {
		if seen, failed = look(t, plugin, operation, input); failed == "" && seen.ExitStatus == 0 && says(operation, seen, stdout) {
			return
		}
	}
	t.Fatalf("%s %v: observed %+v, error %q; want %q", operation, input, seen, failed, stdout)
}

// expects gives the function that looks once and says what is not as it should be.
func expects(t *testing.T, plugin pb.CharlyClient) func(operation string, input object, status int, stdout, stderr string) {
	return func(operation string, input object, status int, stdout, stderr string) {
		t.Helper()
		seen, failed := look(t, plugin, operation, input)
		if failed != "" || seen.ExitStatus != status || !says(operation, seen, stdout) || !strings.Contains(seen.Stderr, stderr) {
			t.Errorf("%s %v: observed %+v, error %q; want exit status %d, %q and %q", operation, input, seen, failed, status, stdout, stderr)
		}
	}
}

// says compares the whole of stdout. Only the version in status is not known before.
func says(operation string, seen spec.CheckOutput, stdout string) bool {
	return seen.Stdout == stdout || operation == "status" && stdout != "" && strings.HasPrefix(seen.Stdout, stdout)
}
