// Sharing: saves one notebook as a file for someone else, imports such a file,
// and shows what has been shared with you, read only. Imported things are kept
// apart from your own notebooks.
// Uses apiFetch, showToast, API and currentTag from notebook.html, and the
// file reading, batching and dialog from restore.js.

let sharing = false;

async function shareNotebook() {
    const tag = currentTag;
    if (!tag || sharing) return;
    sharing = true;
    const button = document.getElementById('share-btn');
    button.disabled = true;
    try {
        const res = await apiFetch(`${API}/share/${encodeURIComponent(tag)}`);
        if (!res.ok) throw new Error((await res.text()).trim() || `request failed (${res.status})`);
        const d = new Date();
        const stamp = d.getFullYear() + '-' + String(d.getMonth() + 1).padStart(2, '0') + '-' + String(d.getDate()).padStart(2, '0');
        const name = `deep-share-${tag}-${stamp}.jsonl`;
        const url = URL.createObjectURL(await res.blob());
        const a = document.createElement('a');
        a.href = url;
        a.download = name;
        document.body.appendChild(a);
        a.click();
        a.remove();
        setTimeout(() => URL.revokeObjectURL(url), 60000);
        showToast('Share file saved', `${name} holds the saved document and its notes. Send it to whoever should read it.`);
    } catch (err) {
        if (err.message !== 'Session expired') showToast('Could not share', err.message, true);
    } finally {
        sharing = false;
        button.disabled = false;
    }
}

const make = (tag, text, className) => {
    const el = document.createElement(tag);
    if (text !== undefined) el.textContent = text;
    if (className) el.className = className;
    return el;
};
const button = (text, run) => {
    const el = make('button', text);
    el.type = 'button';
    el.onclick = run;
    return el;
};

// showShared fills the Shared with me dialog. Everything from another person
// is only ever set as text.
function showShared(title, content, actions) {
    const dialog = document.getElementById('shared-dialog');
    document.getElementById('shared-title').textContent = title;
    document.getElementById('shared-body').replaceChildren(...content);
    document.getElementById('shared-actions').replaceChildren(...actions.map(a => button(a.text, a.run)));
    if (!dialog.open) dialog.showModal();
}

const closeShared = () => document.getElementById('shared-dialog').close();
const importAction = { text: 'Import a file…', run: () => document.getElementById('import-file').click() };
let sharedSenders = [];

async function sharedJSON(url) {
    const res = await apiFetch(url);
    if (!res.ok) throw new Error((await res.text()).trim() || `request failed (${res.status})`);
    return res.json();
}

async function openShared() {
    const actions = [importAction, { text: 'Close', run: closeShared }];
    showShared('Shared with me', [make('p', 'Loading…')], actions);
    try {
        const refs = await sharedJSON(`${API}/shared`);
        sharedSenders = [...new Set(refs.map(r => r.from))];
        const content = [];
        sharedSenders.forEach(from => {
            const ul = make('ul', undefined, 'shared-list');
            refs.filter(r => r.from === from).forEach(r => {
                const li = make('li');
                li.append(button('#' + r.tag, () => openSharedNotebook(r.from, r.tag)));
                ul.append(li);
            });
            content.push(make('h3', from), ul);
        });
        if (!content.length) content.push(make('p', 'Nothing yet. Import a share file someone has sent you.'));
        showShared('Shared with me', content, actions);
    } catch (err) {
        if (err.message === 'Session expired') closeShared();
        else showShared('Shared with me', [make('p', err.message)], actions);
    }
}

