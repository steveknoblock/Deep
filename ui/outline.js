// Heading list for the document editor. It only reads the textarea's Markdown
// and moves the cursor and scroll position; it never changes the text.
(function () {
    'use strict';

    // Returns [{level, text, start, end}] for the '#' headings in Markdown.
    // start and end are offsets of the heading line. Fenced code and front
    // matter blocks (which merged posts bring along) are skipped. Underlined
    // (=== / ---) headings are not listed: a '---' used as a divider would
    // otherwise turn the line above it into a heading.
    function parseHeadings(source) {
        const lines = source.split('\n');
        const found = [];
        let offset = 0;
        let fence = '';
        let skipTo = -1;
        for (let i = 0; i < lines.length; i++) {
            const line = lines[i];
            const start = offset;
            offset += line.length + 1;
            if (i <= skipTo) continue;

            const mark = /^ {0,3}(`{3,}|~{3,})(.*)$/.exec(line);
            if (fence) {
                if (mark && mark[1][0] === fence[0] && mark[1].length >= fence.length && !mark[2].trim()) fence = '';
                continue;
            }
            if (mark) { fence = mark[1]; continue; }

            // Front matter: '---', then a 'key:' line, up to the closing '---'.
            if (/^---\s*$/.test(line) && /^[A-Za-z_][\w -]*:/.test(lines[i + 1] || '')) {
                let j = i + 1;
                while (j < lines.length && !/^---\s*$/.test(lines[j])) j++;
                if (j < lines.length) { skipTo = j; continue; }
            }

            const h = /^ {0,3}(#{1,6})[ \t]+(.*)$/.exec(line);
            if (!h) continue;
            const text = h[2].trim()
                .replace(/(^|\s+)#+$/, '')
                .replace(/!?\[([^\]]*)\]\([^)]*\)/g, '$1')
                .replace(/(\*\*|__|~~|`|\*)(.+?)\1/g, '$2')
                .trim();
            if (text) found.push({ level: h[1].length, text, start, end: start + line.replace(/\r$/, '').length });
        }
        return found;
    }

    if (typeof module !== 'undefined') module.exports = { parseHeadings };
    if (typeof document === 'undefined') return;

    const textarea = document.getElementById('doc-textarea');
    const nav = document.getElementById('doc-outline');
    const toggle = document.getElementById('outline-btn');
    const KEY = 'deep_outline_open';
    let headings = [];
    let tops = [];      // pixel position of each heading inside the textarea
    let clicked = -1;   // keeps a clicked heading current when it can't scroll to the top
    let timer = 0;

    let open = true;
    try { open = localStorage.getItem(KEY) !== '0'; } catch (e) {}

    // A textarea can't say where a character is, and lines wrap, so lay the
    // same text out in a hidden copy and measure markers there.
    function measure() {
        tops = [];
        if (!headings.length || !textarea.clientWidth) return;
        const style = getComputedStyle(textarea);
        const copy = document.createElement('div');
        ['fontFamily', 'fontSize', 'fontWeight', 'fontStyle', 'letterSpacing', 'lineHeight', 'tabSize',
         'textIndent', 'textTransform', 'wordSpacing', 'paddingTop', 'paddingRight',
         'paddingBottom', 'paddingLeft'].forEach(p => { copy.style[p] = style[p]; });
        Object.assign(copy.style, {
            position: 'absolute', visibility: 'hidden', top: '0', left: '-9999px',
            boxSizing: 'border-box', width: textarea.clientWidth + 'px',
            whiteSpace: 'pre-wrap', overflowWrap: 'break-word',
        });
        let done = 0;
        const markers = headings.map(h => {
            copy.append(textarea.value.slice(done, h.start));
            done = h.start;
            const marker = document.createElement('span');
            copy.append(marker);
            return marker;
        });
        copy.append(textarea.value.slice(done));
        document.body.append(copy);
        const padding = parseFloat(style.paddingTop);
        tops = markers.map(m => m.offsetTop - padding);
        copy.remove();
    }

    function markCurrent() {
        let current = clicked;
        if (current < 0) {
            tops.forEach((top, i) => { if (top <= textarea.scrollTop + 8) current = i; });
        }
        nav.querySelectorAll('button').forEach((b, i) => {
            if (i === current) b.setAttribute('aria-current', 'true');
            else b.removeAttribute('aria-current');
        });
    }

    function goTo(i) {
        const h = headings[i];
        clicked = i;
        textarea.focus({ preventScroll: true });
        // Cursor at the end of the heading line, so Merge adds under it.
        textarea.setSelectionRange(h.end, h.end);
        if (tops.length) textarea.scrollTop = tops[i];
        markCurrent();
    }

    function refresh() {
        clearTimeout(timer);
        clicked = -1;
        nav.hidden = !open;
        toggle.setAttribute('aria-pressed', String(open));
        if (!open) return;
        headings = parseHeadings(textarea.value);
        const top = Math.min(...headings.map(h => h.level));
        const scroll = nav.scrollTop;
        nav.replaceChildren(...headings.map((h, i) => {
            const button = document.createElement('button');
            button.type = 'button';
            button.textContent = h.text;
            button.title = h.text;
            button.style.paddingLeft = 8 + (h.level - top) * 12 + 'px';
            button.addEventListener('click', () => goTo(i));
            return button;
        }));
        if (!headings.length) nav.textContent = 'No headings yet. Start a line with "# ".';
        nav.scrollTop = scroll;
        measure();
        markCurrent();
    }

    function later() {
        clearTimeout(timer);
        timer = setTimeout(refresh, 150);
    }

    textarea.addEventListener('input', later);
    textarea.addEventListener('scroll', () => { if (open) markCurrent(); });
    // Scrolling by hand ends the hold on a clicked heading.
    ['wheel', 'touchstart', 'mousedown', 'keydown'].forEach(type =>
        textarea.addEventListener(type, () => { clicked = -1; }, { passive: true }));
    // Re-measure when the view is shown or the editor changes width.
    new ResizeObserver(later).observe(textarea);

    toggle.addEventListener('click', () => {
        open = !open;
        try { localStorage.setItem(KEY, open ? '1' : '0'); } catch (e) {}
        refresh();
    });

    window.Outline = { refresh };
    refresh();
})();
