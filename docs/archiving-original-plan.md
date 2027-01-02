# Plans for Offering Deletion or Archiving of Deep Posts

> Historical record, not the current design. These are planning notes, added to the Deep project on 2026-11-19, from before archiving was built. Archiving was first built with global scope. It became per notebook on 2026-12-03 (commit `a3037a7`). For current behavior, see section 6 of [deep-business-rules.md](deep-business-rules.md).

## Tagging #archived:

Hatcheck stores tags in an append-only log, so you can’t remove or replace a tag.

Adding one means re-stashing the post’s content with the extra tag.

That works for archiving, but you could never un-archive. An “unarchive” would need a second tag like #unarchived, which gets awkward fast.

It also puts a state flag inside the content, which fights the content-addressable model.

## Reusing merge:

Merge already means “this post has been folded into the notebook document”, and Deep tracks it with a merged-from relation.

Archive means “set this aside”. Those are different intents, and overloading merge would hide posts you haven’t actually used.

Merge is also tied to one notebook’s document version. A post tagged #cooking #apple-notes would stay visible in its other notebooks, which may or may not be what you want.

## A separate relation (my pick):

Store “archived” as a relation on the post, the same way merges are stored. Relations are separate from the content, so the post’s hash and text never change.

Archive and unarchive would both be a relation write, so they’d be reversible.

The stream would hide archived posts by default, with a “Show archived” toggle.

I’d decide archive scope next: global, or per notebook like merge. Global is simpler and matches what “archive” means to most people. Per-notebook is more flexible but adds a lot of UI.
