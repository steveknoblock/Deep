// Restore: puts a backup file back. The browser reads the file and sends it to
// Hatcheck (through Deep) in batches: first as a preview, which writes nothing,
// then for real if the user says so. Each batch starts with the header and
// carries the objects its entries use, because a preview stores nothing for a
// later batch to find. Running the same restore again is safe.
// Uses apiFetch, showToast and API from notebook.html.

const RESTORE_MAX_LINES = 500;               // Hatcheck's limit, header included
const RESTORE_MAX_BYTES = 20 * 1024 * 1024;  // under its 24 MiB
const RESTORE_LISTED = 50;

let restoreCancelled = false;
let restoreBusy = false;

const isNameEntry = e => e.op === 'name-create' || e.op === 'name-update';

// parseBackup reads the file's text. Lines are kept as they are, so what is
// sent is exactly what was saved.
function parseBackup(text) {
    const objects = new Map(), entries = [];
    let header = null;
    text.split('\n').forEach((line, i) => {
        if (!line.trim()) return;
        let v;
        try { v = JSON.parse(line); } catch { throw new Error(`Line ${i + 1} of the file is damaged.`); }
        if (!header) {
            if (v.kind !== 'header' || v.format !== 'hatcheck-backup' || v.version !== 1) {
                throw new Error('This is not a Deep backup file.');
            }
            header = line;
        } else if (v.kind === 'object') {
            objects.set(v.hash, line);
        } else if (v.kind === 'entry' && v.entry && v.entry.payload) {
            entries.push({ op: v.entry.op, hash: v.entry.payload.hash, label: v.entry.payload.label, line: line, lineNo: i + 1 });
        } else {
            throw new Error(`Line ${i + 1} of the file is not something a backup holds.`);
        }
    });
    if (!header) throw new Error('The file is empty.');
    return { header: header, objects: objects, entries: entries };
}

// restoreBatches splits a backup into requests: posts and documents, then
// relations, then names, all of one name's entries in one request. A name
// with too long a history to fit keeps its newest entries: where the name
// ends up is the same, and Deep reads older versions from the relations.
function restoreBatches(backup) {
    const size = s => new TextEncoder().encode(s).length + 1;
    const batches = [];
    let batch, have, bytes;
    const start = () => { batch = { lines: [backup.header], lineNos: [1] }; have = new Set(); bytes = size(backup.header); };
    const flush = () => { if (batch.lines.length > 1) batches.push(batch); start(); };

    // What a group of entries would add to a batch already holding "held".
    const cost = (group, held) => {
        const hashes = [...new Set(group.map(e => e.hash))].filter(h => backup.objects.has(h) && !held.has(h));
        const added = hashes.map(h => backup.objects.get(h)).concat(group.map(e => e.line));
        return { hashes: hashes, lines: added.length, bytes: added.reduce((n, l) => n + size(l), 0) };
    };
    const fits = (c, lines, used) => lines + c.lines <= RESTORE_MAX_LINES && used + c.bytes <= RESTORE_MAX_BYTES;

    const add = group => {
        let c = cost(group, have);
        if (!fits(c, batch.lines.length, bytes)) { flush(); c = cost(group, have); }
        c.hashes.forEach(h => { have.add(h); batch.lines.push(backup.objects.get(h)); batch.lineNos.push(0); });
        group.forEach(e => { batch.lines.push(e.line); batch.lineNos.push(e.lineNo); });
        bytes += c.bytes;
    };

    start();
    backup.entries.filter(e => !isNameEntry(e) && e.op !== 'relation').forEach(e => add([e]));
    backup.entries.filter(e => e.op === 'relation').forEach(e => add([e]));
    const names = new Map();
    backup.entries.filter(isNameEntry).forEach(e => {
        if (!names.has(e.label)) names.set(e.label, []);
        names.get(e.label).push(e);
    });
    let trimmed = 0;
    names.forEach(group => {
        // An empty batch holds the header and then the group.
        let from = Math.max(0, group.length - (RESTORE_MAX_LINES - 1));
        while (from < group.length - 1 && !fits(cost(group.slice(from), new Set()), 1, size(backup.header))) from++;
        trimmed += from;
        add(group.slice(from));
    });
    flush();
    return { batches: batches, trimmed: trimmed };
}

const restoreURL = apply => `${API}/backup/restore${apply ? '?apply=1' : ''}`;

// sendRestore sends every batch to url and adds up the reports. Import uses it too.
async function sendRestore(batches, url, progress) {
    const total = { added: 0, skipped: 0, rejected: 0, clashes: [], reasons: [] };
    for (let i = 0; i < batches.length; i++) {
        if (restoreCancelled) throw new Error('cancelled');
        progress(i + 1, batches.length);
        const res = await apiFetch(url, {
            method: 'POST',
            headers: { 'Content-Type': 'application/x-ndjson' },
            body: batches[i].lines.join('\n') + '\n',
        });
        if (!res.ok) {
            const err = new Error((await res.text()).trim() || `request failed (${res.status})`);
            err.status = res.status;
            throw err;
        }
        const report = await res.json();
        // Entries and names are history; an object may be in several batches,
        // so only refused ones are counted.
        total.added += report.entries.added + report.names.added;
        total.skipped += report.entries.skipped + report.names.skipped;
        total.rejected += report.objects.rejected + report.entries.rejected + report.names.rejected;
        total.clashes.push(...(report.clashes || []));
        (report.rejected || []).forEach(r => {
            if (total.reasons.length >= RESTORE_LISTED) return;
            const line = batches[i].lineNos[r.line - 1];
            total.reasons.push(line ? `Line ${line}: ${r.reason}` : `A stored item: ${r.reason}`);
        });
    }
    return total;
}

