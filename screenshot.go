package display

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/opencharly/plugin-display/params"
	"github.com/opencharly/sdk"
	"github.com/opencharly/spec/callerror"
	"github.com/opencharly/spec/spec"
)

var dimensions = regexp.MustCompile(`^[1-9][0-9]*x[1-9][0-9]*$`)

// screenshot takes a picture of the whole screen, keeps it where the check says, and judges it by what the check asks of
// it. The size of the picture is in stdout.
func (s *session) screenshot(ctx context.Context, in params.DisplayScreenshot) (spec.CheckOutput, error) {
	if in.Artifact_min_dimensions != "" && !dimensions.MatchString(string(in.Artifact_min_dimensions)) {
		return spec.CheckOutput{}, callerror.Errorf("invalid", "artifact_min_dimensions is %q, want a size such as 1280x800", in.Artifact_min_dimensions)
	}
	// grim waits for a picture of every screen, and for one that the compositor has switched off it waits for ever.
	var screens []area
	if out, err := s.ask(ctx, s.of.screens, &screens); err != nil || out.ExitStatus != 0 {
		return out, err
	}
	for _, screen := range screens {
		if screen.dark {
			return missing("the screen %s is switched off, so no picture can be taken", screen.name), nil
		}
	}
	// The output of a command is text, so the picture is sent as base64. grim comes first, or its exit status is lost.
	out, err := s.run(ctx, `picture=$(mktemp) && grim "$picture" && base64 "$picture"; status=$?; rm -f "$picture"; exit $status`)
	if err != nil || out.ExitStatus != 0 {
		return out, err
	}
	picture, err := base64.StdEncoding.DecodeString(out.Stdout)
	if err != nil {
		return spec.CheckOutput{}, callerror.Errorf("internal", "the picture: %s", err)
	}
	size, err := png.DecodeConfig(bytes.NewReader(picture))
	if err != nil {
		return spec.CheckOutput{}, callerror.Errorf("internal", "the picture: %s", err)
	}
	return judge(in, picture, fmt.Sprintf("%dx%d\n", size.Width, size.Height))
}

// judge keeps the picture where the check says, and has exit status 1 when it is not what the check asks for.
func judge(in params.DisplayScreenshot, picture []byte, size string) (spec.CheckOutput, error) {
	if in.Artifact == "" {
		dir, err := os.MkdirTemp("", "display-")
		if err != nil {
			return spec.CheckOutput{}, err
		}
		defer func() { _ = os.RemoveAll(dir) }()
		in.Artifact = spec.AbsPath(filepath.Join(dir, "screenshot.png"))
	} else if err := os.MkdirAll(filepath.Dir(string(in.Artifact)), 0o755); err != nil {
		return spec.CheckOutput{}, err
	}
	if err := os.WriteFile(string(in.Artifact), picture, 0o600); err != nil {
		return spec.CheckOutput{}, err
	}
	raw, err := json.Marshal(in)
	if err != nil {
		return spec.CheckOutput{}, err
	}
	var asked map[string]any
	if err := json.Unmarshal(raw, &asked); err != nil {
		return spec.CheckOutput{}, err
	}
	err = sdk.RunArtifactValidators(&spec.Step{Input: asked})
	if errors.Is(err, exec.ErrNotFound) {
		return spec.CheckOutput{}, callerror.Errorf("unavailable", "%s", err) // the picture was not judged
	}
	if err != nil {
		out := missing("%s", strings.TrimSpace(err.Error()))
		out.Stdout = size
		return out, nil
	}
	return spec.CheckOutput{Stdout: size}, nil
}
