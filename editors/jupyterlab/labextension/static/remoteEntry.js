// needl in JupyterLab. This file is loaded as it is: there is no build step.
//
// JupyterLab's language server client shows underlines and hovers, but no code
// lenses, no code actions and no links. This adds them for needl: the title of a
// note above its lines, a card with the note, its links and its buttons, and the
// story as a page. All of it is asked from `needl lsp` over the connection that
// JupyterLab already has.
(() => {
  let shared;

  // Libraries come from JupyterLab itself.
  const use = async (name) => {
    const versions = Object.values(shared[name] || {});
    if (!versions.length) throw new Error(`needl: JupyterLab has no ${name}`);
    return (await (versions.find((v) => v.loaded) || versions[0]).get())();
  };

  window._JUPYTERLAB = window._JUPYTERLAB || {};
  window._JUPYTERLAB["needl-jupyter"] = {
    init: (scope) => {
      shared = scope;
    },
    get: async (name) => {
      if (name !== "./extension") return () => ({});
      const [lsp, rendermime, docmanager, apputils, application, widgets, view, state] = await Promise.all(
        [
          "@jupyterlab/lsp",
          "@jupyterlab/rendermime",
          "@jupyterlab/docmanager",
          "@jupyterlab/apputils",
          "@jupyterlab/application",
          "@lumino/widgets",
          "@codemirror/view",
          "@codemirror/state",
        ].map(use),
      );
      const plugin = {
        id: "needl-jupyter:notes",
        description: "Shows needl's notes next to the code.",
        autoStart: true,
        requires: [
          lsp.ILSPFeatureManager,
          lsp.ILSPDocumentConnectionManager,
          rendermime.IRenderMimeRegistry,
          docmanager.IDocumentManager,
        ],
        optional: [apputils.ICommandPalette, application.ILabShell],
        activate: (app, features, connections, markdown, documents, palette, shell) =>
          activate({ app, features, connections, markdown, documents, palette, shell, apputils, widgets, view, state }),
      };
      return () => ({ __esModule: true, default: plugin });
    },
  };

  function activate({ app, features, connections, markdown, documents, palette, shell, apputils, widgets, view, state }) {
    const { Decoration, EditorView, WidgetType } = view;
    const { StateEffect, StateField } = state;

    // --- talking to the server ---

    const ask = (connection, method, params) =>
      connection.request ? connection.request(method, params) : connection.connection.sendRequest(method, params);
    const run = (connection, command, argument) =>
      ask(connection, "workspace/executeCommand", { command, arguments: [argument] });

    const listening = new WeakSet();
    connections.connected.connect((_, { connection }) => {
      if (listening.has(connection)) return;
      listening.add(connection);
      connection.connection.onRequest("workspace/codeLens/refresh", () => {
        for (const open of opened) open.later();
        clearTimeout(page.timer);
        page.timer = setTimeout(() => page.refresh().catch(() => {}), 400);
        return null;
      });
    });

    // --- the title above the lines ---

    class Title extends WidgetType {
      constructor(titles, indent, open) {
        super();
        Object.assign(this, { titles, indent, open });
      }
      eq(other) {
        return this.indent === other.indent && JSON.stringify(this.titles) === JSON.stringify(other.titles);
      }
      toDOM() {
        const line = element("div", "needl-titles");
        line.style.paddingLeft = `calc(${this.indent}ch + 6px)`;
        for (const { title, id } of this.titles) {
          const button = element("button", "needl-title", title);
          button.dataset.id = id;
          button.onmousedown = (event) => event.preventDefault();
          button.onclick = () => this.open(id, button);
          line.append(button);
        }
        return line;
      }
      ignoreEvent() {
        return true;
      }
    }

    const setTitles = StateEffect.define();
    const titles = StateField.define({
      create: () => Decoration.none,
      update(value, transaction) {
        value = value.map(transaction.changes);
        for (const effect of transaction.effects) if (effect.is(setTitles)) value = effect.value;
        return value;
      },
      provide: (field) => EditorView.decorations.from(field),
    });

    // One of these per open file or notebook.
    const opened = new Set();
    class Opened {
      constructor(adapter) {
        this.adapter = adapter;
        this.editors = new Set();
        opened.add(this);
        adapter.disposed.connect(() => opened.delete(this));
        adapter.widget.context.model.contentChanged.connect(() => this.later());
        connections.connected.connect(() => this.later());
      }

      get document() {
        return this.adapter.virtualDocument;
      }

      get connection() {
        const connection = this.document && connections.connections.get(this.document.uri);
        return connection && connection.isReady ? connection : null;
      }

      get uri() {
        return { uri: this.document.documentInfo.uri };
      }

      later(ms = 250) {
        clearTimeout(this.timer);
        this.timer = setTimeout(() => this.refresh().catch((error) => console.warn("needl:", error)), ms);
      }

      async refresh() {
        await this.adapter.updateFinished;
        const { connection } = this;
        if (!connection || !connection.serverCapabilities.codeLensProvider) return;
        const document = this.document;
        const lenses = (await ask(connection, "textDocument/codeLens", { textDocument: this.uri })) || [];
        if (this.document !== document) return;
        const perEditor = new Map();
        for (const { range, command } of lenses) {
          if (!command || !command.command.startsWith("needl.")) continue;
          const virtual = document.virtualLines.get(range.start.line);
          const at = virtual && virtual.sourceLine !== null && document.transformVirtualToEditor({ line: range.start.line, ch: 0 });
          if (!at) continue;
          const editor = virtual.editor.getEditor();
          if (!editor) continue;
          const lines = perEditor.get(editor.editor) || new Map();
          const note = { title: command.title, id: command.arguments[0].id, lines: range.end.line - range.start.line };
          lines.set(at.line, [...(lines.get(at.line) || []), note]);
          perEditor.set(editor.editor, lines);
        }
        for (const editor of this.editors) {
          if (!editor.dom.isConnected) this.editors.delete(editor);
        }
        for (const editor of new Set([...this.editors, ...perEditor.keys()])) {
          if (!editor.state.field(titles, false)) continue;
          const marks = [...(perEditor.get(editor) || [])]
            .filter(([line]) => line < editor.state.doc.lines)
            .sort((a, b) => a[0] - b[0])
            .map(([line, found]) => {
              const { from, text } = editor.state.doc.line(line + 1);
              const widget = new Title(found, text.match(/^\s*/)[0].length, (id, near) => {
                // The card goes under the lines the note is about, so that both can be read.
                const at = editor.lineBlockAt(editor.posAtDOM(near.parentNode));
                const first = editor.state.doc.lineAt(at.from).number;
                const last = Math.min(first + Math.min(found.find((note) => note.id === id).lines, 8), editor.state.doc.lines);
                const under = editor.coordsAtPos(editor.state.doc.line(last).to);
                const { left, top, bottom } = near.getBoundingClientRect();
                return card.open(this, id, { left, top, bottom: under ? under.bottom : bottom });
              });
              return Decoration.widget({ widget, block: true, side: -1 }).range(from);
            });
          editor.dispatch({ effects: setTitles.of(Decoration.set(marks)) });
        }
      }

      // The code actions of a note are its buttons.
      async actions(id) {
        const { connection } = this;
        const lenses = (await ask(connection, "textDocument/codeLens", { textDocument: this.uri })) || [];
        const lens = lenses.find(({ command }) => command?.arguments?.[0]?.id === id);
        if (!lens) return [];
        const found = await ask(connection, "textDocument/codeAction", {
          textDocument: this.uri,
          range: lens.range,
          context: { diagnostics: [] },
        });
        return (found || [])
          .map(({ title, command }) => ({ title, ...(typeof command === "string" ? {} : command), label: title }))
          .filter((action) => action.command?.startsWith("needl.") && action.arguments?.[0]?.id === id);
      }
    }

    const adapters = new WeakMap();
    const of = (adapter) => {
      if (!adapters.has(adapter)) adapters.set(adapter, new Opened(adapter));
      return adapters.get(adapter);
    };

    features.register({
      id: "needl-jupyter:notes",
      capabilities: {
        textDocument: {
          codeLens: {},
          codeAction: { codeActionLiteralSupport: { codeActionKind: { valueSet: ["quickfix"] } } },
        },
        workspace: { codeLens: { refreshSupport: true } },
      },
      extensionFactory: {
        name: "needl:titles",
        factory: ({ widgetAdapter }) => {
          const file = of(widgetAdapter);
          const extension = [
            titles,
            view.ViewPlugin.define((editor) => {
              file.editors.add(editor);
              file.later();
              return { destroy: () => file.editors.delete(editor) };
            }),
          ];
          return { instance: () => extension, reconfigure: () => null };
        },
      },
    });

    // --- the card and the page ---

    async function render(text) {
      const renderer = markdown.createRenderer("text/markdown");
      await renderer.renderModel(markdown.createModel({ data: { "text/markdown": text }, trusted: false }));
      renderer.addClass("needl-text");
      return renderer;
    }

    const card = {
      async open(file, id, near) {
        const { text } = (await run(file.connection, "needl.show", { id })) || {};
        if (!text) return this.close();
        const content = await render(text);
        const buttons = element("div", "needl-buttons");
        const actions = await file.actions(id);
        actions.sort((a, b) => (b.command === "needl.confirm") - (a.command === "needl.confirm"));
        for (const action of actions) {
          if (action.command === "needl.follow") continue; // they are links in the text
          const { choice } = action.arguments[0]; // the text already says what speaks against it
          const button = element("button", "needl-button", choice ? `Pick: ${choice}` : action.label);
          button.onclick = async () => {
            const result = await run(file.connection, action.command, action.arguments[0]);
            if (action.command === "needl.page") {
              this.close();
              return page.open(file, id, result);
            }
            await file.refresh();
            await this.open(file, id);
          };
          buttons.append(button);
        }
        const place = near;
        const old = this.node;
        const node = element("div", "needl-card");
        node.needl = file;
        node.style.cssText = place
          ? `left:${Math.min(place.left, window.innerWidth - 580)}px;top:${place.bottom + 4}px`
          : old?.style.cssText || "";
        this.close();
        document.body.append(node);
        widgets.Widget.attach(content, node);
        node.append(buttons);
        this.node = node;
        this.content = content;
        const { bottom, height } = node.getBoundingClientRect();
        if (place && bottom > window.innerHeight - 8) {
          const above = place.top - height - 4;
          node.style.top = `${above > 8 ? above : Math.max(8, window.innerHeight - height - 8)}px`;
        }
      },
      close() {
        this.content?.dispose();
        this.node?.remove();
        this.content = this.node = null;
      },
    };
    document.addEventListener("mousedown", (event) => {
      if (card.node && !event.target.closest(".needl-card, .needl-title")) card.close();
    });
    document.addEventListener("keydown", (event) => event.key === "Escape" && card.close(), true);

    const page = {
      async open(file, id, { text } = {}) {
        if (!text) return;
        Object.assign(this, { file, id, text });
        const content = await render(text);
        if (!this.panel || this.panel.isDisposed) {
          const inside = new widgets.Panel();
          inside.addClass("needl-page");
          this.panel = new apputils.MainAreaWidget({ content: inside });
          this.panel.id = "needl-page";
          this.panel.title.label = "Notes";
          this.panel.title.closable = true;
          this.panel.toolbar.hide();
        }
        const { content: inside } = this.panel;
        while (inside.widgets.length) inside.widgets[0].dispose();
        inside.addWidget(content);
        inside.node.needl = file;
        if (this.shown !== id) inside.node.scrollTop = 0;
        this.shown = id;
        if (!this.panel.isAttached) app.shell.add(this.panel, "main", { mode: "split-right", activate: false });
        else if (!this.panel.isVisible) app.shell.activateById(this.panel.id);
      },
      // A page that is open follows the notes.
      async refresh() {
        const { file, id, text, panel } = this;
        if (!panel?.isVisible || !file.connection) return;
        const result = await run(file.connection, "needl.page", { id });
        if (result?.text && result.text !== text && this.id === id) await this.open(file, id, result);
      },
    };

    // --- links: #needl.follow:ID and #needl.page:ID ---

    document.addEventListener(
      "click",
      (event) => {
        const link = event.target.closest?.('a[href^="#needl.follow:"], a[href^="#needl.page:"]');
        if (!link) return;
        event.preventDefault();
        event.stopPropagation();
        const [command, id] = decodeURIComponent(link.getAttribute("href").slice(1)).split(":");
        const file = link.closest(".needl-card, .needl-page")?.needl || current();
        if (!file) return;
        run(file.connection, command, { id })
          .then(async (result) => {
            if (!result) return;
            card.close();
            if (result.text) await page.open(file, id, result);
            else await jump(result);
          })
          .catch((error) => apputils.Notification.error(`needl: ${error.message}`));
      },
      true,
    );

    const current = () => {
      const widget = shell?.currentWidget || app.shell.currentWidget;
      const all = [...opened].filter((file) => file.connection);
      return all.find((file) => file.adapter.widget === widget) || all[0];
    };

    async function jump({ uri, selection }) {
      const [target, fragment] = uri.split("#");
      const root = (document.getElementById("jupyter-config-data") &&
        JSON.parse(document.getElementById("jupyter-config-data").textContent).rootUri) || "";
      if (!target.startsWith(root)) {
        apputils.Notification.error("needl: that file is outside of the folder JupyterLab was started in");
        return;
      }
      const path = decodeURIComponent(target.slice(root.length)).replace(/^\/+/, "");
      const beside = page.panel?.isVisible && [...opened].map((file) => file.adapter.widget).find((w) => w.isAttached && w.id !== page.panel.id);
      const widget = documents.openOrReveal(path, "default", undefined, beside ? { ref: beside.id } : undefined);
      if (!widget) return;
      await widget.context.ready;
      await widget.revealed;
      let { editor } = widget.content;
      const cell = fragment && fragment.match(/^cell=(\d+)/);
      if (cell) {
        const notebook = widget.content;
        notebook.activeCellIndex = Number(cell[1]);
        await notebook.scrollToItem(notebook.activeCellIndex, "center");
        await notebook.activeCell.ready;
        editor = notebook.activeCell.editor;
      }
      if (!editor || !selection) return;
      const { line } = selection.start;
      const shown = editor.editor;
      const { from } = shown.state.doc.line(Math.min(line + 1, shown.state.doc.lines));
      shown.dispatch({ selection: { anchor: from }, effects: EditorView.scrollIntoView(from, { y: "center" }) });
      editor.focus();
    }

    // --- the same from the keyboard ---

    app.commands.addCommand("needl:show", {
      label: "needl: Show the Note on This Line",
      execute: async () => {
        const file = current();
        const editor = file?.adapter.activeEditor?.getEditor()?.editor;
        if (!editor) return;
        const { from } = editor.state.doc.lineAt(editor.state.selection.main.head);
        // The title belongs to the nearest note above the cursor.
        const all = [...editor.dom.querySelectorAll(".needl-title")];
        const above = all.filter((title) => editor.posAtDOM(title.parentNode) <= from).pop();
        above?.click();
      },
    });
    palette?.addItem({ command: "needl:show", category: "needl" });

    const style = element("style");
    style.textContent = `
.needl-titles { font-family: var(--jp-ui-font-family); line-height: 1.5; }
.needl-title { all: unset; cursor: pointer; font-size: 11px; color: var(--jp-ui-font-color2); margin-right: 12px; }
.needl-title:hover { color: var(--jp-content-link-color); text-decoration: underline; }
.needl-card { position: fixed; z-index: 1000; width: max-content; max-width: 560px; max-height: 60vh; display: flex; flex-direction: column; box-sizing: border-box; padding: 12px 16px; background: var(--jp-layout-color1); border: 1px solid var(--jp-border-color1); border-radius: 4px; box-shadow: var(--jp-elevation-z6); }
.needl-card .needl-text { flex: 1 1 auto; min-height: 0; overflow: auto; }
.needl-text.jp-RenderedMarkdown { padding: 0; font-size: var(--jp-ui-font-size1); color: var(--jp-ui-font-color1); }
.needl-text .jp-InternalAnchorLink { display: none; }
.needl-buttons { display: flex; flex-wrap: wrap; gap: 6px; margin-top: 12px; }
.needl-button { cursor: pointer; padding: 4px 10px; font-size: var(--jp-ui-font-size1); color: var(--jp-ui-font-color1); background: var(--jp-layout-color2); border: 1px solid var(--jp-border-color2); border-radius: 3px; text-align: left; }
.needl-button:hover { background: var(--jp-layout-color3); }
.needl-page { padding: 16px 24px; overflow: auto; background: var(--jp-layout-color1); }
.needl-page .needl-text.jp-RenderedMarkdown { max-width: 46em; font-size: var(--jp-content-font-size1); }
`;
    document.head.append(style);
  }

  function element(tag, className, text) {
    const node = document.createElement(tag);
    if (className) node.className = className;
    if (text) node.textContent = text;
    return node;
  }
})();