async function openSharedNotebook(from, tag) {
    const title = `#${tag} from ${from}`;
    const actions = [{ text: 'Back', run: openShared }, { text: 'Close', run: closeShared }];
    const url = offset => `${API}/shared/${encodeURIComponent(from)}/${encodeURIComponent(tag)}?offset=${offset}`;
    showShared(title, [make('p', 'Loading…')], actions);
    try {
        const first = await sharedJSON(url(0));
        const notes = make('div');
        const more = button('Show more notes', null);
        more.className = 'shared-more';
        const add = page => {
            page.notes.forEach(n => {
                const card = make('div', undefined, 'shared-note');
                if (n.created) card.append(make('div', new Date(n.created).toLocaleString(), 'post-date'));
                card.append(make('div', n.failed ? 'This note could not be loaded.' : n.content, 'shared-text'));
                notes.append(card);
            });
            more.hidden = !page.next;
            more.onclick = async () => {
                more.disabled = true;
                try { add(await sharedJSON(url(page.next))); }
                catch (err) { if (err.message !== 'Session expired') showToast('Could not load', err.message, true); }
                more.disabled = false;
            };
        };
        add(first);
        showShared(title, [
            make('h3', 'Document'), make('div', first.document, 'shared-text shared-document'),
            make('h3', `Notes (${first.total.toLocaleString()})`), notes, more,
        ], actions);
    } catch (err) {
        if (err.message === 'Session expired') closeShared();
        else showShared(title, [make('p', err.message)], actions);
    }
}

// ── Import ──
const importURL = (from, apply) => `${API}/import?from=${encodeURIComponent(from)}${apply ? '&apply=1' : ''}`;
const isShareFile = backup => backup.entries.some(e => isNameEntry(e) && /^[^/]+\/deep\/share\/./.test(e.label || ''));

function importFailed(err, apply) {
    if (err.message === 'Session expired') { closeRestore(); return; }
    const partly = apply ? 'Some of it may have been imported. Importing the same file again is safe and finishes the job.' : 'Nothing was changed.';
    showRestore(err.message === 'cancelled' ? 'Import cancelled' : 'Import failed',
        [err.message === 'cancelled' ? '' : err.message, partly], [], [closeAction]);
}

// chooseImport runs when a file is chosen: it asks who the file is from.
async function chooseImport(input) {
    const file = input.files[0];
    input.value = ''; // so choosing the same file again works
    if (!file || restoreBusy) return;
    try {
        const backup = parseBackup(await file.text());
        if (!isShareFile(backup)) throw new Error('This is not a share file. To bring back your own backup, use Restore.');
        const plan = restoreBatches(backup);

        const label = make('label', 'Who is it from?');
        const name = make('input');
        name.type = 'text';
        name.maxLength = 64;
        name.setAttribute('list', 'sender-names');
        const known = make('datalist');
        known.id = 'sender-names';
        known.append(...sharedSenders.map(s => { const o = make('option'); o.value = s; return o; }));
        label.append(name, known);
        const next = () => previewImport(file.name, plan, name.value.trim());
        name.onkeydown = e => { if (e.key === 'Enter') { e.preventDefault(); next(); } };
        showRestore('Import a share file', [file.name,
            'Use the same name each time for the same person. Letters, digits, dot, underscore and hyphen only.'],
            [], [{ text: 'Preview', run: next }, closeAction], label);
        name.focus();
    } catch (err) {
        importFailed(err, false);
    }
}

async function previewImport(fileName, plan, from) {
    if (restoreBusy) return;
    if (!from) {
        showToast('Who is it from?', 'Type a name for the sender first.', true);
        return;
    }
    restoreBusy = true;
    restoreCancelled = false;
    try {
        const r = await sendRestore(plan.batches, importURL(from, false), restoreProgress('Checking the file…'));
        const actions = r.added ? [{ text: 'Import', run: () => applyImport(plan, from) }, closeAction] : [closeAction];
        showRestore('Preview: nothing has changed yet', [
            `${fileName}, from ${from}`,
            r.added ? 'It will appear in Shared with me. Your own notebooks are not changed.' : 'There is nothing new to import.',
        ], [{ heading: `Refused (${r.rejected.toLocaleString()})`, items: r.reasons }], actions);
    } catch (err) {
        importFailed(err, false);
    } finally {
        restoreBusy = false;
    }
}

async function applyImport(plan, from) {
    if (restoreBusy) return;
    restoreBusy = true;
    restoreCancelled = false;
    try {
        const r = await sendRestore(plan.batches, importURL(from, true), restoreProgress('Importing…'));
        showRestore('Import finished', [`It is in Shared with me under ${from}.`],
            [{ heading: `Refused (${r.rejected.toLocaleString()})`, items: r.reasons }], [closeAction]);
        openShared();
    } catch (err) {
        importFailed(err, true);
    } finally {
        restoreBusy = false;
    }
}
