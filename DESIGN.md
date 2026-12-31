# DESIGN.md — plugin-display: the verb `display`

The umbrella `DESIGN.md` holds the laws and the rules general to every word. This file holds the design of
the `display` check verb, which this repository serves. Its rules have ids of their own, `D-DISPLAY-<n>`.

**D-DISPLAY-1 The `display` check verb observes the screen of the place the check runs in, and reports what
it saw for core to compare.** It takes one of six operations: `status` (the compositor and its version in
`stdout`), `screenshot` (the size of the picture in `stdout`), `window` (the windows with this `app_id` and
`title`, one per line, or all of them), `surface` (the surfaces with this `name`, `width` and `height`, one
per line, or all), `screen` (the screens in use, by the name of their output such as `eDP-1`) and
`clipboard` (the text on the clipboard in `stdout`). None presses a key, moves a window or starts a program:
the verb changes nothing, and an action on a screen is the command of a `run:` step. It needs the venue's
compositor sockets, so core runs its tools for it.

**D-DISPLAY-2 Each operation exits 1 when the result is absent:** `window`, `surface` and `screen` when
there is none — with `present: false` a surface or a screen has exit status 0 when a compositor runs and
shows none and 1 when there is one, while for a window that must not be there one writes `exit_status: 1`
beside `display:` and puts a check of `status` before it — the same holds for a clipboard that must be empty; `clipboard` when it has no text; `screenshot`
when the picture is not what the check asks for or a screen is switched off; and every operation when no
compositor runs in the venue, so a check with `retry` can wait for one. `stderr` says the reason for an
exit status 1. A check that names no `exit_status` expects 0.

**D-DISPLAY-3 A window stands in `stdout` as its application, a tab and its title; `app_id` and `title`
are compared as a whole (for a part of a title use `stdout: {contains: …}`), and an X11 window has its class as
the application.** A screen stands there as
its name twice and its size, in the form of a surface; Hyprland does not list a screen that mirrors another
one. A surface is what the desktop draws beside the windows, by the namespace its program gives it; it
stands in `stdout` as its name, its screen and its size with tabs between them, and one moved off its
screen is not there. A size is the one windows are laid out in (a screen of 3840x2160 pixels at scale 2 is
1920x1080); a picture has the size in pixels.

**D-DISPLAY-4 A picture shows all screens; the check compares it and names `artifact`, the absolute path of
a PNG file on the host that an action of the node's plan with `run` writes and that stays there also when
the check fails — the check's `read` never writes it (D-WORD-2), and without a path no file is kept.**
`artifact_min_bytes`,
`artifact_min_dimensions` (`1280x800`), `artifact_not_uniform` and `artifact_contains_text` say what the
picture has to be; text is found whatever its case, and small or colored text may be read wrong.

**D-DISPLAY-5 `sway` answers all operations but `surface` (it lists none, and the check ends with an error
that says so); `Hyprland` answers all.** The check ends with an error, whatever exit status it expects,
when another compositor runs there or a sway was started with a `SWAYSOCK` of its own, when the user of the
check can open more than one session, or when `artifact_contains_text` is asked and `tesseract` is missing.

**D-DISPLAY-6 The venue needs the tool of its compositor (`swaymsg` or `hyprctl`), `grim` for a picture and
`wl-paste` for the clipboard; when one of them is missing, the exit status is 127.** The host needs
`tesseract` with its English data for `artifact_contains_text` — the plugin names the packages, and `charly
local-install` installs them — and the user of the check (`run_as`) has to be the one the session belongs
to, or `root`.

## Shapes

`schema/display.cue` holds `#DisplayCheck` with its six alternates, `#DisplayAccess`, `#DisplayScreenshot`,
`#DisplayWindow`, `#DisplaySurface` and `#DisplayScreen`.
