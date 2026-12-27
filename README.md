# plugin-display

The `display` check verb: observes the screen of the venue, the place a check runs in, such as a container or a virtual
machine. It reports a picture of the screen, the
windows, surfaces and outputs on it, or the clipboard. Core compares what it saw with what the check expects.

## What it provides

- `verb:display` — takes one of six operations:

| Operation | What the check sees | Exit status 1 |
|---|---|---|
| `status` | the compositor and its version in `stdout` | only as below |
| `screenshot` | the size of the picture in `stdout`, such as `1280x800` | the picture is not what the check asks for, or a screen is switched off so that none can be taken |
| `window` | the windows with this `app_id` and `title`, one per line, or all of them | there is none |
| `surface` | the surfaces with this `name`, `width` and `height`, one per line, or all of them | there is none |
| `screen` | the same for the screens in use, by the name of their output, such as `eDP-1` | there is none |
| `clipboard` | the text on the clipboard in `stdout` | it has no text: it is empty or has, for example, a picture |

Every operation has exit status 1 when no compositor runs in the venue, so a check with `retry` can wait for one. `stderr`
says the reason for an exit status 1.

A check that names no `exit_status` expects 0. With `present: false`, a surface or a screen has exit status 0 when a
compositor runs and shows none, and 1 when there is one. For a window that must not be there, write `exit_status: 1` beside `display:`,
and put a check of `status` before it: without a compositor the exit status is 1 as well. The same holds for a clipboard that
must be empty.

| Compositor | Operations |
|---|---|
| sway | all but `surface`, because sway lists none: the check ends with an error that says so |
| Hyprland | all |

In three more cases the plugin cannot say what is on the screen. The check then ends with an error, whatever exit status it
expects:

- Another compositor runs there, or a sway that was started with a `SWAYSOCK` of its own.
- The user of the check can open more than one session, for example one compositor inside another.
- `artifact_contains_text` is asked, and `tesseract` is missing.

## Use it

The verb is built into charly from the first release that carries it. Until then a project names the plugin:

```yaml
plugin:
    display: "@github.com/opencharly/plugin-display:latest"
```

A check in a candy or a deployment names only the operation:

```yaml
- check: the desktop is up
  display: {status: {}}
  retry: {until: 60s}

- check: the terminal is open
  display: {window: {app_id: foot}}

- check: the prompt can be read on the screen
  display:
    screenshot:
      artifact: /tmp/desktop.png
      artifact_not_uniform: true
      artifact_contains_text: "user@host"

- check: the bar is 1920 wide
  display: {surface: {name: omarchy-bar, width: 1920}}

- check: the launcher is closed
  display: {surface: {name: launcher, present: false}}

- check: the clipboard has the line
  display: {clipboard: {}}
  stdout: {equals: "echo hello"}
```

- **A window** stands in `stdout` as its application, a tab and its title. `app_id` and `title` are compared as a whole; for
  a part of a title use `stdout: {contains: …}`. An X11 window has its class as the application.
- **A screen** stands there as its name twice and its size, in the form of a surface. Hyprland does not list a screen that
  mirrors another one.
- **A surface** is what the desktop draws beside the windows, such as a bar or a background, by the namespace its program
  gives it. It stands in `stdout` as its name, its screen and its size, with tabs between them. One that is moved off its
  screen is not there.
- **A size** is the one windows are laid out in: a screen of 3840x2160 pixels at scale 2 is 1920x1080. A picture has the
  size in pixels.
- **A picture** shows all screens. `artifact` is a PNG file on the host, and it stays there also when the check fails; without it no
  file is kept.
  `artifact_min_bytes`, `artifact_min_dimensions` (`1280x800`), `artifact_not_uniform` and `artifact_contains_text` say what
  the picture has to be. Text is found whatever its case, and small or colored text may be read wrong.
- **The verb changes nothing.** To press a key, to click or to copy is the command of a `run:` step.
- **The venue** needs the tool of its compositor (`swaymsg` or `hyprctl`), `grim` for a picture,
  and `wl-paste` for the clipboard. When one of them is missing, the exit status is 127.
- **The host**, the machine you run charly on, needs `tesseract` with its English data for `artifact_contains_text`. The plugin names the
  packages, and `charly local-install` installs them.
- **The user of the check** (`run_as`) has to be the one the session belongs to, or `root`.

Full reference: https://opencharly.ai/reference/plugin/github-com-opencharly-plugin-display/plugin-display/

## OpenCharly

**The hive coding tool for you and your agents.**

- Documentation: https://opencharly.ai
- Development happens in the [opencharly/opencharly](https://github.com/opencharly/opencharly) umbrella: its README is the development setup, its `AGENTS.md` is the rulebook.
- Issues: file them in this repository, through the org issue form.
