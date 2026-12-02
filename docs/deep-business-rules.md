# Deep: business rules and logic

Written 2026-12-01 from the code on `develop` (commit `3116286`), the tests in `server/`, and the design notes in the project. Rules are numbered so they can be referenced (for example "NB-4"). Each section names where the rule is enforced.

Two conventions:

- **Server** means Go code in `internal/notebook` and `server/`. **UI** means `ui/notebook.html`.
- A rule marked *(inferred)* depends on Hatcheck behavior that is not in this repo, or on a code path the tests do not cover. Treat it as a question to confirm, not a fact.

Rules that exist only on the unmerged `feature/notebook-header` branch are collected in section 11, not mixed into the rest.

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
| Archived flag | A `deep:archived` relation from a post to `"true"` or `"false"`. |
| Stream | Every post carrying the tag, newest first, minus the notebook's own document versions. |

---

## 2. Access and errors

- **AUTH-1.** Every Deep endpoint except `/ui/` requires an `Authorization: Bearer <jwt>` header. A missing or empty header returns 401 from Deep itself.
- **AUTH-2.** If Hatcheck answers 401 or 403, Deep passes that status through. Any other Hatcheck failure (unreachable, 5xx, malformed response) becomes 502. *(writeUpstreamError)*
- **AUTH-3.** UI: any 401 signs the user out, clears the stored tokens, and shows "Session expired". This is safe because Deep returns 401 only for a bad session; missing capabilities come back as 403. *(commit `885f55a`)*
- **AUTH-4.** Sign-in happens in Hatcheck. Hatcheck opens Deep with `session_jwt` and `capability_token` in the URL. Deep copies them into `sessionStorage` and immediately removes them from the address bar. With no session, the UI shows "Not signed in" with a link back to Hatcheck.
- **AUTH-5.** Per your handoff notes, session JWTs last 5 minutes (Stytch). A page left open longer will hit AUTH-3 on its next call.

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
- **NB-4.** **Open question.** Because of NB-2, a tag that has posts but no saved document is not in the sidebar list, and the UI has no tag input (removed 2026-11-06). Your design summary says a new notebook "is created by posting text with a new `#tag`", but as far as the code shows, that tag only becomes openable after a document is saved for it, and saving needs the notebook open. The code comment in `loadKnownTags()` ("a new tag mentioned inline could mean a new notebook now exists") describes the same expectation. Please check whether a brand-new tag is reachable in practice.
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
- **STR-11.** `archived_count` is the number of this tag's posts that are archived, whether or not they are shown. It drives "Show N archived".

**Merged flag**

- **STR-12.** A post is flagged `merged` if any version in the document's chain has a `deep:merged-from` relation to it. This means a merge happened at some point, not that the text is still in the document. Later edits may have removed it.

**Legacy data**

- **STR-13.** The old unprefixed predicates `supersedes` and `merged-from` are still read. They are never written. When a version has several `supersedes` relations, the first is used.

**Performance**

- **STR-14.** Per-hash relation lookups (predecessor and merged posts) are cached in memory for the life of the Deep process. This is safe because those facts never change once written. Failed lookups are not cached.

---

## 6. Archiving

- **ARC-1.** Archiving sets a post aside. It never deletes or changes it. Posts cannot be deleted because Hatcheck is append-only.
- **ARC-2.** Scope is global. An archived post is hidden in every notebook it appears in.
- **ARC-3.** State is a `deep:archived` relation from the post's hash to `"true"` or `"false"`. For each post, the latest relation in Hatcheck's log wins. Archive, unarchive and archive again ends archived. Repeating the same action is harmless.
- **ARC-4.** A single predicate with the state in `to` is used because relations carry no timestamp. Entries under two different predicates could not be ordered against each other.
- **ARC-5.** Legacy `archived` relations are replayed first and the prefixed ones after them. The prefixed entry wins, because every legacy entry predates every prefixed one.
- **ARC-6.** `POST /posts/{hash}/archive` and `/unarchive` write the relation and return `{hash, archived}`. They do not check that the hash is a real post. They do not need the post to be in any particular notebook.
- **ARC-7.** The stream hides archived posts by default. `?archived=true` includes them, each flagged `archived: true`.
- **ARC-8.** Archived posts are removed before the list is cut into pages, so every page is full and `total` counts what can be paged through. The `before` cursor is resolved first, so a cursor post that was archived since the previous page still works.
- **ARC-9.** The archived set is read from Hatcheck in full on every notebook load. If that read fails, the notebook load fails. Archived posts are never silently shown.
- **ARC-10.** Not built: bulk archive. Each post is one relation write, so archiving a whole notebook would be N writes and would need a confirm step.

**UI behavior**

- **ARC-11.** Each post has an Archive or Unarchive button and shows an "Archived" badge when archived. A failed call re-enables the button and shows a toast.
- **ARC-12.** Archiving updates the page in place. It never reloads the document text, so unsaved edits and merges are safe. If archived posts are hidden, the post is removed from the list and the counts drop by one. If they are shown, the post is redrawn with its new state.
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
- **MRG-6.** The set is cleared after a successful save and whenever a notebook is opened. A merge that is never saved leaves no record.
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
- **DOC-9.** UI: there is no dirty check and no save-before-switch. Opening another notebook from the sidebar replaces the textarea with that notebook's saved document, so unsaved edits are lost. Switching between Quick note and a notebook does not have this problem on `develop` because the notebook view is simply hidden. Save-before-switch is an open design question.

