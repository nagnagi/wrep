# wrep

<p align="center">
  A single-binary CLI that lists the windows open in a Wayland compositor (Hyprland, sway, niri, or any compositor with wlr-foreign-toplevel-management) and switches between them from a dmenu-compatible launcher such as fuzzel
</p>

<p align="center">
  <img src="https://img.shields.io/badge/Go-1.27%2B-00ADD8?logo=go&logoColor=white" alt="Go 1.27+">
  <img src="https://img.shields.io/badge/license-MIT-blue" alt="MIT License">
</p>

<!-- Logo: none yet -->

```console
$ wrep list
 1 Firefox - GitHub
 2 kitty
10 nvim

$ wrep list --format full
 1  Firefox - GitHub - firefox
 2  kitty - kitty
10  nvim - neovim
```

## Installation

At runtime you need a supported Wayland compositor (see [Backends](#backends)) and, for `wrep switch`, one of fuzzel, rofi, wofi, or dmenu. Go is needed at build time only.

```sh
git clone https://github.com/nagnagi/wrep.git
cd wrep
./install.sh
```

`install.sh` builds wrep and installs it to `~/.local/bin`. To install somewhere else, set `PREFIX` or pass `-d`.

```sh
PREFIX="$HOME/opt" ./install.sh   # installs to ~/opt/bin
./install.sh -d /usr/local/bin
```

To build manually:

```sh
go build -o wrep .
```

This produces a single static binary (~4.5 MB).

### Arch Linux (PKGBUILD)

A `PKGBUILD` is provided in this repository:

```sh
makepkg -si
```

## Backends

wrep picks a backend from the session environment. Override it with `--backend <name>` or `WREP_BACKEND=<name>`.

| Backend | Detected by | Lists via | Focuses via | Workspaces |
|---|---|---|---|---|
| `hyprland` | `HYPRLAND_INSTANCE_SIGNATURE` | `hyprctl clients -j` | `hyprctl dispatch` | yes |
| `sway` | `SWAYSOCK` | `swaymsg -t get_tree` | `swaymsg [con_id=N] focus` | yes |
| `niri` | `NIRI_SOCKET` | `niri msg --json windows` | `niri msg action focus-window` | yes |
| `wlr` | `WAYLAND_DISPLAY` | wlr-foreign-toplevel-management protocol | the same protocol | no |

`wlr` is the fallback for any other compositor that implements `zwlr_foreign_toplevel_manager_v1` (labwc, river, Wayfire, and others). wrep speaks the Wayland wire protocol itself, so it needs no extra tool at runtime. The protocol has no workspaces, so lines show only the title. Its window IDs are positions in the compositor's announcement order. `wrep switch` focuses exactly the window you picked, but an ID passed to a later `wrep focus` stays valid only while no window opens or closes in between. GNOME and KDE Plasma do not implement the protocol and are not supported.

## Features

- The window list is fetched fresh on every invocation.
- `wrep list` shows open windows as `<workspace> <title>`, with the workspace right-aligned to two digits; `--format full` appends the app ID (`<workspace>  <title> - <app_id>`). Backends without workspaces omit the workspace column.
- `wrep switch` pipes the list into a dmenu-compatible launcher (fuzzel by default; rofi, wofi, dmenu also supported) and focuses the selected window.
- App icons in the launcher are resolved from each window's app ID via the matching `.desktop` file (`Icon=` key) and the XDG icon theme. Disable with `--icon=false`; use `--icon-map <file>` for explicit `class=icon` mappings (built-in defaults such as `footclient` -> `utilities-terminal` apply).
- Hidden windows (Hyprland special workspaces and inactive group members, the sway scratchpad, minimized windows under `wlr`) and empty-title windows are left out by default; include them with `--all`.
- `wrep list --json` prints `[{"id", "title", "app_id", "workspace", "hidden"}, ...]` in the same shape for every backend.
- Each backend validates window IDs before they reach a command line. Hyprland focus falls back from the legacy `dispatch focuswindow address:...` syntax to the Hyprland 0.55+ Lua form.

## Usage

```sh
wrep list [--json] [--all] [--format short|full]      # list open windows
wrep switch [--launcher fuzzel] [--prompt "Window> "]  # pick a window in a launcher and focus it
               [--all] [--format short|full] [--icon=false] [--icon-map <file>]
wrep focus 0x55a1b9c2fb30                              # focus a window by the ID `list` prints
```

Every command accepts `--backend auto|hyprland|sway|niri|wlr`.

| Command | Action |
|---|---|
| `wrep list` | List open windows |
| `wrep switch` | Pick a window in a launcher and focus it |
| `wrep focus <id>` | Focus a window by ID |

For the options of each command, run `wrep <command> -h`.

Example keybinds:

```lua
-- Hyprland (hyprland.lua)
hl.bind("SUPER", "W", function() hl.exec_cmd("wrep switch --launcher fuzzel") end)
```

```
# sway (~/.config/sway/config)
bindsym $mod+w exec wrep switch
```

```kdl
// niri (~/.config/niri/config.kdl)
binds {
    Mod+W { spawn "wrep" "switch"; }
}
```

## License

[MIT License](LICENSE)

## Contributing

Issues and pull requests are welcome. Before you open a pull request, make sure that the tests pass.

```sh
go test ./...   # run tests
go vet ./...    # static analysis
```

Layout:

```
main.go                  # entry point
internal/window/         # Window type, filtering, line formatting, icon resolution
internal/desktop/        # .desktop file lookup (class -> Icon)
internal/backend/        # Backend interface and environment detection
internal/backend/hyprland/  # hyprctl
internal/backend/sway/      # swaymsg
internal/backend/niri/      # niri msg
internal/backend/wlr/       # Wayland wire client for wlr-foreign-toplevel-management
internal/launcher/       # handing the list to fuzzel / wofi / rofi / dmenu
internal/cli/            # list / switch / focus commands
```
