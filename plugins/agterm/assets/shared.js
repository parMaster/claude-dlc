// what the review page and the code explorer both use: theme colors, highlighting, markdown, fuzzy matching, text search
const webrevShared = (() => {
  const applyTheme = ({background, foreground, style}) => {
    // WEBREV_BACKGROUND / WEBREV_FOREGROUND replace the theme colors; a chosen foreground is used as is, not softened
    if (background) document.documentElement.style.setProperty('--bg', background);
    if (foreground) {
      document.documentElement.style.setProperty('--fg', foreground);
      document.documentElement.style.setProperty('--text', foreground);
    }
    // an opaque page surface in the terminal's own background: matching a darkened sidebar tint made the text too
    // contrasty to read for long, so the sidebar shift is ignored
    (() => {
      if (style === 'terminal') return;
      const cs = getComputedStyle(document.documentElement);
      const rgb = (name) => {
        const m = /^#([0-9a-f]{6})$/i.exec(cs.getPropertyValue(name).trim());
        return m ? [0, 2, 4].map((i) => parseInt(m[1].slice(i, i + 2), 16)) : null;
      };
      const mix = (a, b, t) => a.map((c, i) => Math.round(c * (1 - t) + b[i] * t));
      const hex = (c) => '#' + c.map((v) => v.toString(16).padStart(2, '0')).join('');
      const page = rgb('--bg');
      const fg = rgb('--fg');
      if (!page) return;
      document.documentElement.style.setProperty('--page', hex(page));
      if (!fg) return;
      document.documentElement.style.setProperty('--hairline', hex(mix(page, fg, 0.1)));
      document.documentElement.style.setProperty('--bar', hex(mix(page, fg, 0.06)));
    })();
  };

  const esc = (s) => s.replace(/[&<>"']/g, (c) => ({'&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;'}[c]));

  // highlight spans can cross source lines; annotation rows must remain independently valid html
  const highlightLines = (content, lang) => {
    if (!lang || !window.hljs || !hljs.getLanguage(lang)) return content.split('\n').map(esc);
    const html = hljs.highlight(content, {language: lang, ignoreIllegals: true}).value;
    const lines = [];
    const open = [];
    let line = '';
    const re = /<span class="([^"]*)">|<\/span>|\n|[^<\n]+/g;
    for (const m of html.matchAll(re)) {
      if (m[0] === '\n') {
        lines.push(line + '</span>'.repeat(open.length));
        line = open.map((c) => '<span class="' + c + '">').join('');
        continue;
      }
      if (m[0] === '</span>') open.pop();
      if (m[1] !== undefined) open.push(m[1]);
      line += m[0];
    }
    lines.push(line + '</span>'.repeat(open.length));
    return lines;
  };

  const codeHTML = (content, firstLine, lang) => {
    const lines = highlightLines(content.replace(/\n$/, ''), lang);
    const rows = lines.map((l, i) => {
      const n = firstLine + i;
      return '<div class="cl" data-ls="' + n + '" data-le="' + n + '">' + (l || ' ') + '</div>';
    });
    return '<pre class="code"' + (lang ? ' data-lang="' + esc(lang) + '"' : '') + '>' + rows.join('') + '</pre>';
  };

  const renderMarkdown = (source) => {
    const srcLines = source.split('\n');
    // raw html is off: the page can run agterm commands, so document markup must never become live
    const md = window.markdownit({html: false, linkify: true});
    // yaml front matter is shown as code; blanking it keeps markdown-it's line map aligned with the file
    let front = '';
    let body = source;
    const fm = /^---\n[\s\S]*?\n---(\n|$)/.exec(source);
    if (fm) {
      front = codeHTML(fm[0], 1, 'yaml');
      body = '\n'.repeat(fm[0].split('\n').length - 1) + source.slice(fm[0].length);
    }
    const tokens = md.parse(body, {});
    for (const t of tokens) {
      if (!t.map || !['paragraph_open', 'heading_open', 'tr_open', 'hr'].includes(t.type)) continue;
      let le = t.map[1];
      while (le > t.map[0] + 1 && srcLines[le - 1].trim() === '') le--;
      t.attrSet('data-ls', String(t.map[0] + 1));
      t.attrSet('data-le', String(le));
    }
    // markdown-it core has no task lists; the checkbox token is built here, never taken from the document
    for (const t of tokens) {
      const first = t.type === 'inline' && t.children && t.children[0];
      const m = first && first.type === 'text' && /^\[([ xX])\] /.exec(first.content);
      if (!m) continue;
      first.content = first.content.slice(4);
      const box = new md.core.State.prototype.Token('html_inline', '', 0);
      box.content = '<span class="task' + (m[1] === ' ' ? '' : ' done') + '"></span>';
      t.children.unshift(box);
    }
    const r = md.renderer.rules;
    r.paragraph_open = (tk, i, opts, env, self) =>
      tk[i].hidden ? '<span class="tp"' + self.renderAttrs(tk[i]) + '>' : self.renderToken(tk, i, opts);
    r.paragraph_close = (tk, i, opts, env, self) => (tk[i].hidden ? '</span>' : self.renderToken(tk, i, opts));
    r.fence = (tk, i) => codeHTML(tk[i].content, tk[i].map[0] + 2, tk[i].info.trim().split(/\s+/)[0]);
    r.code_block = (tk, i) => codeHTML(tk[i].content, tk[i].map[0] + 1, '');
    return front + md.renderer.render(tokens, md.options, {});
  };

  // subsequence match, leftmost per letter; runs and word starts score higher, an earlier first hit breaks ties
  const fuzzy = (query, text) => {
    const t = text.toLowerCase();
    const pos = [];
    let score = 0;
    let from = 0;
    for (const ch of query.toLowerCase().replace(/\s+/g, '')) {
      const at = t.indexOf(ch, from);
      if (at < 0) return null;
      score += 1;
      if (pos.length && at === pos[pos.length - 1] + 1) score += 3;
      if (at === 0 || /[\s\-_/.(]/.test(t[at - 1])) score += 2;
      pos.push(at);
      from = at + 1;
    }
    return {score: score - pos[0] * 0.01, pos};
  };

  const textSearch = (() => {
    // a block's text with whitespace runs collapsed; block text never changes, so each is read once
    const models = new WeakMap();
    const chars = (el, take) => {
      let space = true;
      // the sign of a diff line is not part of its text
      const walk = document.createTreeWalker(el, NodeFilter.SHOW_TEXT, (n) => (n.parentNode.className === 'sg' ? NodeFilter.FILTER_REJECT : NodeFilter.FILTER_ACCEPT));
      for (let n = walk.nextNode(); n; n = walk.nextNode()) {
        const s = n.nodeValue;
        for (let i = 0; i < s.length; i++) {
          const ws = /\s/.test(s[i]);
          if (ws && space) continue;
          take(ws ? ' ' : s[i], n, i);
          space = ws;
        }
      }
      return space;
    };
    const modelOf = (el) => {
      let m = models.get(el);
      if (m) return m;
      const text = [];
      if (chars(el, (c) => text.push(c)) && text.length) text.pop();
      // a char whose lowercase is longer, like İ, keeps its case so offsets stay aligned
      m = {text: text.join(''), lower: text.map((c) => (c.toLowerCase().length === 1 ? c.toLowerCase() : c)).join(''), map: null};
      models.set(el, m);
      return m;
    };
    // the text node and offset behind each char turn a match in the flat text into a Range; only a block with a match needs them
    const rangeOf = (el, at, len) => {
      const m = modelOf(el);
      if (!m.map) { m.map = []; chars(el, (c, n, i) => m.map.push([n, i])); }
      const r = document.createRange();
      r.setStart(m.map[at][0], m.map[at][1]);
      r.setEnd(m.map[at + len - 1][0], m.map[at + len - 1][1] + 1);
      return r;
    };
    const queryOf = (typed) => typed.replace(/\s+/g, ' ').toLowerCase();
    // every match of a query in document order
    const matches = (blocks, q) => {
      const hits = [];
      for (const el of blocks) {
        const {lower} = modelOf(el);
        for (let at = lower.indexOf(q); at >= 0; at = lower.indexOf(q, at + q.length)) hits.push({el, range: rangeOf(el, at, q.length)});
      }
      return hits;
    };
    // a list row shows a window of text around the first hit, so a hit deep in a long paragraph stays visible
    const snippet = (text, at, len) => {
      const start = Math.max(0, at - 30);
      const end = Math.min(text.length, Math.max(start + 160, at + len));
      return [(start > 0 ? '…' : '') + text.slice(start, at), text.slice(at, at + len), text.slice(at + len, end) + (end < text.length ? '…' : '')];
    };
    // highlights paint ranges without touching the DOM; ::highlight may not see page variables, so the
    // colors are resolved here and written as plain values
    const canPaint = !!(window.CSS && CSS.highlights && window.Highlight);
    let painted = null;
    const paint = (hits, current) => {
      if (!canPaint) return;
      if (!hits.length) { CSS.highlights.delete('wr-hit'); CSS.highlights.delete('wr-cur'); painted = null; return; }
      if (!document.getElementById('wr-highlights')) {
        const probe = document.createElement('span');
        document.body.append(probe);
        const tone = (pct) => {
          probe.style.backgroundColor = 'color-mix(in srgb, var(--warn) ' + pct + '%, transparent)';
          return getComputedStyle(probe).backgroundColor;
        };
        const st = document.createElement('style');
        st.id = 'wr-highlights';
        st.textContent = '::highlight(wr-hit) { background-color: ' + tone(30) + '; }\n'
          + '::highlight(wr-cur) { background-color: ' + tone(70) + '; }';
        document.head.append(st);
        probe.remove();
      }
      if (hits !== painted) {
        const all = new Highlight();
        for (const h of hits) all.add(h.range);
        CSS.highlights.set('wr-hit', all);
        painted = hits;
      }
      CSS.highlights.set('wr-cur', new Highlight(current.range));
    };
    return {queryOf, modelOf, matches, snippet, paint};
  })();

  return {applyTheme, esc, highlightLines, codeHTML, renderMarkdown, fuzzy, textSearch};
})();
