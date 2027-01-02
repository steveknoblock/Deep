# Deep: business rules and logic

Written 2026-12-01 from the code on `develop` (commit `3116286`), the tests in `server/`, and the design notes in `docs/`. Rules are numbered so they can be referenced (for example "NB-4"). Each section names where the rule is enforced.

Updated 2026-12-03:

- Per-notebook archive (commit `a3037a7`, merged to `develop`): ARC-2 to ARC-6, ARC-9, ARC-11, STR-11, the vocabulary and the appendices.
- `feature/notebook-header` merged to `develop` (merge commit `fb6720d`): its rules moved from the old section 11 into UI-2, UI-4, UI-5 and the new UI-8.

Updated 2026-12-06:

- `feature/menu-bar-views` (commit `80d9158`) merged to `develop`: UI-1, UI-2, UI-5 and UI-8 now describe the Notebook menu item as a view that includes the list. `develop` matches this whole document.
- This document now lives in the repo at `docs/deep-business-rules.md`. Before this it existed only as a project document.

Two conventions:

- **Server** means Go code in `internal/notebook` and `server/`. **UI** means `ui/notebook.html`.
- A rule marked *(inferred)* depends on Hatcheck behavior that is not in this repo, or on a code path the tests do not cover. Treat it as a question to confirm, not a fact.

---

## 1. What Deep is

- **SYS-1.** Deep stores nothing itself. Every fact lives in Hatcheck as a stash, a tag, a name, or a relation. Deep composes those primitives into "notebooks".
- **SYS-2.** Deep never validates identity. It forwards the browser's session JWT (`Authorization: Bearer`) and optional capability token (`X-Capability-Token`) to Hatcheck on every call. Hatcheck decides what the caller may read or write. *(auth.go, hatcheckclient)*
- **SYS-3.** Everything Deep records is immutable or append-only. Nothing is edited or deleted: documents get new versions, posts are never changed, and "undo" is a newer relation.

### Vocabulary

| Term | What it is in Hatcheck |
| --- | --- |
| Post | An ordinary stash. Its `#tags` are indexed by Hatcheck's tag index. |
| Notebook | A tag (`#cooking`) plus its document and its stream. It has no object of its own. |
| Document | An ordinary stash, reachable through the name `deep/notebook/<tag>`. |
| Document version | Each saved document stash. Linked to its predecessor by `deep:supersedes`. |
| Merge record | A `deep:merged-from` relation from a document version to a post. |
| Archived flag | A `deep:archived-in` relation from a post to `"<tag>:true"` or `"<tag>:false"`, one notebook at a time. Older global `deep:archived` entries are still read. |
| Stream | Every post carrying the tag, newest first, minus the notebook's own document versions. |

---

## 2. Access and errors

- **AUTH-1.** Every Deep endpoint except `/ui/` requires an `Authorization: Bearer <jwt>` header. A missing or empty header returns 401 from Deep itself.
- **AUTH-2.** If Hatcheck answers 401 or 403, Deep passes that status through. Any other Hatcheck failure (unreachable, 5xx, malformed response) becomes 502. *(writeUpstreamError)*
- **AUTH-3.** UI: any 401 signs the user out, clears the stored tokens, and shows "Session expired". This is safe because Deep returns 401 only for a bad session; missing capabilities come back as 403. *(commit `885f55a`)*
- **AUTH-4.** Sign-in happens in Hatcheck. Hatcheck opens Deep with `session_jwt` and `capability_token` in the URL. Deep copies them into `sessionStorage` and immediately removes them from the address bar. With no session, the UI shows "Not signed in" with a link back to Hatcheck.
- **AUTH-5.** Per the archiving handoff notes, session JWTs last 5 minutes (Stytch). A page left open longer will hit AUTH-3 on its next call.

---

## 3. Posts and tags

