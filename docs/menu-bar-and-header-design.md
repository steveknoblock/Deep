# Deep: menu bar views and notebook header (design notes, 2026-11-29, revised 2026-12-06)

Status: merged to `develop`. The header and the first Notebook menu item (2026-11-29/30) came in with `feature/notebook-header` (merge commit `fb6720d`). The 2026-12-06 revision below came in with `feature/menu-bar-views` (commit `80d9158`). Sits next to the "menu bar chooses between sidebar menus" item in `design-backlog.md`.

## Problem (2026-11-29)
- The Notebooks icon's pressed state meant "sidebar open". The Quick note icon's pressed state means "home view showing". Both used `.icon-btn[aria-pressed="true"]`, so both could be highlighted at once.
- The notebook list sidebar was reachable only through one unlabeled menu bar icon.
- Going back to the open notebook from Quick note meant picking it from the list again.

## Decided and built (2026-11-29/30)
- Keep the Notebooks panel and keep its close icon in the panel header.
- A header across the top of the editor and stream (merge) panels shows the title: "Quick note" or the notebook's `#tag`.
- The old Notebooks (sidebar) icon was removed from the menu bar. The menu bar holds two view icons, Quick note and Notebook, plus the theme toggle. Exactly one view icon is highlighted.
- The Notebook icon returned to the last notebook without reloading the document, so unsaved edits stay in the editor. Only the stream is refreshed (quick notes written meanwhile may carry the tag).
- The sidebar is open the first time (nothing stored in `deep_sidebar_open`); a saved choice wins afterwards.
- The post count moved from the stream footer to the header, next to the title: "1,240 posts", plus " · N archived" while archived posts are hidden. This covers the "show the number of posts above the list" backlog item. The footer keeps the Show/Hide archived toggle and the Load older posts button, and hides itself when neither is needed. The "Showing X of Y" wording is gone.
- Tested in a headless browser with a stub API. Not tested signed in.

## Revised 2026-12-06: Notebook is a view that includes the list

Problem Steve found: the Notebook icon was dimmed until a notebook had been opened, so the natural way to open the notebook list was disabled. The header open icon was a second way to reach the list, and it was visible in Quick note too.

Decided:
- Quick note and Notebook are both views. Neither is ever dimmed, and exactly one is lit: the one on screen. The highlight never means "the list is open".
- The notebook list belongs to the Notebook view. In Quick note there is no list and no open icon, so nobody has to go through the header from Quick note.
- Clicking Notebook shows the Notebook view with the list. If a notebook was open before, it comes back with its unsaved edits and a refreshed stream. If none has been opened yet, the view shows the list and "Choose a notebook from the list." Clicking Notebook while already in that view does nothing.
- The list's close icon and the header's open icon stay, and work only in the Notebook view. The open icon shows only there, and only while the list is closed.
- The saved open/closed choice (`deep_sidebar_open`) is restored whenever the Notebook view is shown. Exception: while no notebook is open, the list stays open and has no close icon, whatever the saved choice, because it is the only way forward. That does not change the saved choice.
- The header title reads "Notebooks" while none is chosen.
- The Notebook icon's tooltip is "Notebook", or "Notebook #tag" once one has been opened.

Built as one function, `syncLayout()` in `ui/notebook.html`, which sets the view classes, the pressed states, the title, the open icon and which of the three main sections shows. `showHome()`, `showNotebook()`, `openTag()`, `setRailCollapsed()` and `restoreRailState()` all end in it, so the icons, list and header cannot disagree.

Tested in a headless browser with a stub API (first visit, Notebook with nothing open, choosing a notebook, Quick note and back with unsaved text kept, closing and reopening the list, restored closed choice, closed choice with no notebook open, 600px width, no console errors). Confirmed working by Steve before merging. Not tested signed in by me.

Left as it was: the list's content is still only tags with a saved document (NB-4 in `deep-business-rules.md`), so a tag with posts and no document is still not openable from it.

## Still open
- Does the header title open a quick-switch dropdown (recent notebooks, search), or stay a plain title?
- Should the header carry the save state or a dirty marker?
- Save-before-switch when moving between notebooks (the document pane is shared): prompt, autosave, or a per-notebook buffer. Switching between Quick note and the notebook is already safe.
- Quick note view: right pane with recent posts (all tags, or this session only), clear and keep focus after a save.
- If a second sidebar menu is ever added, the Notebook view's list becomes one of several; see "Let the menu bar choose between sidebar menus" in `design-backlog.md`.
