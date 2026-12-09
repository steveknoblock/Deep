# Deep: notes with more than one tag (design notes, 2026-12-03)
 
A post is one stash. Its `#tags` put it in the stream of each tag, so a post tagged `#cooking #apple-notes` appears in both notebooks as the same hash. Any state attached to a post has to be either about the post (global) or about the post in one notebook.
 
## Done (2026-12-03): archive is per notebook
 
Commit `a3037a7`, built on `feature/per-notebook-archive` and merged to `develop` on 2026-12-03. Steve confirmed on live data that a post archived in one notebook still shows in another, and that a post archived before the change can be unarchived. `deep-business-rules.md` section 6 matches.
 
- Archiving a post in one notebook hides it only in that notebook. Steve: a post disappearing from another notebook because it was archived here would surprise users.
- This also puts archive on the same footing as Merged, which is already per notebook (STR-12). Each stream works like an inbox for its notebook: a post gets merged into this document, set aside here, or left for later, without affecting other notebooks.
 
### Storage
 
- One predicate with the tag in the value: `deep:archived-in`, `from` = post hash, `to` = `<tag>:true` or `<tag>:false`.
- Latest entry per (post, tag) wins. All entries share one predicate, so they keep Hatcheck log order (the reason in ARC-4 still holds).
- `to` is split on the last colon (POST-2's tag pattern allows no colon, but the post endpoints do not validate tag characters, POST-9). Malformed values are ignored.
- Tag matching stays case-sensitive, like the rest of Deep's code.
- Set aside: one predicate per tag (`deep:archived:<tag>`). It would let each notebook read only its own entries with `?rel=`, but predicates would multiply with tags, and Hatcheck's allowed predicate characters were not checked.
 
### Existing global archives
 
Precedence, not time. A `deep:archived-in` entry for this tag decides if there is one; otherwise the existing global `deep:archived` (and legacy `archived`) state decides. Old archives keep working with no migration. Unarchiving in one notebook writes `<tag>:false`, which overrides a global true for that notebook only. A per-notebook archive also wins over a global unarchive. Global entries are no longer written. A one-off migration to per-tag entries remains possible, after which the precedence rule could be dropped.
 
### What was built
 
- Server: `archivedPosts(tag)` reads legacy, global and `deep:archived-in` entries (all with `?rel=`), filters the last to this tag, and applies precedence. `archived_count` and `total` are per notebook.
- Routes: `POST /notebook/{tag}/posts/{hash}/archive` and `/unarchive`, returning `{tag, hash, archived}`. The global `POST /posts/{hash}/archive` routes were removed.
- UI: the Archive button sends the open notebook's tag. If the user switches notebooks while the call is in flight, the stream is left alone. The Archived badge's tooltip says archive is per notebook.
- Tests: isolation between two tags, latest-wins per tag, global archive still applying until overridden (both directions), value parsing, missing tag returns 400.
- `README.md` and `docs/deep-two-panel-design-summary.md` updated.
 
### Left out for now
 
"Archive everywhere". It brings the surprise back as an opt-in and adds UI. If wanted later, it is N per-tag writes behind a confirm, like bulk archive (ARC-10).
 
## Still open
 
1. Tags travelling with merged text: Merge inserts the post's `#tags` (MRG-1), so after a save the document may appear as a post in another tag's stream (STR-4, inferred). Options: strip tags on merge, exclude every Deep document from every stream, or accept it. Overlaps with what Merge should do with front matter (YAML metadata item in `design-backlog.md`).
2. Secondary tags are hard to reach: a tag with posts but no saved document is not in the sidebar (NB-2, NB-4). Real case: every imported Apple Notes post has `#notes` and `#apple-notes` (the importer added `#apple-notes`); `#notes` has a document and is listed, `#apple-notes` has none and cannot be opened from the UI.
3. The Merged item in `design-backlog.md` lists "per notebook or global" as undecided. With archive per notebook, keeping Merged per notebook is the consistent choice.
 