- **POST-1.** A post is created from the home view's quick-compose editor (`POST /posts`). It is the only way to write a post from the UI.
- **POST-2.** Tag detection for quick notes uses the pattern `(^|\s)#[\p{L}\p{N}_-]+`: a `#` at the start of the text or after whitespace, followed by a letter, digit, underscore or hyphen. A Markdown heading such as `# Title` is not a tag. *(hasHashtag)*
- **POST-3.** If the text contains at least one tag, it is stored exactly as written. A post with several tags appears in the stream of each.
- **POST-4.** If it contains no tag, trailing newlines are trimmed and `\n\n#uncategorized` is appended. Every post therefore appears in at least one stream.
- **POST-5.** An empty body is rejected with 400. The UI also trims the text and does nothing if the result is empty. The server does not trim, so a body of only spaces would be accepted if sent directly.
- **POST-6.** After a successful post the UI clears the editor, shows "Posted", and refreshes the notebook list.
- **POST-7.** Posts cannot be edited or deleted. A different text is a different post with a different hash. *(inferred: identical text should hash to the same post, which Hatcheck decides)*
- **POST-8.** `POST /notebook/{tag}/posts` still exists and works, but no UI calls it. It uses a stricter tag check than POST-2: the tag must appear as a whole whitespace-separated word, exactly (`#cooking.` does not count), otherwise `\n\n#<tag>` is appended. Whether to keep it is an open item in the backlog.
- **POST-9.** Neither post endpoint validates the tag's characters, and tag matching is case-sensitive in Deep's own code. Any case folding is up to Hatcheck's tag index. *(inferred)*

---

## 4. Notebooks and the notebook list

- **NB-1.** A notebook has a saved document only after its first save. Until then it has no `deep/notebook/<tag>` name.
- **NB-2.** `GET /notebooks` lists tags that have a document name, plus `uncategorized`, which is always first even with no document. Other tags are sorted case-insensitively.
- **NB-3.** Documents are read from `deep/notebook/<tag>` and from the legacy `notebook/<tag>`. If a tag has both, the `deep/` one wins. The legacy namespace is never written. Saving a legacy notebook writes the new name, which migrates it on its next save.
- **NB-4.** **Open question.** Because of NB-2, a tag that has posts but no saved document is not in the sidebar list, and the UI has no tag input (removed 2026-11-06). The design summary says a new notebook "is created by posting text with a new `#tag`", but as far as the code shows, that tag only becomes openable after a document is saved for it, and saving needs the notebook open. The code comment in `loadKnownTags()` ("a new tag mentioned inline could mean a new notebook now exists") describes the same expectation. Seen in practice 2026-12-03: every imported Apple Notes post carries `#notes` and `#apple-notes`, but only `#notes` is listed, because only it has a document.
- **NB-5.** The open notebook is always shown in the sidebar list, even if it has no document yet.

---

## 5. The stream

`GET /notebook/{tag}` returns the document and one page of the stream.

**What is in the stream**

- **STR-1.** All posts in Hatcheck's tag index for the tag, newest first. "Newest" is the order Hatcheck stored them, not the `created` timestamp. *(GetNotebook)*
- **STR-2.** Every past and current version of this notebook's own document is excluded. Without this, a document that mentions its own tag would appear in its own stream. The chain is found by walking `deep:supersedes` backward from the current document. If a relation lookup fails midway, the walk stops and only what was found is excluded.
- **STR-3.** If the tag has no document yet, nothing is excluded.
- **STR-4.** *(inferred)* The exclusion covers only this notebook's chain. A document that contains another tag, for example because a multi-tag post was merged into it, would appear as an ordinary post in that other tag's stream, where it can be merged or archived like any post. Worth confirming against real data.

**Paging**

- **STR-5.** Page size defaults to 50, is capped at 200, and `limit` below 1 or not a number returns 400.
- **STR-6.** The cursor `before` is the hash of the last post on the previous page. The next page holds posts older than it. A cursor not in this tag's stream returns 400.
- **STR-7.** `has_more` is true if older visible posts remain, and `next_before` is the last returned post's hash.
- **STR-8.** Only the posts on the requested page are fetched. Pages are fetched 8 at a time and returned in a stable order.
- **STR-9.** If a post's content or metadata cannot be fetched, it is returned as `failed: true` in its place instead of failing the whole view. It still counts toward `total`. The UI shows "Failed to load" with a Retry button that reloads the notebook.

**Counts**

- **STR-10.** `total` is the number of posts in this view across all pages (not just the current page): archived posts are included only when `archived=true`. Document versions are never counted.
- **STR-11.** `archived_count` is the number of this tag's posts that are archived in this notebook (ARC-2), whether or not they are shown. It drives "Show N archived" and the header's "· N archived" (UI-8).

**Merged flag**

- **STR-12.** A post is flagged `merged` if any version in the document's chain has a `deep:merged-from` relation to it. This means a merge happened at some point, not that the text is still in the document. Later edits may have removed it.

**Legacy data**

- **STR-13.** The old unprefixed predicates `supersedes` and `merged-from` are still read. They are never written. When a version has several `supersedes` relations, the first is used.

**Performance**

