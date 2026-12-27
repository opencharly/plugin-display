package display

import (
	"bytes"
	"encoding/json"
	"fmt"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/opencharly/spec/shellquote"
)

// compositor is what display asks of one compositor. A new compositor is a new row of compositors.
type compositor struct {
	name string
	// reach is the environment with which the compositor's tool reaches it, when it listens on this socket, or "".
	reach func(socket string) string
	// Each query reads its answer into the value session.ask is given: a string, []window or []area. A compositor
	// that cannot answer one has no command there.
	version, windows, surfaces, screens query
}

type query struct {
	command string
	read    func(answer []byte, into any) error
}

type window struct{ app, title string }

// area is a screen, or a surface on one, with its size in the units windows are laid out in.
type area struct {
	name, screen  string
	width, height int
	// dark is a screen of which the compositor draws no picture at the moment.
	dark bool
}

var compositors = []compositor{sway, hyprland}

func names() string {
	var all []string
	for _, c := range compositors {
		all = append(all, c.name)
	}
	return strings.Join(all, " or ")
}

// asked makes a query of a command and of the function that reads its JSON values.
func asked[T any](command string, read func(next func(any) error) (T, error)) query {
	return query{command, func(answer []byte, into any) error {
		seen, err := read(json.NewDecoder(bytes.NewReader(answer)).Decode)
		if err == nil {
			*into.(*T) = seen
		}
		return err
	}}
}

var swaySocket = regexp.MustCompile(`/sway-ipc\.[0-9]+\.[0-9]+\.sock$`)

// sway answers its IPC through swaymsg. It lists no surface of the layer shell.
var sway = compositor{
	name: "sway",
	reach: func(socket string) string {
		if !swaySocket.MatchString(socket) {
			return ""
		}
		return "SWAYSOCK=" + shellquote.ShellQuote(socket)
	},
	version: asked("swaymsg -r -t get_version", func(next func(any) error) (string, error) {
		var v struct {
			Version string `json:"human_readable"`
		}
		return v.Version, orMissing(next(&v), v.Version == "", "human_readable")
	}),
	windows: asked("swaymsg -r -t get_tree", func(next func(any) error) ([]window, error) {
		var root swayNode
		err := next(&root)
		return root.windows(nil), err
	}),
	screens: asked("swaymsg -r -t get_outputs", func(next func(any) error) ([]area, error) {
		var outputs []struct {
			Name   string
			Active bool
			Power  *bool // sway before 1.8 does not say it
			Rect   struct{ Width, Height int }
		}
		err := next(&outputs)
		var all []area
		for _, o := range outputs {
			if o.Active {
				all = append(all, area{o.Name, o.Name, o.Rect.Width, o.Rect.Height, o.Power != nil && !*o.Power})
			}
		}
		return all, err
	}),
}

type swayNode struct {
	Pid      int
	Name     string
	AppID    string                 `json:"app_id"`
	X11      struct{ Class string } `json:"window_properties"`
	Nodes    []swayNode
	Floating []swayNode `json:"floating_nodes"`
}

// windows adds the windows of the tree below a node. Only a window has the id of a process.
func (n swayNode) windows(all []window) []window {
	if n.Pid != 0 {
		all = append(all, window{n.AppID + n.X11.Class, n.Name}) // a window has one of the two
	}
	for _, inner := range append(n.Nodes, n.Floating...) {
		all = inner.windows(all)
	}
	return all
}

var hyprlandSocket = regexp.MustCompile(`^(.+)/hypr/([^/]+)/\.socket\.sock$`)

// hyprland answers through hyprctl.
var hyprland = compositor{
	name: "Hyprland",
	reach: func(socket string) string {
		at := hyprlandSocket.FindStringSubmatch(socket)
		if at == nil {
			return ""
		}
		return "XDG_RUNTIME_DIR=" + shellquote.ShellQuote(filepath.Clean(at[1])) + " HYPRLAND_INSTANCE_SIGNATURE=" + shellquote.ShellQuote(at[2])
	},
	version: asked("hyprctl -j version", func(next func(any) error) (string, error) {
		var v struct{ Tag string }
		err := next(&v)
		return v.Tag, orMissing(err, v.Tag == "", "tag")
	}),
	windows: asked("hyprctl -j clients", func(next func(any) error) ([]window, error) {
		var clients []struct{ Class, Title string }
		err := next(&clients)
		var all []window
		for _, c := range clients {
			all = append(all, window{c.Class, c.Title})
		}
		return all, err
	}),
	screens: asked("hyprctl -j monitors", func(next func(any) error) ([]area, error) {
		monitors, err := hyprlandMonitors(next)
		var all []area
		for _, m := range monitors {
			w, h := m.size()
			all = append(all, area{name: m.Name, screen: m.Name, width: w, height: h})
		}
		return all, err
	}),
	surfaces: asked("hyprctl -j monitors && hyprctl -j layers", func(next func(any) error) ([]area, error) {
		monitors, err := hyprlandMonitors(next)
		if err != nil {
			return nil, err
		}
		var layers map[string]struct {
			Levels map[string][]struct {
				Namespace  string
				X, Y, W, H int
			}
		}
		err = next(&layers)
		var all []area
		for _, m := range monitors {
			width, height := m.size()
			on := layers[m.Name].Levels
			for _, level := range []string{"0", "1", "2", "3"} { // from the background to the overlay
				for _, s := range on[level] {
					// A desktop hides a bar by moving it off its screen. Both stand in the layout of all screens.
					if s.X+s.W > m.X && s.X < m.X+width && s.Y+s.H > m.Y && s.Y < m.Y+height {
						all = append(all, area{name: s.Namespace, screen: m.Name, width: s.W, height: s.H})
					}
				}
			}
		}
		return all, err
	}),
}

type hyprlandMonitor struct {
	Name          string
	X, Y          int
	Width, Height int
	Scale         float64
	Transform     int
}

func hyprlandMonitors(next func(any) error) (all []hyprlandMonitor, err error) {
	err = next(&all)
	return all, err
}

// size is the size of the monitor in the layout: its pixels by its scale, turned as the monitor is.
func (m hyprlandMonitor) size() (width, height int) {
	width, height = m.Width, m.Height
	if m.Transform%2 == 1 { // a quarter turn, or three
		width, height = height, width
	}
	return int(float64(width)/m.Scale + 0.5), int(float64(height)/m.Scale + 0.5)
}

func orMissing(err error, missing bool, field string) error {
	if err == nil && missing {
		return fmt.Errorf("it has no %s", field)
	}
	return err
}
