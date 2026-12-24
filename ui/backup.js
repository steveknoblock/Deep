// Backup: saves the signed-in user's own data as one JSON Lines file
// (deep-backup-YYYY-MM-DD.jsonl), in the format Hatcheck's /restore reads:
//   header   the account the backup was made under
//   object   one stored object (hash, content), before the entry that uses it
//   entry    one log entry, written by Deep and copied here unchanged
// Posts and documents come first, then relations, then names, with all of one
// name's entries together. The browser drives it in small requests. Nothing is
// written to Hatcheck, and nothing is downloaded unless the whole file is built.
// Uses apiFetch, showToast and API from notebook.html.

const BACKUP_BATCH = 100;
let backupRunning = false;
let backupCancelled = false;

function setBackupStatus(text) {
    document.getElementById('backup-status-text').textContent = text;
    document.getElementById('backup-status').classList.toggle('show', !!text);
}

function cancelBackup() { backupCancelled = true; }

async function backupJSON(url, options) {
    if (backupCancelled) throw new Error('cancelled');
    const res = await apiFetch(url, options);
    if (!res.ok) throw new Error((await res.text()).trim() || ('request failed (' + res.status + ')'));
    return res.json();
}

// backupEntries reads the whole log, a page at a time.
async function backupEntries() {
    const all = { user: '', entries: [], leftOut: 0 };
    let after = 0, total = 0;
    do {
        const page = await backupJSON(`${API}/backup/log?after=${after}`);
        if (all.user && page.user !== all.user) throw new Error('The signed-in account changed during the backup.');
        if (page.next < page.total && page.next <= after) throw new Error('The log could not be read to the end.');
        all.user = page.user;
        all.leftOut += page.left_out;
        all.entries.push(...page.entries);
        after = page.next;
        total = page.total;
        setBackupStatus(`Backup: reading history (${after.toLocaleString()} of ${total.toLocaleString()})…`);
    } while (after < total);
    return all;
}

// backupObjects fetches the content of every hash, asking again for those
// Hatcheck put off. A hash that cannot be read is left out of the result.
async function backupObjects(hashes) {
    const found = new Map();
    let waiting = hashes.slice(), done = 0;
    while (waiting.length) {
        const batch = waiting.splice(0, BACKUP_BATCH);
        const res = await backupJSON(`${API}/backup/objects`, {
            method: 'POST',
            headers: { 'Content-Type': 'application/json' },
            body: JSON.stringify({ hashes: batch }),
        });
        const deferred = res.objects.filter(o => o.deferred).map(o => o.hash);
        if (deferred.length === batch.length) throw new Error('Hatcheck returned no content.');
        res.objects.forEach(o => { if (o.found) found.set(o.hash, o.content); });
        waiting = deferred.concat(waiting);
        done += batch.length - deferred.length;
        setBackupStatus(`Backup: saving ${done.toLocaleString()} of ${hashes.length.toLocaleString()} items…`);
    }
    return found;
}

// backupLines puts the file in order. An entry whose object is missing is left
// out, since a restore would refuse it.
function backupLines(user, entries, objects) {
    const lines = [JSON.stringify({ kind: 'header', format: 'hatcheck-backup', version: 1, user: user })];
    const written = new Set();
    let missing = 0;
    const add = e => {
        if (!objects.has(e.hash)) { missing++; return; }
        if (!written.has(e.hash)) {
            written.add(e.hash);
            lines.push(JSON.stringify({ kind: 'object', hash: e.hash, content: objects.get(e.hash) }));
        }
        lines.push(e.line);
    };

    const isName = e => e.op === 'name-create' || e.op === 'name-update';
    entries.filter(e => e.op === 'stash' || e.op === 'collection').forEach(add);
    entries.filter(e => e.op === 'relation').forEach(add);
    const names = new Map();
    entries.filter(isName).forEach(e => {
        if (!names.has(e.label)) names.set(e.label, []);
        names.get(e.label).push(e);
    });
    names.forEach(group => group.forEach(add));
    return { lines: lines, items: written.size, missing: missing };
}

async function exportBackup() {
    if (backupRunning) return;
    backupRunning = true;
    backupCancelled = false;
    document.getElementById('backup-btn').disabled = true;
    try {
        setBackupStatus('Backup: reading history…');
        const log = await backupEntries();
        const objects = await backupObjects([...new Set(log.entries.map(e => e.hash))]);
        const file = backupLines(log.user, log.entries, objects);
        if (backupCancelled) throw new Error('cancelled');

        const d = new Date();
        const stamp = d.getFullYear() + '-' + String(d.getMonth() + 1).padStart(2, '0') + '-' + String(d.getDate()).padStart(2, '0');
        const name = `deep-backup-${stamp}.jsonl`;
        const url = URL.createObjectURL(new Blob(file.lines.map(l => l + '\n'), { type: 'application/x-ndjson' }));
        const a = document.createElement('a');
        a.href = url;
        a.download = name;
        document.body.appendChild(a);
        a.click();
        a.remove();
        setTimeout(() => URL.revokeObjectURL(url), 60000);

        const problems = [];
        if (file.missing) problems.push(`${file.missing} history entries were left out because their content could not be read.`);
        if (log.leftOut) problems.push(`${log.leftOut} entries for names outside your own area were left out.`);
        showToast('Backup saved', `${file.items.toLocaleString()} items in ${name}. ${problems.join(' ')}`, problems.length > 0);
    } catch (err) {
        if (err.message === 'cancelled') showToast('Backup cancelled', 'Nothing was downloaded.');
        // An expired session has already told the user and signed out.
        else if (err.message !== 'Session expired') showToast('Backup failed', err.message + ' Nothing was downloaded.', true);
    } finally {
        backupRunning = false;
        document.getElementById('backup-btn').disabled = false;
        setBackupStatus('');
    }
}
