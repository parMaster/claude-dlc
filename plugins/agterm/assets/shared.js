// what the review page and the code explorer both use: theme colors, highlighting, markdown, fuzzy matching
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

  return {applyTheme, esc, highlightLines, codeHTML, renderMarkdown, fuzzy};
})();
