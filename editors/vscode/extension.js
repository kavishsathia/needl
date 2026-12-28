// Starts `needl lsp` for every file and notebook. What you see comes from the server.
// The only thing done here is opening what the server asks for in the way VS Code
// can't do by itself: a page of notes beside the code, and a cell of a notebook.
const { randomUUID } = require("crypto");
const vscode = require("vscode");
const { LanguageClient } = require("vscode-languageclient/node");

const LINKS = ["needl.follow", "needl.page"];

let client;
let page; // the panel with the notes, and the id of the one it shows

async function start() {
  const command = vscode.workspace.getConfiguration("needl").get("path") || "needl";
  client = new LanguageClient(
    "needl",
    "needl",
    { command, args: ["lsp"] },
    {
      documentSelector: [{ scheme: "file" }, { scheme: "vscode-notebook-cell" }],
      // The links in a note may go to other notes, and run nothing else.
      markdown: { isTrusted: { enabledCommands: LINKS } },
      initializationOptions: { links: "command" },
      middleware: {
        window: { showDocument: open },
        // VS Code shows what the squiggle says above the note, so the note needn't say it too.
        async provideHover(document, position, token, next) {
          const hover = await next(document, position, token);
          for (const md of hover?.contents ?? []) md.value = md.value?.replace(/^(\*[^*\n].*\* {2}\n)+\n/gm, "");
          return hover;
        },
        async executeCommand(name, args, next) {
          const result = await next(name, args);
          if (name === "needl.page" && result?.text) await showPage(args[0].id, result.text);
          return result;
        },
      },
    },
  );
  await client.start();
}

const isPage = (uri) => uri.path.includes("/needl/pages/");

async function open(params) {
  const uri = vscode.Uri.parse(params.uri);
  if (isPage(uri)) return { success: true }; // shown by showPage
  // Code opens beside the page, so that the story stays in view.
  let viewColumn = vscode.ViewColumn.Active;
  if (page?.panel.active) {
    viewColumn = page.panel.viewColumn === vscode.ViewColumn.One ? vscode.ViewColumn.Two : vscode.ViewColumn.One;
  }
  const cell = uri.fragment.match(/^cell=(\d+)/);
  if (cell) {
    const index = Number(cell[1]);
    const notebook = await vscode.workspace.openNotebookDocument(uri.with({ fragment: "" }));
    const at = new vscode.NotebookRange(index, index + 1);
    const editor = await vscode.window.showNotebookDocument(notebook, { viewColumn, selections: [at] });
    editor.revealRange(at, vscode.NotebookEditorRevealType.InCenterIfOutsideViewport);
  } else {
    const { line, character } = params.selection?.start ?? { line: 0, character: 0 };
    const selection = new vscode.Range(line, character, line, character);
    await vscode.window.showTextDocument(uri.with({ fragment: "" }), { viewColumn, selection });
  }
  return { success: true };
}

async function showPage(id, text) {
  // The renderer drops command links, so they travel as #needl.follow:ID.
  const links = text.replace(
    /\(command:(needl\.\w+)\?([^)\s]+)\)/g,
    (_, name, args) => `(#${name}:${JSON.parse(decodeURIComponent(args))[0].id})`,
  );
  const body = await vscode.commands.executeCommand("markdown.api.render", links);
  if (!page) {
    const beside = { viewColumn: vscode.ViewColumn.Beside, preserveFocus: true };
    page = { panel: vscode.window.createWebviewPanel("needl", "Notes", beside, { enableScripts: true }) };
    page.panel.onDidDispose(() => (page = undefined));
    page.panel.webview.onDidReceiveMessage(async ([name, id]) => {
      // The click arrives before the page has the focus. Code opened now would lose it again.
      for (let i = 0; i < 20 && page && !page.panel.active; i++) await new Promise((done) => setTimeout(done, 25));
      if (LINKS.includes(name)) vscode.commands.executeCommand(name, { id });
    });
  }
  Object.assign(page, { id, text });
  const nonce = randomUUID(); // a note may have HTML in it, and that must not run
  page.panel.webview.html = `<!DOCTYPE html>
<meta http-equiv="Content-Security-Policy" content="default-src 'none'; style-src 'unsafe-inline'; script-src 'nonce-${nonce}'">
<style>
  body { max-width: 46em; padding: 8px 24px; line-height: 1.6; font-size: 14px; }
  h1, h2, h3 { font-weight: 600; line-height: 1.25; }
  pre { overflow-x: auto; padding: 8px 12px; background: var(--vscode-textCodeBlock-background); }
  a { text-decoration: none; } a:hover { text-decoration: underline; }
</style>
<body>${body}
<script nonce="${nonce}">
  const needl = acquireVsCodeApi();
  const id = ${JSON.stringify(id)};
  if (needl.getState()?.id === id) scrollTo(0, needl.getState().y);
  addEventListener("scroll", () => needl.setState({ id, y: scrollY }));
  addEventListener("click", (event) => {
    const link = event.target.closest('a[href^="#needl."]');
    if (!link) return;
    event.preventDefault();
    needl.postMessage(decodeURIComponent(link.getAttribute("href").slice(1)).split(":"));
  });
</script>`;
  if (!page.panel.visible) page.panel.reveal(undefined, true);
}

// A page that is open follows the notes: ask again when something about them changed.
let timer;
function refreshPage() {
  clearTimeout(timer);
  timer = setTimeout(async () => {
    if (!page?.panel.visible) return;
    const { id } = page;
    const params = { command: "needl.page", arguments: [{ id }] };
    const result = await client.sendRequest("workspace/executeCommand", params).catch(() => {});
    if (result?.text && result.text !== page?.text && page?.id === id) await showPage(id, result.text);
  }, 500);
}

exports.activate = async (context) => {
  context.subscriptions.push(
    vscode.languages.onDidChangeDiagnostics(refreshPage),
    vscode.commands.registerCommand("needl.restart", async () => {
      await client?.stop().catch(() => {});
      await start();
    }),
  );
  await start();
};

exports.deactivate = () => client?.stop();
