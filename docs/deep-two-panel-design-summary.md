# Deep: Two-Panel Design Summary

Oct 30, 2026 · updated Nov 25, 2026 · @Steve

## Overview

Deep's UI is one page (`ui/notebook.html`, `develop` branch). From left to right it has a narrow menu bar, a sidebar, an editor panel and a stream of posts, with draggable dividers between the panels.

- **Menu bar:** a 48px vertical strip down the left edge, always visible. It holds the Quick note item, the Notebook item and the theme toggle. Quick note shows the quick editor; Notebook returns to the notebook last opened (dimmed until one has been opened). Exactly one of the two is highlighted. Returning does not reload the document, so unsaved edits stay in the editor; only the stream is refreshed.
- **Sidebar:** the notebook list. It starts open the first time, closes with the close icon in its header, and comes back with the open icon in the main header next to the title (shown only while the sidebar is closed). When closed it takes up no space. The open or closed choice is remembered across visits.
- **Main area:** a header across the top shows the title ("Quick note" or the notebook's `#tag`), with the open icon beside it when the sidebar is closed. Below it is the quick-compose editor (home) or the notebook (document plus post stream).
- **Layout:** a CSS grid (`240px 4px 1fr` with the sidebar open, `1fr` when closed), and `1fr 4px 1fr` inside a notebook.
- **Resizing:** dragging a divider resizes the panel to its left. Minimum widths keep a panel from collapsing (160px for the sidebar, 240px for the document).
- **Small screens:** below 750px the menu bar becomes a horizontal strip, the panels stack vertically, the dividers are hidden, and the left panel is capped at 40% of viewport height.

## Notebook view

Shown when a topic (`#tag`) is open: the left panel holds the document, and the right panel holds the posts that feed it.

- **Left panel (sticky):** the notebook's Markdown document in a plain textarea, with the `#tag` label above it and a status line and Save button below. The document is edited as Markdown source rather than in a rich text editor.
- **Right panel (scrolling):** the stream of posts carrying that tag, newest first, one page at a time (50 posts by default). A **Load older posts** button under the list adds the next page without touching the document text. Each post shows its date, a "Merged" badge if it has been merged before, an "Archived" badge if it is archived, a **Merge →** button, and an **Archive** / **Unarchive** button.
- **Merge:** inserts the post's text into the document at the cursor, or over the current selection, adding paragraph breaks as needed. The status then reads "Merged — not yet saved."
- **Save:** creates a new immutable document version that supersedes the previous one and records which posts were merged in. The view then reloads, so the stream and badges refresh.
- **Archive:** sets a post aside without deleting it. Archiving is per notebook: a post tagged for several notebooks is hidden only in the one it was archived in, and it never changes the post's text. Posts archived while archiving was global stay hidden everywhere until unarchived in a notebook, which brings them back there only. Archived posts are left out of the stream by default. The footer shows the count ("Showing X of Y posts") and a **Show N archived** / **Hide archived** toggle. Archiving, unarchiving and the toggle update the stream in place and never reload the document text.

## Home view

This is the first screen whenever no notebook is open, so you can start writing without choosing a notebook first.

- **Sidebar (240px when open):** a scrollable list of known notebooks (tags), with `uncategorized` listed first.
- **Main area:** a quick-compose editor. Text with a `#tag` is stored as written, and untagged text gets `#uncategorized` appended.
- **Navigation:** the **Quick note** (document icon) item in the menu bar returns here from any open notebook.

## Design intent

The left panel is where you work on the durable document, and the right panel is where raw posts accumulate. Moving text from right to left (Merge) is the core gesture.

Both views share one structure and one resizable divider, so switching between the home screen and a notebook feels consistent. The panels are plain and Markdown-based on purpose: Deep is experimental, and the merge model is still being explored.