---

## 9. Front matter display

- **FM-1.** A post whose text starts with a `---` line and has a closing `---` line is treated as having YAML front matter. Both fences may have trailing spaces. An empty block is allowed.
- **FM-2.** In the stream, the front matter shows as a collapsed "Front matter" arrow and the rest of the post renders normally. Display only: the stored post and Merge are unchanged.
- **FM-3.** The editor document is never split or hidden. Documents with several `---` blocks (from merged posts) show them as plain text.

---

## 10. UI state and layout

- **UI-1.** Views: the **home view** (quick-compose editor) and the **notebook view** (document left, stream right). A signed-in page starts on home.
- **UI-2.** The menu bar's Quick note button returns to home and shows as pressed while home is showing. Opening a notebook clears it.
- **UI-3.** Opening a notebook increments a load generation counter. A response for an older open is dropped, so a slow first page cannot render over a newer notebook. "Load older posts" and "Show archived" use the same check, and they never request a page while another request is in flight.
- **UI-4.** "Load older posts" appends the next page without touching the document text. The footer shows "Showing X of Y posts", the archived toggle, and the button when more remain.
- **UI-5.** The sidebar (notebook list) starts closed. Its open or closed state is saved in `localStorage` under `deep_sidebar_open`. Storage failures are ignored.
- **UI-6.** Theme: `light`, `dark` and `rpc-dark`. The first theme is the saved `deep_theme` value, else the OS setting. The toggle button flips between light and dark and saves the choice. `rpc-dark` counts as dark, so toggling from it goes to light. It can only be reached by setting `deep_theme` in `localStorage`.
- **UI-7.** Dividers are draggable. Minimum widths: sidebar 160px (leaving at least 480px), document 240px (leaving at least 244px). Below 750px the menu bar becomes a horizontal strip, the panels stack, and the dividers are hidden.

---

## 11. On `feature/notebook-header` (not merged)

From the design notes dated 2026-11-29 and a diff of the branch. These replace parts of sections 10 and 6 if merged.

- A header over the editor and stream shows "Quick note" or the notebook's `#tag`.
- The post count moves into that header: "1,240 posts", plus " · N archived" while archived posts are hidden. The footer count ("Showing X of Y") is dropped. The footer keeps the archived toggle and the Load older posts button, and hides itself when neither is needed.
- The menu bar's sidebar icon is replaced by a Notebook icon that is dimmed until a notebook has been opened. After that it returns to the last notebook without reloading its document, so unsaved edits stay. Only the stream is refreshed. Exactly one of Quick note and Notebook is highlighted.
- The sidebar is open on a first visit, with a saved choice winning afterward. The open icon sits beside the header title and shows only while the sidebar is closed.

---

## 12. Known gaps and open decisions

Items I found while reading, and items already in `design-backlog.md`.

**Found in this review**

1. NB-4: whether a tag with only posts can ever be opened.
2. STR-4: a notebook document may show up in another tag's stream.
3. DOC-6: saving unchanged or reverted text records a self-referencing or looping supersedes link.
4. DOC-9: unsaved edits are lost when switching notebooks from the sidebar.
5. POST-8 / POST-2: the two tag checks differ, and `POST /notebook/{tag}/posts` is unused.
6. `README.md` is out of date: it omits the archive and unarchive endpoints.
7. The sign-in link in the signed-out message is hardcoded to `http://localhost:8090`.

**Already in the backlog**

- Keep or remove `POST /notebook/{tag}/posts`.
- Let the menu bar choose between sidebar menus.
- Infinite scroll for the stream.
- Automatic YAML metadata in the document on save.
- Whole-Deep export including posts and older versions.

---

## Appendix: endpoints

| Method and path | Rule section |
| --- | --- |
| `GET /notebooks` | 4 |
| `GET /notebook/{tag}?limit=&before=&archived=` | 5, 6 |
| `POST /notebook/{tag}/document` (header `X-Merged-Posts`) | 7, 8 |
| `POST /posts` | 3 |
| `POST /notebook/{tag}/posts` | 3 (POST-8) |
| `POST /posts/{hash}/archive`, `/unarchive` | 6 |
| `/ui/` | static files |

## Appendix: relations and names Deep writes

| Name or relation | Written when | Read as |
| --- | --- | --- |
| `deep/notebook/<tag>` (name) | Each document save | Current document hash for the tag |
| `deep:supersedes` (new → previous) | Save when a previous version exists | The version chain |
| `deep:merged-from` (version → post) | Save, once per merged hash | The Merged badge |
| `deep:archived` (post → `"true"`/`"false"`) | Archive or unarchive | Latest entry per post |
| `notebook/<tag>`, `supersedes`, `merged-from`, `archived` | Never (legacy) | Still read |
