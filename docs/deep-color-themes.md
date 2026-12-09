# Deep Color Themes
 
Source: `ui/notebook.html` and `ui/toast.css` (dark mode and the theme toggle are merged to `develop`). Every color is a CSS variable in `:root`; the dark themes only override variables.
 
## Switching themes
 
The `<head>` script sets `data-theme` on `<html>` before first paint. A saved `deep_theme` value in localStorage wins; otherwise it follows the OS light/dark setting (`light` or `dark`).
 
**On-screen toggle:** a round button at the bottom of the menu bar (right end of the strip below 750px). It shows a moon in light mode (click for dark) and a sun in dark mode (click for light), and saves the choice to `deep_theme`. It only switches between `light` and `dark`: `rpc-dark` counts as dark, so clicking the toggle from `rpc-dark` goes to `light`, and the next click goes to plain `dark`. `rpc-dark` is still reached through localStorage.
 
| Theme | `data-theme` | Try it |
|---|---|---|
| Light (default) | `light` | `localStorage.setItem('deep_theme','light')` |
| Dark | `dark` | `localStorage.setItem('deep_theme','dark')` |
| Rifle Paper Co. dark | `rpc-dark` | `localStorage.setItem('deep_theme','rpc-dark')` |
 
For `rpc-dark`, run the line in the browser console and reload (hard reload: Ctrl/Cmd + Shift + R).
 
## Variables by theme
 
| Variable | Used for | Light | Dark | RPC dark |
|---|---|---|---|---|
| `--bg` | Page background, editor panel | `#eeeeee` | `#000000` | `#181818` Obsidian Black |
| `--surface` | Header, menu bar, sidebar, post cards | `#e4e4e4` | `#1a1a1a` | `#1E2028` Midnight Noir |
| `--surface2` | Buttons; hover and active highlight | `#d8d8d8` | `#444444` | `#272D45` Deep Navy |
| `--border` | Borders and dividers | `#cccccc` | `#3b3b3b` | `#272727` Charcoal |
| `--rail-bg` | Open sidebar background | `--bg` | `--surface` | `--surface` |
| `--field-bg` | Text area background | `--surface` | `#000000` | `#181818` Obsidian Black |
| `--field-border` | Text area border | `--border` | `#1a1a1a` | `#1E2028` Midnight Noir |
| `--accent` | Primary buttons, links, active tag, merge buttons | `#3377aa` | `#5ba3d9` | `#F2B749` Marigold Yellow |
| `--accent-dim` | Primary button hover, Merged badge | `#255580` | `#4a90c8` | `#FD9162` Coral Orange |
| `--on-accent` | Text on accent buttons | `#ffffff` | `#000000` | `#181818` Obsidian Black |
| `--text` | Body text | `#000000` | `#ffffff` | `#F7F3ED` Warm Cream |
| `--text-dim` | Secondary text | `#666666` | `#b0b0b0` | `#A594B8` Lavender Mist |
| `--text-muted` | Hints, dates, empty-state text | `#999999` | `#9a9a9a` | `#5E8C6A` Sage Leaf |
| `--danger` | Sign-out hover, failed posts, load errors | `#cc3333` | `#ff6b6b` | `#D94E70` Magenta Rose |
| `--danger-soft` | Error label in the toast | `#ff8888` | `#ff8888` (not overridden) | `#F89492` Blush Pink |
| `--toast-bg` | Toast background | `--text` | `#333333` | `#272D45` Deep Navy |
| `--toast-fg` | Toast text | `--bg` | `#ffffff` | `#F7F3ED` Warm Cream |
 
Fonts (`--mono`, `--sans`, `--serif`) and `--radius` are the same in every theme.
 
## Decisions
 
- Text areas have their own `--field-bg` and `--field-border` so they can differ from the panels. The light values equal the previous look.
- Text areas have no focus border color (the `.doc-textarea:focus` rule was removed, in all themes). The blinking cursor is the only focus cue.
- The open sidebar uses `--rail-bg`, which matches the menu bar in both dark themes and leaves light mode unchanged.
- The toast was built by swapping `--text` and `--bg`, which broke in dark mode, so it has `--toast-bg` and `--toast-fg`.
- Dark `--surface` went from `#333333` to `#262626` to `#1a1a1a` after review. `--field-border` was set to match.
- The theme toggle's icon shows the mode you would switch to (moon in light mode, sun in dark mode). Its tooltip and `aria-label` say "Switch to dark mode" or "Switch to light mode".
 
## Rifle Paper Co. swatches
 
Defined as `--rpc-*` variables in `:root`. Contrast is measured against the page or panel color each one is used on.
 
| Variable | Value | Role in `rpc-dark` |
|---|---|---|
| `--rpc-classic-charcoal` | `#272727` | `--border` |
| `--rpc-classic-deep-green` | `#294133` | Not used yet |
| `--rpc-classic-forest-green` | `#214232` | Not used yet |
| `--rpc-classic-warm-cream` | `#F7F3ED` | `--text`, `--toast-fg` |
| `--rpc-classic-deep-navy` | `#272D45` | `--surface2`, `--toast-bg` |
| `--rpc-classic-muted-periwinkle` | `#676986` | Not used yet (3.0:1 on panels, too dim for text) |
| `--rpc-classic-warm-gold` | `#867456` | Not used yet (3.6:1 on panels, too dim for text) |
| `--rpc-classic-crimson` | `#A81E2C` | Not used yet |
| `--rpc-classic-coral-orange` | `#FD9162` | `--accent-dim` |
| `--rpc-classic-blush-pink` | `#F89492` | `--danger-soft` |
| `--rpc-floral-obsidian-black` | `#181818` | `--bg`, `--field-bg`, `--on-accent` |
| `--rpc-floral-midnight-noir` | `#1E2028` | `--surface`, `--field-border` |
| `--rpc-floral-magenta-rose` | `#D94E70` | `--danger` (4.1:1 on panels) |
| `--rpc-floral-marigold-yellow` | `#F2B749` | `--accent` |
| `--rpc-floral-botanical-teal` | `#2B7A78` | Not used yet |
| `--rpc-floral-sage-leaf` | `#5E8C6A` | `--text-muted` (4.2:1 on panels) |
| `--rpc-floral-lavender-mist` | `#A594B8` | `--text-dim` |
 
## Contrast notes
 
- Dark theme: `--text-muted` on `--surface` is about 4.5:1, and the Merged badge (`--accent-dim` text on `--surface`) is about 3.7:1 and may be hard to read.
- RPC dark: sage hint text (4.2:1) and magenta error text (4.1:1) are just under the 4.5:1 guideline.
 
## Open items
 
- Decide whether the toggle should also offer `rpc-dark` (for example a cycle of light, dark and RPC dark, or a small theme menu). Today `rpc-dark` is localStorage-only.
- Decide whether to use teal, the greens or crimson as a second accent or status color in `rpc-dark`.
- `Palette` in `deep-css-colors.xlsx` still shows only the light theme. The dark and RPC values are on the `Dark palette` and `RPC palette` sheets.
 