// "<user ID>/deep/notebook/ideas-restored-…" is shown as "ideas-restored-…".
const notebookLabel = label => label.replace(/^[^/]+\/deep\/notebook\//, '');

const entryCount = n => `${n.toLocaleString()} history ${n === 1 ? 'entry' : 'entries'}`;

// showRestore fills the dialog. Text from the file is only ever set as text.
function showRestore(title, paragraphs, lists, actions, extra) {
    const dialog = document.getElementById('restore-dialog');
    const body = document.getElementById('restore-body');
    const make = (tag, text) => { const el = document.createElement(tag); el.textContent = text; return el; };
    document.getElementById('restore-title').textContent = title;
    body.replaceChildren(...paragraphs.filter(Boolean).map(p => make('p', p)));
    if (extra) body.append(extra);
    lists.filter(l => l.items.length).forEach(l => {
        const ul = document.createElement('ul');
        ul.append(...l.items.map(item => make('li', item)));
        body.append(make('h3', l.heading), ul);
    });
    document.getElementById('restore-actions').replaceChildren(...actions.map(a => {
        const button = make('button', a.text);
        button.type = 'button';
        button.onclick = a.run;
        return button;
    }));
    if (!dialog.open) dialog.showModal();
}

const closeRestore = () => document.getElementById('restore-dialog').close();
const closeAction = { text: 'Close', run: closeRestore };

function cancelRestore() { restoreCancelled = true; }

function restoreProgress(word) {
    return (i, n) => showRestore(word, [`Batch ${i} of ${n}…`], [], [{ text: 'Cancel', run: cancelRestore }]);
}

function restoreLists(r, done) {
    return [
        {
            heading: 'Notebooks that differ',
            items: r.clashes.map(c => c.outcome === 'backup-replaces'
                ? `${notebookLabel(c.label)}: the backup is newer, so it ${done ? 'replaced' : 'would replace'} yours.`
                : `${notebookLabel(c.label)}: yours ${done ? 'was kept' : 'would be kept'}. The backup's ${done ? 'was' : 'would be'} saved as ${notebookLabel(c.copy)}.`),
        },
        { heading: `Refused (${r.rejected.toLocaleString()})`, items: r.reasons },
    ];
}

function restoreFailed(err, apply) {
    if (err.message === 'Session expired') { closeRestore(); return; }
    const partly = apply ? 'Some of it may have been restored. Choosing the same file again is safe and finishes the job.' : 'Nothing was changed.';
    if (err.message === 'cancelled') showRestore('Restore cancelled', [partly], [], [closeAction]);
    else if (err.status === 403) showRestore('This backup cannot be restored here', [err.message, partly], [], [closeAction]);
    else showRestore('Restore failed', [err.message, partly], [], [closeAction]);
}

async function applyRestore(plan) {
    if (restoreBusy) return;
    restoreBusy = true;
    restoreCancelled = false;
    try {
        const r = await sendRestore(plan.batches, restoreURL(true), restoreProgress('Restoring…'));
        showRestore('Restore finished', [
            `${entryCount(r.added)} added. ${r.skipped.toLocaleString()} already there or out of date.`,
            'Reload the page to see what was restored. Copy any unsaved edits first.',
        ], restoreLists(r, true), [{ text: 'Reload', run: () => location.reload() }, closeAction]);
    } catch (err) {
        restoreFailed(err, true);
    } finally {
        restoreBusy = false;
    }
}

// previewRestore runs when a file is chosen.
async function previewRestore(input) {
    const file = input.files[0];
    input.value = ''; // so choosing the same file again works
    if (!file || restoreBusy) return;
    restoreBusy = true;
    restoreCancelled = false;
    try {
        showRestore('Reading the file…', [], [], []);
        const plan = restoreBatches(parseBackup(await file.text()));
        const r = await sendRestore(plan.batches, restoreURL(false), restoreProgress('Checking the backup…'));
        const actions = r.added ? [{ text: 'Restore', run: () => applyRestore(plan) }, closeAction] : [closeAction];
        showRestore('Preview: nothing has changed yet', [
            file.name,
            `${entryCount(r.added)} would be added. ${r.skipped.toLocaleString()} already there or out of date.`,
            !r.added && 'There is nothing to restore.',
            plan.trimmed && `${plan.trimmed.toLocaleString()} of the oldest notebook name entries will not be sent. Your notebooks and their versions are not affected.`,
            r.clashes.some(c => c.outcome === 'kept-yours') && 'If you lost recent changes, a notebook listed as kept may be brought up to date instead.',
        ], restoreLists(r, false), actions);
    } catch (err) {
        restoreFailed(err, false);
    } finally {
        restoreBusy = false;
    }
}