- **STR-14.** Per-hash relation lookups (predecessor and merged posts) are cached in memory for the life of the Deep process. This is safe because those facts never change once written. Failed lookups are not cached.

---

## 6. Archiving

- **ARC-1.** Archiving sets a post aside. It never deletes or changes it. Posts cannot be deleted because Hatcheck is append-only.
- **ARC-2.** Scope is per notebook (since 2026-12-03, commit `a3037a7`). A post tagged `#cooking #apple-notes` and archived in `#cooking` is still shown in `#apple-notes`. Before that change scope was global; see ARC-5. Confirmed on live data on 2026-12-03.
- **ARC-3.** State is a `deep:archived-in` relation from the post's hash to `"<tag>:true"` or `"<tag>:false"`. The value is split on its last colon; malformed values are ignored. For each post and tag, the latest relation in Hatcheck's log wins. Archive, unarchive and archive again ends archived. Repeating the same action is harmless.
- **ARC-4.** A single predicate for every notebook, with tag and state in `to`, is used because relations carry no timestamp. Entries under two different predicates could not be ordered against each other.
- **ARC-5.** Global entries from before per-notebook archive are still read: legacy `archived` first, then `deep:archived` (the prefixed one wins, since every legacy entry predates it). Precedence, not time, decides between global and per-notebook state: a `deep:archived-in` entry for this tag, if any, decides; otherwise the global state does. So a post archived globally stays hidden everywhere until unarchived in a notebook, which brings it back there only. Global entries are never written now. Unarchiving an older globally archived post was confirmed on live data 2026-12-03.
- **ARC-6.** `POST /notebook/{tag}/posts/{hash}/archive` and `/unarchive` write the relation and return `{tag, hash, archived}`. They do not check that the hash is a real post or that it carries the tag. The old global `POST /posts/{hash}/archive` routes were removed.
- **ARC-7.** The stream hides archived posts by default. `?archived=true` includes them, each flagged `archived: true`.
- **ARC-8.** Archived posts are removed before the list is cut into pages, so every page is full and `total` counts what can be paged through. The `before` cursor is resolved first, so a cursor post that was archived since the previous page still works.
- **ARC-9.** Every archive entry (legacy, global, and per-notebook for all tags) is read from Hatcheck on every notebook load and filtered to this tag. If that read fails, the notebook load fails. Archived posts are never silently shown.
- **ARC-10.** Not built: bulk archive. Each post is one relation write, so archiving a whole notebook would be N writes and would need a confirm step. Also not built: "archive everywhere" for a multi-tag post.

**UI behavior**

- **ARC-11.** Each post has an Archive or Unarchive button and shows an "Archived" badge when archived in this notebook. The call uses the open notebook's tag. A failed call re-enables the button and shows a toast. If the user switches notebooks, or goes to Quick note, while the call is in flight, the stream is not updated; it is refreshed on the way back (UI-2).
- **ARC-12.** Archiving updates the page in place. It never reloads the document text, so unsaved edits and merges are safe. If archived posts are hidden, the post is removed from the list and the counts (header and footer) drop by one. If they are shown, the post is redrawn with its new state.
- **ARC-13.** If the last visible post is archived and no older page remains, the stream says "Every post in #tag is archived." With no posts and none archived it says "No posts tagged #tag yet."
- **ARC-14.** "Show N archived" / "Hide archived" reloads only the stream from its newest page. If that fails, the setting reverts. The choice is kept while the page stays open and is shared across notebooks, but not saved: a reload goes back to hidden.
- **ARC-15.** Archiving does not change a post's Merged badge, and an archived post still has a Merge button.

---

## 7. Merging

Merging is done entirely in the browser. The server has no merge call.

- **MRG-1.** Merge inserts the post's full original text into the document textarea. That includes any front matter and the post's `#tags`. Front matter is hidden only in the stream display.
- **MRG-2.** The text goes at the cursor, or replaces the current selection.
- **MRG-3.** Blank-line padding: a `\n\n` is added before the text unless the text before it is empty or already ends in `\n\n`, and after the text unless the text after it is empty or already starts with `\n\n`.
- **MRG-4.** Merging marks the document as changed but not saved: the status reads "Merged — not yet saved."
- **MRG-5.** The UI keeps a set of merged post hashes (`mergedThisSession`). It is sent in the `X-Merged-Posts` header on the next save, so each post is recorded once per save even if merged twice.
- **MRG-6.** The set is cleared after a successful save (of the hashes that save sent) and on Discard changes. Otherwise it is kept with the notebook's draft (DOC-9), so switching notebooks or reloading does not lose it.
- **MRG-7.** A merged post stays in the stream. Deleting its text from the document before saving does not remove it from the set, so it is still recorded as merged.
- **MRG-8.** The server does not check that the hashes in `X-Merged-Posts` are real or belong to the tag.

