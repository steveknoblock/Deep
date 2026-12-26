# Deep

A notebook app built on top of [Hatcheck](https://github.com/steveknoblock/hatcheck), a content-addressable object store.

Write short posts tagged with `#topics`. Each topic gets a **notebook**: a Markdown document that grows over time, next to a stream of every post carrying that tag. Pick posts from the stream, merge them into the document, and keep editing the Markdown directly.

Deep is a separate service, not part of Hatcheck. It talks to Hatcheck over plain HTTP, holds no data of its own, and keeps no credentials. Hatcheck stays a generic store (stashes, tags, names, relations); everything that makes a "notebook" lives here.

## How a notebook works

Deep adds no new storage types to Hatcheck. It composes the primitives Hatcheck already has:

- **A post** is an ordinary stash. A post written in a notebook always carries its `#tag`, so Hatcheck's tag index gathers the stream.
- **The document** is also an ordinary stash. It is distinguished only by the Hatcheck name `deep/notebook/<tag>`, which points at its current version.
- **Saving the document** stashes the new text, points `deep/notebook/<tag>` at it, and records a `deep:supersedes` relation from the new version to the one before. Old versions are never changed or deleted. Documents saved before the `deep/` prefix was adopted live under `notebook/<tag>`; they are still read, and saving one writes its name under `deep/notebook/<tag>`.
- **Merging** records a `deep:merged-from` relation from the new document version to each post that was merged in.
- **The stream** is every post with the tag, newest first, except the document's own versions. Without that exclusion a document that mentions its own tag would appear in its own stream.
- **The "Merged" badge** means a merge into some version of the document happened. It does not mean the post's text is still in the document, because later edits may have removed it.

Because every fact is an immutable relation between two objects, version history and merge tracking need no flags and no changes to the store.

## Running it

You need Go 1.25 or later and a running Hatcheck server.

```sh
git clone https://github.com/steveknoblock/Deep.git
cd Deep
cp .env.example .env         # then edit if needed
set -a && source .env && set +a
go run ./server
```

`deep.sh` runs Deep in the background as a process named `deep-server`, so it is easy to find in `ps` or `top`:

```sh
./deep.sh start      # rebuilds first if the Go code changed
./deep.sh start -f   # also stops whatever is holding Deep's port
./deep.sh stop
./deep.sh restart
./deep.sh status
./deep.sh logs
```

It reads `.env` for the same settings and writes its log to `deep.log`.

`start.sh` does the same after pulling the latest code and building. It expects the project at `~/projects/Deep`, so adjust the `cd` line if yours is elsewhere.

Deep listens on port 8091 by default and serves its own UI at `http://localhost:8091/ui/notebook.html`.

### Configuration

| Variable | Default | Meaning |
| --- | --- | --- |
| `DEEP_PORT` | `8091` | Port Deep listens on. |
| `HATCHECK_URL` | `http://localhost:8090` | Base URL of the Hatcheck server Deep calls. |
| `DEEP_UI` | `./ui` | Directory of static UI files Deep serves at `/ui/`. |
| `HATCHECK_APP_KEY` | *(unset)* | Deep's key from Hatcheck's `HATCHECK_APP_KEYS` (the entry named `deep`). It tells Hatcheck which application is calling so rate limits are counted for Deep on its own. It grants no access, so users still sign in to Hatcheck. Without it Deep's calls count as `direct`. If Hatcheck rejects the key, Deep reports an error naming the setting. |

When Hatcheck answers `429 Too Many Requests`, Deep waits as long as Hatcheck's `Retry-After` header asks (at most 5 seconds) and tries again, up to 3 times, before reporting the error.

## Whose notebooks

Each user has their own notebook for every tag. A notebook's current document is the Hatcheck name `<user ID>/deep/notebook/<tag>`, and Hatcheck lets a user change only names that start with their own user ID, so nobody else can repoint it. Deep learns the user ID by asking Hatcheck (`GET /whoami`), not from anything the browser sends.

Posts are still shared: reading and tags are open in Hatcheck, so a post tagged `#ideas` appears in everyone's `#ideas` stream. What is private to each user is the notebook document, and which posts are archived, merged or superseded in it. Deep follows only the signed-in user's own relations for that (plus older relations recorded before owners were kept), so someone else cannot archive or hide your posts by recording relations about them.

**Older notebooks.** Documents saved before this change live under the shared names `deep/notebook/<tag>` (and, older still, `notebook/<tag>`). Deep still reads them, so nothing disappears. They belong to no user, and only a Hatcheck admin can change them. The first time you save a notebook, Deep writes your new version under your own name, with a supersedes relation back to the old one; from then on yours is the one you see. A name in your own namespace wins over the shared one for the same tag.

While those shared names exist, every user starts from them as the document for a tag they have not saved yet. That is fine while you are the only user. Before adding another, either move the old documents under your own user ID or ask for a setting that hides them.

## Signing in

Deep has no login of its own. Sign in to Hatcheck as usual (magic link), then click the **Notebook →** button in Hatcheck's UI. Hatcheck hands your session and capability token to Deep in the URL, and Deep keeps them in its own browser session storage. Hatcheck and Deep run on different origins, which is why the hand-off is needed.

Deep never validates a session itself. It forwards the browser's token to Hatcheck on every call, so Hatcheck decides what you may read and write. An expired or invalid session shows up as a 401 from Hatcheck.

## HTTP API

Every call needs `Authorization: Bearer <session JWT>`, and may carry `X-Capability-Token` with the caller's Hatcheck capability token. Request bodies are plain text (except `POST /backup/objects`, which takes JSON, and `POST /backup/restore` and `POST /import`, which take NDJSON), and responses are JSON.

| Method and path | Purpose |
| --- | --- |
| `GET /notebooks` | List the tags that have a notebook document. `uncategorized` is always listed first. |
| `GET /notebook/{tag}` | The notebook: current document (if any) and the post stream. |
| `POST /notebook/{tag}/document` | Save a new version of the document. The body is the Markdown. An optional `X-Merged-Posts` header lists, comma separated, the post hashes merged in. |
| `POST /notebook/{tag}/posts` | Create a post in the notebook. The `#tag` is added if the text lacks it. |
| `POST /posts` | Create a quick note. Text that mentions a `#tag` is stored as written; text with no tag gets `#uncategorized` appended. |
| `POST /notebook/{tag}/posts/{hash}/archive` | Archive a post in this notebook only. It stays visible in other notebooks it is tagged for. Recorded as a `deep:archived-in` relation (`to` = `<tag>:true`); the post itself never changes. |
| `POST /notebook/{tag}/posts/{hash}/unarchive` | Unarchive a post in this notebook (`<tag>:false`). |
| `GET /backup/log?after=N` | For a backup: one page of your own log entries, from position `after`. |
| `POST /backup/objects` | For a backup: the content of a batch of hashes (JSON body `{"hashes":[...]}`, at most 100). |
| `POST /backup/restore` | One batch of a backup file (NDJSON, header first). Previews only, unless `?apply=1`. |
| `GET /share/{tag}` | The share file for one notebook: its document and notes. |
| `POST /import?from=<sender>` | One batch of someone else's share file. Previews only, unless `?apply=1`. |
| `GET /shared` | Notebooks shared with you. |
| `GET /shared/{from}/{tag}?offset=` | A shared notebook's document and one page of notes. |
| `/ui/` | The web UI. |

## Layout

```
server/                  HTTP server, routes and handlers
internal/hatcheckclient/ Thin client for Hatcheck's HTTP API
internal/notebook/       The notebook logic: documents, versions, streams
ui/                      The browser UI
```

## Status

Experimental. Deep exists to try ideas for an application on top of Hatcheck, and the merge model is still being explored. The document is edited as Markdown source on purpose, rather than in a rich text editor.