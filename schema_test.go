package display

import (
	"os"
	"testing"

	"cuelang.org/go/cue"
	"cuelang.org/go/cue/cuecontext"

	"github.com/opencharly/sdk/plugintest"
	"github.com/opencharly/spec/schemacompose"
)

func TestTheSchemaTakesOneOperation(t *testing.T) {
	plugintest.Schema(t, map[string]map[string]bool{"#DisplayCheck": {
		`{status: {}}`:     true,
		`{clipboard: {}}`:  true,
		`{window: {}}`:     true,
		`{surface: {}}`:    true,
		`{screen: {}}`:     true,
		`{screenshot: {}}`: true,
		`{window: {app_id: "foot", title: "a b"}}`:                                   true,
		`{surface: {name: "omarchy-bar", present: true, width: 1280, height: 32}}`:   true,
		`{screen: {name: "eDP-1", present: false}}`:                                  true,
		`{screenshot: {artifact: "/tmp/a.png", artifact_min_bytes: 4096}}`:           true,
		`{screenshot: {artifact_min_dimensions: "2x1", artifact_not_uniform: true}}`: true,
		`{screenshot: {artifact_contains_text: "user@host"}}`:                        true,
		`{screenshot: {artifact: "a.png"}}`:                                          false,
		`{screenshot: {artifact_min_bytes: 0}}`:                                      false,
		`{surface: {width: 0}}`:                                                      false,
		`{window: {class: "foot"}}`:                                                  false,
		`{window: {present: false}}`:                                                 false,
		`{status: {}, clipboard: {}}`:                                                false,
		`{click: {x: 1, y: 1}}`:                                                      false,
		`{status: {}, phase: "ready"}`:                                               false,
		`{method: "status"}`:                                                         false,
		`{display: {status: {}}}`:                                                    false,
		`"status"`:                                                                   false,
		`{}`:                                                                         false,
	}})
}

func TestACheckExpectsWhatItNamesToBeThere(t *testing.T) {
	ctx := cuecontext.New()
	module, err := schemacompose.ServedSchema(ctx, os.DirFS("."), "schema")
	if err != nil {
		t.Fatal(err)
	}
	for _, operation := range []string{"surface", "screen"} {
		check := module.LookupPath(cue.ParsePath("#DisplayCheck")).Unify(ctx.CompileString("{" + operation + `: {name: "a"}}`))
		if present, err := check.LookupPath(cue.ParsePath(operation + ".present")).Bool(); err != nil || !present {
			t.Errorf("%s: present is %t, %v; want true", operation, present, err)
		}
	}
}

func TestTheVerbNeedsExecAlone(t *testing.T) {
	plugintest.Schema(t, map[string]map[string]bool{"#DisplayAccess": {
		`["exec"]`:            true,
		`["exec", "display"]`: false,
		`["display"]`:         false,
		`[]`:                  false,
	}})
}