---

## 8. Saving the document

`POST /notebook/{tag}/document`. The body is the full Markdown. (The backlog calls this route `PUT`. In the code it is `POST`.)

- **DOC-1.** The server looks up the current document itself. The client does not send a "previous hash", which removes a class of client-side races.
- **DOC-2.** Steps, in order: stash the new text; point `deep/notebook/<tag>` at it (using the write capability issued for that stash, since the caller's own capability is normally read-only); if a previous version existed, record `deep:supersedes` from the new version to it; then record one `deep:merged-from` per merged hash.
- **DOC-3.** If the supersedes or a merged-from write fails, the document itself is already saved. The call returns an error (502) that says so. Consequences: a missing supersedes link may let the old version reappear in the stream, and a missing merged-from link means the post will not show as merged.
- **DOC-4.** Old versions are never changed or deleted.
- **DOC-5.** Saving an empty body is accepted. Saving requires only a non-empty tag.
- **DOC-6.** *(inferred)* Saving unchanged text, or text identical to an older version, produces the same hash as an existing version. That would record a supersedes relation from a version to itself, or form a loop in the chain. The chain walk guards against loops, so it should not hang, but the history it reports would be odd. Not covered by a test.
- **DOC-7.** Two tabs saving the same notebook do not conflict. The last save wins, because each save is based on whatever is current at that moment. *(inferred)*
- **DOC-8.** UI: after a successful save the whole notebook is reloaded, so the stream and Merged badges refresh. The status reads "Saved." and a toast appears.
- **DOC-9.** UI: unsaved text is kept, as VS Code keeps unsaved files. Each change to a notebook document or the quick note is written to the browser's `localStorage` (`deep_draft:<user>:<tag>`, empty tag for the quick note), so it survives switching notebooks, reloading, closing the tab and signing in again. There is no prompt on switching. Opening a notebook shows its draft if there is one, and a dot marks it in the list. *(ui/drafts.js)*
- **DOC-10.** A draft ends when it is saved, when the text matches the saved document again with no pending merges, or when Discard changes is confirmed. If the saved document changed after the draft began, the status says so; Save replaces it and Discard shows it.
- **DOC-11.** Drafts stay in that one browser and are not part of backup or share files. If the browser cannot store one, it lasts only while the page is open, and the page warns before closing.

---

## 9. Front matter display

- **FM-1.** A post whose text starts with a `---` line and has a closing `---` line is treated as having YAML front matter. Both fences may have trailing spaces. An empty block is allowed.
- **FM-2.** In the stream, the front matter shows as a collapsed "Front matter" arrow and the rest of the post renders normally. Display only: the stored post and Merge are unchanged.
- **FM-3.** The editor document is never split or hidden. Documents with several `---` blocks (from merged posts) show them as plain text.

---

## 10. UI state and layout

- **UI-1.** Two views, chosen from the menu bar and tracked in `currentView`: **Quick note** (the home view: the quick-compose editor) and **Notebook** (the notebook list, then the document left and the stream right). A signed-in page starts on Quick note.
- **UI-2.** The menu bar has a Quick note item and a Notebook item. Both are views and neither is ever dimmed. Below them, pinned to the bottom, are the Back up button (BAK-1), the Restore button (RES-1) and the theme toggle. Exactly one is highlighted, the one for the view on screen; the highlight never means "the list is open". Quick note shows the quick editor, with no notebook list and no open icon. Notebook shows the Notebook view with the list. If a notebook was open before, it comes back without reloading its document, so unsaved edits stay, and only the stream is refreshed, since quick notes written meanwhile may carry the tag. If none has been opened yet, the view shows the list and "Choose a notebook from the list." Clicking Notebook while already in that view does nothing. The Notebook item's tooltip is "Notebook", or "Notebook #tag" once one has been opened. *(syncLayout, showHome, showNotebook)*
- **UI-3.** Opening a notebook increments a load generation counter. A response for an older open is dropped, so a slow first page cannot render over a newer notebook. "Load older posts" and "Show archived" use the same check, and they never request a page while another request is in flight.
- **UI-4.** "Load older posts" appends the next page without touching the document text. The footer under the stream holds only the archived toggle and, when more remain, that button; it hides itself when neither is needed. The post count is in the header (UI-8).
- **UI-5.** The notebook list (sidebar) belongs to the Notebook view and is never shown in Quick note. It is open on a first visit. Its close icon closes it, and the choice is remembered in `localStorage` under `deep_sidebar_open`; a saved choice wins on later visits and is restored whenever the Notebook view is shown. While it is closed in the Notebook view, an open icon sits beside the header title; the open icon is hidden everywhere else. Exception: while no notebook is open, the list stays open and its close icon is hidden, whatever the saved choice, and the saved choice is not changed. Storage failures are ignored.
- **UI-6.** Theme: `light`, `dark` and `rpc-dark`. The first theme is the saved `deep_theme` value, else the OS setting. The toggle button flips between light and dark and saves the choice. `rpc-dark` counts as dark, so toggling from it goes to light. It can only be reached by setting `deep_theme` in `localStorage`.
- **UI-7.** Dividers are draggable. Minimum widths: sidebar 160px (leaving at least 480px), document 240px (leaving at least 244px). Below 750px the menu bar becomes a horizontal strip, the panels stack, and the dividers are hidden.
- **UI-8.** A header across the editor and stream shows "Quick note", "Notebooks" while no notebook is chosen, or the open notebook's `#tag`, with the post count beside a notebook's name: "1,240 posts", plus " · N archived" while archived posts are hidden. The count updates on archive, unarchive, the archived toggle and paging. *(updateHeaderCount)*
- **UI-9.** A heading list sits left of the document editor. It lists `#` headings (levels 1 to 6), indented by level, and follows edits, merges and loads. Headings inside fenced code or front matter blocks are left out, and underlined (`===`, `---`) headings are not listed. Clicking one scrolls the editor to it and puts the cursor at the end of that line, so a Merge then inserts under that heading. The heading in view is highlighted. The "Headings" button under the editor shows or hides the list; the choice is remembered in `localStorage` under `deep_outline_open`. The list never changes the document text. *(ui/outline.js)*

---

## 11. Known gaps and open decisions

Items found while reading, and items already in `design-backlog.md`.

**Found in this review**

1. NB-4: a tag with only posts cannot be opened from the UI (seen with `#apple-notes`).
2. STR-4: a notebook document may show up in another tag's stream.
3. DOC-6: saving unchanged or reverted text records a self-referencing or looping supersedes link.
4. ~~DOC-9: unsaved edits are lost when switching notebooks from the sidebar.~~ Drafts are kept.
5. POST-8 / POST-2: the two tag checks differ, and `POST /notebook/{tag}/posts` is unused.
6. ~~`README.md` omits the archive and unarchive endpoints.~~ Added with per-notebook archive.
7. The sign-in link in the signed-out message is hardcoded to `http://localhost:8090`.

**Already in the backlog**

- Keep or remove `POST /notebook/{tag}/posts`.
- Let the menu bar choose between sidebar menus.
- Infinite scroll for the stream.
- Automatic YAML metadata in the document on save.
- ~~Whole-Deep export including posts and older versions.~~ Built as the backup (section 12).

## 12. Backup and restore

- **OWN-1.** Your streams, notebooks and notebook list show only what was made here. Posts, names and relations that arrived through an import or share (Hatcheck's `origin`) are left out: posts from the tag query (`own=1`), names from the list, and relations when deciding what is archived, merged or superseded. Content you made yourself stays yours even if someone's import holds the same text.

A backup saves your own data as one file that Hatcheck's `/restore` reads (format in Hatcheck's `server/restore.md`).

- **BAK-1.** The menu bar has a Back up button, above the theme toggle, in every view. It saves `deep-backup-YYYY-MM-DD.jsonl` to the browser's downloads. While it runs the button is disabled and a status line shows progress with a Cancel button. Nothing is written to Hatcheck. *(ui/backup.js)*
- **BAK-2.** What is saved: your own log entries and the content they refer to. That is, entries you made, or made before owners were recorded (no owner), that did not come from an import or share (no `origin`). Older document versions and archived posts are included. Only `stash`, `collection`, `relation` and name entries are kept, so an admin's backup never holds capabilities or roles. *(BackupLog)*
- **BAK-3.** Notebook names still in the shared `deep/notebook/` or `notebook/` namespaces are written under your own (`<user ID>/deep/notebook/<tag>`), because a restore refuses other names. A tag you already have your own name for is skipped, and `deep/notebook/` wins over `notebook/`. Other names outside your own area are left out and counted on screen.
- **BAK-4.** File order: header; objects and their `stash` and `collection` entries; relations; names last, all of one name's entries together. Each object appears once, before the first entry that uses it. Entry lines are written by Deep, so the payload bytes stay as Hatcheck sent them.
- **BAK-5.** Entries whose content cannot be read are left out and counted on screen.
- **BAK-6.** If the session expires, a request fails or you cancel, nothing is downloaded. The file is built in the browser's memory first.
- **RES-1.** The Restore button asks for a backup file and previews it: how many history entries would be added, which notebooks differ, and what is refused. Nothing is written until you press Restore. *(ui/restore.js)*
- **RES-2.** You can restore only your own backup. Hatcheck refuses another account's file and nothing is written.
- **RES-3.** The file is sent in batches of at most 500 lines: posts and documents, then relations, then names. Each batch carries the header and the objects its entries use. All of one name's entries go in one batch; a history too long for that keeps only its newest entries.
- **RES-4.** A restore only adds. For a notebook that differs: if the backup's is built on yours it replaces yours; if yours is built on the backup's, yours is kept with no copy; otherwise yours is kept and the backup's is saved as `<tag>-restored-<date>`. A preview can show "kept" for one that the real run replaces.
- **RES-5.** Stopping partway (Cancel, expired session, error) is safe: choose the same file again.

---

## 13. Sharing

A share file is one notebook for someone else to read. It is in the backup file format, so Hatcheck's `/import/backup` takes it. *(internal/notebook/share.go, ui/share.js)*

- **SHA-1.** With a notebook open, Share this notebook saves `deep-share-<tag>-YYYY-MM-DD.jsonl` to the browser's downloads. A notebook with no saved document cannot be shared. Unsaved edits are not included.
- **SHA-2.** It holds the current document and the notebook's notes. Left out: archived notes, older document versions, other notebooks' documents (even ones that show in the stream) and anything imported. So it can hold fewer notes than the stream counts.
- **SHA-3.** It also holds a contents list, named `<your user ID>/deep/share/<tag>`, which alone decides what the recipient sees.
- **IMP-1.** Import is in the Shared with me dialog. It takes a share file only, asks who it is from, and previews before writing. The sender's name files their data apart under `<you>/<sender>/`; "deep" and "notebook" are not allowed. Use the same name each time for the same person.
- **IMP-2.** Importing never changes your own notebooks, posts or backup. Imported things are not part of your backup, so keep the share files.
- **IMP-3.** Importing a newer share of the same notebook from the same name replaces what you see. An older file changes nothing.
- **SHR-1.** Shared with me, in the menu bar, lists shared notebooks grouped by sender. It is read only and shows the document and notes as plain text, newest first, 50 notes at a time.
- **SHR-2.** A note its sender archives or removes stays with you until you import a newer share of that notebook, which leaves it out.

---

## Appendix: endpoints

| Method and path | Rule section |
| --- | --- |
| `GET /notebooks` | 4 |
| `GET /notebook/{tag}?limit=&before=&archived=` | 5, 6 |
| `POST /notebook/{tag}/document` (header `X-Merged-Posts`) | 7, 8 |
| `POST /posts` | 3 |
| `POST /notebook/{tag}/posts` | 3 (POST-8) |
| `POST /notebook/{tag}/posts/{hash}/archive`, `/unarchive` | 6 |
| `GET /backup/log` | 12 |
| `POST /backup/objects` | 12 |
| `POST /backup/restore` | 12 |
| `GET /share/{tag}`, `POST /import?from=&apply=` | 13 |
| `GET /shared`, `GET /shared/{from}/{tag}?offset=` | 13 |
| `/ui/` | static files |

## Appendix: relations and names Deep writes

| Name or relation | Written when | Read as |
| --- | --- | --- |
| `deep/notebook/<tag>` (name) | Each document save | Current document hash for the tag |
| `deep:supersedes` (new → previous) | Save when a previous version exists | The version chain |
| `deep:merged-from` (version → post) | Save, once per merged hash | The Merged badge |
| `deep:archived-in` (post → `"<tag>:true"`/`"<tag>:false"`) | Archive or unarchive | Latest entry per post and tag |
| `deep:archived` (post → `"true"`/`"false"`) | Never since per-notebook archive | Global fallback (ARC-5) |
| `notebook/<tag>`, `supersedes`, `merged-from`, `archived` | Never (legacy) | Still read |
