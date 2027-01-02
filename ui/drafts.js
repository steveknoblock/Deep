// Keeps unsaved editor text in the browser, the way VS Code keeps unsaved
// files, so it survives switching notebooks, reloading and signing in again.
// Drafts are kept per signed-in user. Nothing here talks to the server.
(function () {
    'use strict';

    const PREFIX = 'deep_draft:';
    // Drafts the browser could not store (storage full or blocked). They last
    // only as long as the page, so the page warns before it is closed.
    const unstored = new Map();

    // The user ID in the session token, or '' if it can't be read.
    function userFrom(jwt) {
        try {
            const part = jwt.split('.')[1].replace(/-/g, '+').replace(/_/g, '/');
            const sub = JSON.parse(atob(part)).sub;
            return typeof sub === 'string' ? sub : '';
        } catch (e) { return ''; }
    }

    const key = (user, tag) => PREFIX + encodeURIComponent(user) + ':' + tag;

    // tag '' is the quick note. Returns {content, base, merged} or null.
    function read(user, tag) {
        const k = key(user, tag);
        if (unstored.has(k)) return unstored.get(k);
        if (!user) return null;
        try { return JSON.parse(localStorage.getItem(k)); } catch (e) { return null; }
    }

    function write(user, tag, draft) {
        const k = key(user, tag);
        try {
            if (!user) throw new Error('unknown user');
            localStorage.setItem(k, JSON.stringify(draft));
            unstored.delete(k);
        } catch (e) {
            unstored.set(k, draft);
        }
    }

    function remove(user, tag) {
        const k = key(user, tag);
        unstored.delete(k);
        if (!user) return;
        try { localStorage.removeItem(k); } catch (e) {}
    }

    window.Drafts = { userFrom, read, write, remove };
    window.addEventListener('beforeunload', e => {
        if (!unstored.size) return;
        e.preventDefault();
        e.returnValue = '';
    });
})();
