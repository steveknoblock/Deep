# Deep: Two-Panel Design Summary

Oct 30, 2026 · updated Nov 25, 2026 · @Steve

## Overview

Deep's UI is one page (`ui/notebook.html`, `develop` branch). It has two views, chosen from the menu bar: **Quick note** (a menu bar and the quick editor) and **Notebook** (a menu bar, the notebook list, an editor panel and a stream of posts), with draggable dividers between the panels.

- **Menu bar:** a 48px vertical strip down the left edge, always visible. It holds the Quick note item, the Notebook item, the Export backup button and the theme toggle (the last two pinned to the bottom). Both items are views and neither is ever dimmed. Exactly one is highlighted: the one for the view on screen. The highlight never means "the list is open".
- **Quick note view:** the quick editor only. The notebook list is not shown here, and neither is the open icon.
- **Notebook view:** the notebook list on the left, then the document and the stream. Clicking the Notebook item shows this view. If a notebook was open before, it comes back without reloading the document, so unsaved edits stay in the editor; only the stream is refreshed. If none has been opened yet, the view shows the list and "Choose a notebook from the list."
- **Notebook list:** it belongs to the Notebook view. It starts open the first time, closes with the close icon in its header, and comes back with the open icon in the main header next to the title (shown only in the Notebook view, and only while the list is closed). When closed it takes up no space. The open or closed choice is remembered across visits and restored whenever you return to the Notebook view. With no notebook open yet, the list stays open and has no close icon, whatever the saved choice, because it is the only way forward; the saved choice is not changed.
- **Main area:** a header across the top shows the title ("Quick note", "Notebooks" while none is chosen, or the notebook's `#tag`), with the open icon beside it when the list is closed in the Notebook view. Below it is the quick-compose editor (Quick note) or the notebook (document plus post stream).
- **Layout:** a CSS grid (`240px 4px 1fr` with the list open, `1fr` when it is closed or in Quick note), and `1fr 4px 1fr` inside a notebook.
- **Resizing:** dragging a divider resizes the panel to its left. Minimum widths keep a panel from collapsing (160px for the sidebar, 240px for the document).
- **Small screens:** below 750px the menu bar becomes a horizontal strip, the panels stack vertically, the dividers are hidden, and the left panel is capped at 40% of viewport height.

## Notebook view

Shown when a topic (`#tag`) is open: the left panel holds the document, and the right panel holds the posts that feed it.

- **Left panel (sticky):** the notebook's Markdown document in a plain textarea, with the `#tag` label above it and a status line and Save button below. The document is edited as Markdown source rather than in a rich text editor.
- **Right panel (scrolling):** the stream of posts carrying that tag, newest first, one page at a time (50 posts by default). A **Load older posts** button under the list adds the next page without touching the document text. Each post shows its date, a "Merged" badge if it has been merged before, an "Archived" badge if it is archived, a **Merge →** button, and an **Archive** / **Unarchive** button.
- **Merge:** inserts the post's text into the document at the cursor, or over the current selection, adding paragraph breaks as needed. The status then reads "Merged — not yet saved."
- **Save:** creates a new immutable document version that supersedes the previous one and records which posts were merged in. The view then reloads, so the stream and badges refresh.
- **Archive:** sets a post aside without deleting it. Archiving is per notebook: a post tagged for several notebooks is hidden only in the one it was archived in, and it never changes the post's text. Posts archived while archiving was global stay hidden everywhere until unarchived in a notebook, which brings them back there only. Archived posts are left out of the stream by default. The footer shows the count ("Showing X of Y posts") and a **Show N archived** / **Hide archived** toggle. Archiving, unarchiving and the toggle update the stream in place and never reload the document text.

## Quick note view

This is the first screen after sign-in, so you can start writing without choosing a notebook first.

- **Main area:** a quick-compose editor. Text with a `#tag` is stored as written, and untagged text gets `#uncategorized` appended.
- **Navigation:** the **Quick note** (document icon) item in the menu bar returns here from the Notebook view. The **Notebook** item goes the other way.

## Notebook list

- **Notebook list (240px when open):** a scrollable list of known notebooks (tags), with `uncategorized` listed first. It appears only in the Notebook view.

## Design intent

The left panel is where you work on the durable document, and the right panel is where raw posts accumulate. Moving text from right to left (Merge) is the core gesture.

Both views share one structure and one resizable divider, so switching between the home screen and a notebook feels consistent. The panels are plain and Markdown-based on purpose: Deep is experimental, and the merge model is still being explored.
