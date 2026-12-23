(function () {
  'use strict';

  const $ = (id) => document.getElementById(id);
  const call = (method, ...args) => window.mygo.call('Maker.' + method, ...args);

  const ROW = 40;
  const KINDS = { items: 'Itens', weapons: 'Armas', armors: 'Armaduras' };
  const SECTIONS = [
    ['overview', 'Visão geral'], ['items', 'Itens'], ['weapons', 'Armas'], ['armors', 'Armaduras'],
    ['party', 'Grupo'], ['switches', 'Switches'], ['variables', 'Variáveis'], ['tree', 'Árvore de dados'],
  ];

  let state = null; // save aberto
  let game = null; // jogo em exibição na tela de ferramentas
  let section = 'library';
  let filter = '';
  let catalog = false;
  let busy = false;

  // has informa se o formato do save aberto oferece a seção.
  const has = (id) => (id === 'tree' ? state.hasTree : !(state.missing || []).includes(id));

  // el cria elementos sem interpretar HTML: nomes vêm dos arquivos do jogo.
  function el(tag, props, ...children) {
    const node = document.createElement(tag);
    for (const [key, value] of Object.entries(props || {})) {
      if (key.startsWith('on')) node.addEventListener(key.slice(2), value);
      else if (key in node) node[key] = value;
      else node.setAttribute(key, value);
    }
    node.append(...children.filter((c) => c !== null && c !== undefined));
    return node;
  }

  let toastTimer;
  function toast(text, isError) {
    const t = $('toast');
    t.textContent = text;
    t.className = isError ? 'error' : '';
    t.hidden = false;
    clearTimeout(toastTimer);
    toastTimer = setTimeout(() => { t.hidden = true; }, isError ? 9000 : 4000);
  }

  async function attempt(work) {
    try {
      return await work();
    } catch (err) {
      toast(err && err.message ? err.message : String(err), true);
      return undefined;
    }
  }

  function ask(text, action) {
    const dialog = $('confirm');
    $('confirmText').textContent = text;
    $('confirmYes').textContent = action;
    dialog.returnValue = '';
    dialog.showModal();
    return new Promise((resolve) => {
      dialog.addEventListener('close', () => resolve(dialog.returnValue === 'yes'), { once: true });
    });
  }

  // apply executa uma edição. Em caso de erro redesenha a tela, para o campo
  // voltar ao valor que está no save.
  async function apply(work, message, redraw) {
    const next = await attempt(work);
    if (next === undefined) return render();
    if (next === null) return undefined;
    state = next;
    chrome();
    if (message) toast(message);
    if (redraw) await render();
    return undefined;
  }

  function go(to) {
    section = to;
    filter = '';
    render();
    $('view').focus();
  }

  async function open(path) {
    if (!path || busy) return;
    if (await attempt(() => call('IsGame', path))) {
      const found = await attempt(() => call('Inspect', path));
      if (found) { game = found; go('game'); }
      return;
    }
    let discard = false;
    if (state && state.dirty) {
      discard = await ask(`${state.filename} tem alterações não gravadas.`, 'Descartar e abrir');
      if (!discard) return;
    }
    const next = await attempt(() => call('Open', path, discard));
    if (next) {
      state = next;
      go('overview');
      if (state.warning) toast(state.warning, true);
    }
  }

  function chrome() {
    const nav = [['library', 'Biblioteca']];
    if (game) nav.push(['game', 'Ferramentas do jogo']);
    if (state) nav.push(...SECTIONS.filter(([id]) => has(id)));
    $('nav').replaceChildren(...nav.map(([id, label]) => {
      const button = el('button', { onclick: () => go(id) }, label);
      if (id === section) button.setAttribute('aria-current', 'page');
      return button;
    }));
    $('topbar').hidden = !state;
    if (!state) return;
    $('fileTitle').textContent = `${state.title} · ${state.filename}${state.dirty ? ' •' : ''}`;
    $('fileMeta').textContent = `${state.engine} · ${state.container}${state.dirty ? ' · alterações não gravadas' : ''}`;
    $('undo').disabled = !state.canUndo;
    $('redo').disabled = !state.canRedo;
    $('save').disabled = !state.dirty;
  }

  let renderSeq = 0;
  async function render() {
    const seq = ++renderSeq;
    chrome();
    const view = $('view');
    const draw = VIEWS[section] || (KINDS[section] ? () => inventory(section) : VIEWS.library);
    const content = await attempt(draw);
    if (seq !== renderSeq || !content) return;
    view.className = content.fill ? 'view fill' : 'view';
    view.replaceChildren(...content.nodes);
    if (content.after) content.after();
  }

  const gameRow = (g, ...extra) => el('div', { className: 'item' },
    el('button', { className: 'open', onclick: () => open(g.path) }, el('strong', {}, g.title), el('small', {}, g.path)), ...extra);

  function renameButton(g) {
    return el('button', {
      className: 'btn quiet',
      onclick: (e) => {
        const row = e.target.closest('.item');
        const input = el('input', { type: 'text', value: g.title, className: 'grow', 'aria-label': 'Novo nome do jogo' });
        const finish = async (commit) => {
          if (commit && input.value.trim() && input.value !== g.title) await attempt(() => call('RenameGame', g.path, input.value));
          render();
        };
        input.addEventListener('keydown', (k) => { if (k.key === 'Enter') finish(true); if (k.key === 'Escape') finish(false); });
        row.replaceChildren(input, el('button', { className: 'btn', onclick: () => finish(true) }, 'Renomear'));
        input.select();
      },
    }, 'Renomear');
  }

  async function libraryView() {
    const lib = await call('Library');
    const nodes = [el('h2', {}, 'Biblioteca'), el('p', { className: 'muted' }, 'Abra um save para editar, ou a pasta de um jogo para desempacotar e decifrar. Também dá para arrastar para esta janela.')];
    const recent = lib.recent || [], games = lib.games || [], neighbors = lib.neighbors || [];
    if (recent.length) {
      nodes.push(el('h3', {}, 'Saves recentes'), el('div', { className: 'list' }, ...recent.map((r) => el('div', { className: 'item' },
        el('button', { className: 'open', title: r.path, onclick: () => open(r.path) }, el('strong', {}, `${r.title} · ${r.filename}`), el('small', {}, `${r.engine} · ${when(r.last_opened * 1000)}`))))),
      el('button', { className: 'btn quiet', onclick: async () => { await attempt(() => call('ClearRecent')); render(); } }, 'Limpar recentes'));
    }
    if (games.length) {
      nodes.push(el('h3', {}, 'Jogos'), el('div', { className: 'list' }, ...games.map((g) => gameRow(g, renameButton(g),
        el('button', {
          className: 'btn quiet',
          onclick: async () => {
            if (await ask(`Tirar “${g.title}” da biblioteca? Os arquivos do jogo não são apagados.`, 'Tirar da biblioteca')) {
              await attempt(() => call('RemoveGame', g.path));
              render();
            }
          },
        }, 'Remover')))));
    }
    if (neighbors.length) nodes.push(el('h3', {}, 'Encontrados ao lado'), el('div', { className: 'list' }, ...neighbors.map((g) => gameRow(g))));
    return { nodes };
  }

  const when = (ms) => new Date(ms).toLocaleString('pt-BR', { dateStyle: 'short', timeStyle: 'short' });
  const facts = (pairs) => el('dl', { className: 'facts' }, ...pairs.map(([k, v]) => el('div', {}, el('dt', {}, k), el('dd', {}, v))));

  function gameView() {
    const g = game;
    const tool = async (work) => {
      busy = true;
      document.querySelectorAll('[data-tool]').forEach((b) => { b.disabled = true; });
      $('toolProgress').hidden = false;
      const text = await attempt(work);
      busy = false;
      const found = await attempt(() => call('Inspect', g.root));
      if (found) game = found;
      if (section === 'game') await render();
      if (text) toast(text);
    };
    const button = (label, work) => el('button', { className: 'btn', 'data-tool': '', disabled: busy, onclick: () => tool(work) }, label);
    const nodes = [
      el('h2', {}, g.title), el('p', { className: 'muted mono' }, g.root), el('h3', {}, 'Diagnóstico'),
      el('div', { className: 'card' }, facts([
        ['Motor', g.engine || 'não reconhecido'], ['Pacotes', String((g.archives || []).length)],
        ['Imagens e áudios cifrados', g.encrypted.toLocaleString('pt-BR')], ['Saves', String(g.saves)]])),
    ];
    const tools = (g.archives || []).map((a) => el('div', { className: 'item' },
      el('span', { className: 'grow', title: a.path }, a.path.split(/[\\/]/).pop()), el('small', {}, a.kind), button('Desempacotar', () => call('Unpack', a.path))));
    if (g.encrypted) {
      tools.push(el('div', { className: 'item' }, el('span', { className: 'grow' }, 'Decifrar imagens e áudios'),
        button('Para outra pasta', () => call('Decrypt', g.root, false)), button('Dentro do jogo', () => call('Decrypt', g.root, true))));
    }
    nodes.push(el('h3', {}, 'Ferramentas'), tools.length ? el('div', { className: 'list' }, ...tools)
      : el('p', { className: 'muted' }, 'Nada a desempacotar ou decifrar nesta pasta.'),
    el('div', { id: 'toolProgress', hidden: !busy }, el('progress', { id: 'toolBar', max: 1 }), el('small', { id: 'toolText' })));
    if ((g.slots || []).length) {
      nodes.push(el('h3', {}, 'Saves'), el('div', { className: 'list' }, ...g.slots.map((s) => el('div', { className: 'item' },
        el('button', { className: 'open', onclick: () => open(s.path) }, el('strong', {}, s.filename)),
        el('small', {}, when(Date.parse(s.modified)) + (s.backup ? ' · editado' : ''))))));
    }
    return { nodes };
  }

  // number cria um campo que grava ao confirmar, e não a cada tecla.
  function number(value, label, set) {
    return el('input', {
      type: 'number', value: String(value), 'aria-label': label,
      onchange: (e) => {
        const n = Number(e.target.value);
        if (e.target.value === '' || !Number.isInteger(n)) { toast('Digite um número inteiro.', true); e.target.value = String(value); return; }
        set(n);
      },
    });
  }

  function overview() {
    const s = state;
    const quick = (label, work) => el('button', { className: 'btn', onclick: () => apply(work, `${label}: feito`, true) }, label);
    const nodes = [el('h2', {}, 'Visão geral')];
    if (s.hasGold) {
      nodes.push(el('h3', {}, s.currency || 'Ouro'), el('div', { className: 'gold' },
        number(s.gold, 'Ouro', (n) => apply(() => call('SetGold', n), '', true)),
        ...[1000, 100000].map((n) => el('button', { className: 'btn', onclick: () => apply(() => call('SetGold', state.gold + n), '', true) }, '+' + n.toLocaleString('pt-BR')))));
    }
    nodes.push(el('h3', {}, 'Save'), el('div', { className: 'card' }, facts([
      ...(s.playtime || s.steps ? [['Tempo de jogo', s.playtime || '—'], ['Passos', s.steps.toLocaleString('pt-BR')]] : []),
      ...(has('party') ? [['Personagens', String((s.actors || []).length)]] : []),
      ['Banco de dados do jogo', s.database || 'não encontrado: os nomes aparecem como números']])));
    const actions = [
      ['party', 'Curar o grupo', () => call('Quick', 'heal')], ['party', 'Subir 5 níveis', () => call('Quick', 'level')], ['party', 'Atributos em 999', () => call('Quick', 'stats')],
      ['items', 'Todos os itens × 99', () => call('UnlockAll', 'items', 99)], ['weapons', 'Todas as armas × 1', () => call('UnlockAll', 'weapons', 1)], ['armors', 'Todas as armaduras × 1', () => call('UnlockAll', 'armors', 1)],
    ].filter(([id]) => has(id));
    if (actions.length) nodes.push(el('h3', {}, 'Ações rápidas'), el('div', { className: 'actions' }, ...actions.map(([, label, work]) => quick(label, work))));
    return { nodes };
  }

  // listView mostra listas de milhares de linhas criando só as visíveis.
  function listView(title, rows, draw, extra) {
    const search = el('input', { type: 'search', placeholder: 'Filtrar por nome ou número', value: filter, 'aria-label': 'Filtrar' });
    const scroller = el('div', { className: 'list scroller' });
    const space = el('div');
    const empty = el('p', { className: 'empty' }, 'Nada a mostrar aqui.');
    let shown = rows;
    const paint = () => {
      const first = Math.max(0, Math.floor(scroller.scrollTop / ROW) - 5);
      const last = Math.min(shown.length, first + Math.ceil(scroller.clientHeight / ROW) + 10);
      space.replaceChildren(...shown.slice(first, last).map((r, i) => {
        const node = draw(r);
        node.style.top = `${(first + i) * ROW}px`;
        return node;
      }));
    };
    const refilter = () => {
      const q = filter.trim().toLowerCase();
      shown = q ? rows.filter((r) => String(r.id) === q || r.name.toLowerCase().includes(q)) : rows;
      space.style.height = `${shown.length * ROW}px`;
      scroller.hidden = shown.length === 0;
      empty.hidden = shown.length > 0;
      paint();
    };
    search.addEventListener('input', () => { filter = search.value; scroller.scrollTop = 0; refilter(); });
    scroller.addEventListener('scroll', () => {
      // Redesenhar destruiria um campo em edição que ainda está na tela.
      if (!space.contains(document.activeElement)) paint();
      else { document.activeElement.blur(); paint(); }
    });
    scroller.append(space);
    return {
      fill: true, after: refilter,
      nodes: [el('h2', {}, title), el('div', { className: 'toolbar' }, search, extra || null), empty, scroller],
    };
  }

  const line = (r, control) => el('div', { className: 'item' }, el('span', { className: 'id' }, String(r.id)), el('span', { className: 'grow', title: r.name }, r.name), control);

  async function inventory(kind) {
    const rows = (await call('Inventory', kind, catalog)) || [];
    const toggle = el('label', {}, el('input', { type: 'checkbox', checked: catalog, onchange: (e) => { catalog = e.target.checked; render(); } }), 'Mostrar tudo o que existe no jogo');
    return listView(KINDS[kind], rows, (r) => line(r, number(r.quantity, `Quantidade de ${r.name}`, (n) => {
      r.quantity = Math.max(0, n);
      apply(() => call('SetItem', kind, r.id, n));
    })), state.database ? toggle : null);
  }

  async function switches() {
    const rows = (await call('Switches')) || [];
    return listView('Switches', rows, (r) => line(r, el('input', {
      type: 'checkbox', checked: r.value, 'aria-label': r.name,
      onchange: (e) => { r.value = e.target.checked; apply(() => call('SetSwitch', r.id, r.value)); },
    })));
  }

  async function variables() {
    const rows = (await call('Variables')) || [];
    return listView('Variáveis', rows, (r) => line(r, el('input', {
      type: 'text', className: 'mono', value: r.value, readOnly: r.fixed, 'aria-label': r.name,
      title: r.fixed ? 'Valor composto: edite na árvore de dados' : '',
      onchange: (e) => { r.value = e.target.value; apply(() => call('SetVariable', r.id, r.value)); },
    })));
  }

  function party() {
    const actors = state.actors || [];
    return {
      nodes: [el('h2', {}, 'Grupo'), actors.length ? el('div', { className: 'actors' }, ...actors.map((a) => el('div', { className: 'card actor' },
        el('h3', {}, a.name, a.inParty ? el('span', { className: 'tag' }, 'no grupo') : null),
        el('div', { className: 'stats' }, ...(a.stats || []).map((s) => {
          const input = number(s.value, `${s.label} de ${a.name}`, (n) => apply(() => call('SetActor', a.id, s.key, n), '', true));
          input.readOnly = s.readOnly;
          return el('label', {}, s.label, input);
        }))))) : el('p', { className: 'empty' }, 'Nenhum personagem encontrado neste save.')],
    };
  }

  const PAGE = 200;
  async function branch(path) {
    const nodes = (await call('Children', path)) || [];
    const list = el('ul');
    const more = (from) => {
      for (const n of nodes.slice(from, from + PAGE)) {
        const at = [...path, n.key];
        const type = n.type ? [el('small', {}, n.type), ' '] : [];
        if (n.kind === 'object' || n.kind === 'array') {
          const details = el('details', {}, el('summary', {}, el('span', { className: 'mono' }, n.key), ' ', ...type, el('small', {}, `${n.children} ${n.kind === 'array' ? 'posições' : 'campos'}`)));
          details.addEventListener('toggle', async () => {
            const children = await attempt(() => branch(at));
            if (children) details.append(children);
          }, { once: true });
          list.append(el('li', {}, details));
        } else {
          list.append(el('li', { className: 'leaf' }, el('span', { className: 'mono' }, n.key), ...type, el('input', {
            type: 'text', className: 'mono', value: n.value, readOnly: n.readOnly, 'aria-label': at.join('.'),
            title: n.readOnly ? 'Somente leitura' : '',
            onchange: (e) => apply(() => call('SetNode', at, e.target.value)),
          })));
        }
      }
      if (from + PAGE < nodes.length) {
        const next = el('button', { className: 'btn', onclick: () => { next.remove(); more(from + PAGE); } }, `Mostrar mais (faltam ${nodes.length - from - PAGE})`);
        list.append(next);
      }
    };
    more(0);
    return list;
  }

  async function tree() {
    return { nodes: [el('h2', {}, 'Árvore de dados'), el('p', { className: 'muted' }, 'Todos os valores do save, sem validação do significado. O tipo de cada valor é mantido.'), el('div', { className: 'card tree' }, await branch([]))] };
  }

  const VIEWS = { library: libraryView, game: gameView, overview, party, switches, variables, tree };

  // commit força o onchange do campo em edição, que não dispara por atalho.
  const commit = async () => {
    if (document.activeElement && document.activeElement.tagName === 'INPUT') document.activeElement.blur();
    await new Promise((resolve) => { setTimeout(resolve, 0); });
  };
  const save = async () => { await commit(); if (state) await apply(() => call('Save'), 'Gravado. O original está no arquivo .bak ao lado.'); };
  const travel = (method) => { if (state) apply(() => call(method), '', true); };

  $('openFile').onclick = async () => open(await attempt(() => call('PickFile')));
  $('openFolder').onclick = async () => open(await attempt(() => call('PickFolder')));
  $('save').onclick = save;
  $('saveAs').onclick = () => apply(() => call('SaveAs'), 'Gravado.');
  $('undo').onclick = () => travel('Undo');
  $('redo').onclick = () => travel('Redo');
  $('export').onclick = async () => { const path = await attempt(() => call('Export')); if (path) toast(`Exportado para ${path}`); };

  document.addEventListener('keydown', (e) => {
    if (!(e.ctrlKey || e.metaKey)) return;
    const key = e.key.toLowerCase();
    if (key === 's') { e.preventDefault(); save(); }
    if (key === 'o') { e.preventDefault(); $('openFile').click(); }
    // Dentro de um campo, Ctrl+Z desfaz a digitação.
    if (e.target.tagName === 'INPUT' && e.target.type !== 'checkbox') return;
    if (key === 'z') { e.preventDefault(); travel(e.shiftKey ? 'Redo' : 'Undo'); }
    if (key === 'y') { e.preventDefault(); travel('Redo'); }
  });

  const setTheme = (theme) => { document.documentElement.dataset.theme = theme; };
  setTheme(localStorage.getItem('theme') || (matchMedia('(prefers-color-scheme: light)').matches ? 'light' : 'dark'));
  $('themeToggle').onclick = () => {
    setTheme(document.documentElement.dataset.theme === 'dark' ? 'light' : 'dark');
    localStorage.setItem('theme', document.documentElement.dataset.theme);
  };

  window.mygo.on('file:dropped', open);
  window.mygo.on('tool:progress', (p) => {
    const bar = $('toolBar');
    if (!bar) return;
    bar.max = p.total;
    bar.value = p.done;
    $('toolText').textContent = `${p.done} de ${p.total} · ${p.path}`;
  });

  (async () => {
    state = await attempt(() => call('Current')) || null;
    go(state ? 'overview' : 'library');
    open(await attempt(() => call('Initial')));
  })();
})();
